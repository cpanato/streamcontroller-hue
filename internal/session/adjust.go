package session

import (
	"cmp"
	"context"
	"maps"
	"math"
	"slices"
	"time"

	"github.com/cpanato/streamcontroller-hue/internal/hue"
)

const (
	// The Bridge accepts about ten commands per second for lights and one for
	// groups. Faster writes are dropped or delay other commands.
	lightInterval = 100 * time.Millisecond
	groupInterval = time.Second
	// The Bridge reports intermediate values up to about a second late. Until
	// then the dialed value is the one shown and the base for the next step.
	settleDelay = 2 * time.Second
	warmWhite   = 1e6 / 2700.0
)

// dialed identifies one property of one target.
type dialed struct {
	id       string
	property Property
}

// adjustment is a value that a dial is setting: a brightness percentage, a
// temperature in mirek or an angle on the color wheel.
type adjustment struct {
	property  Property
	want      float64
	low, high float64
	pending   bool
	running   bool
}

// turn moves the value by a percentage of its range.
func (a *adjustment) turn(delta float64) {
	switch a.property {
	case PropertyTemperature:
		// Equal steps in mirek look equal, and lower values are cooler.
		a.want = min(max(a.want-delta*(a.high-a.low)/100, a.low), a.high)
	case PropertyColor:
		a.want = math.Mod(a.want+delta*3.6+360*(1+math.Abs(math.Trunc(delta/100))), 360)
	default:
		// Dialing down stops at the minimum, because turning off is a separate command.
		a.want = min(max(a.want+delta, 1), 100)
	}
}

// command returns what writes a value.
func (a *adjustment) command(cmd Command, want float64) Command {
	out := Command{Type: cmd.Type, ID: cmd.ID}
	switch a.property {
	case PropertyTemperature:
		out.Operation, out.Temperature = Temperature, 1e6/want
	case PropertyColor:
		out.Operation, out.Color = Color, hue.HueHex(want)
	default:
		out.Operation, out.Brightness = Brightness, want
	}
	return out
}

// show replaces the reported value with the dialed one.
func (a *adjustment) show(target *Target) {
	switch a.property {
	case PropertyTemperature:
		target.Temperature, target.Color = int(math.Round(1e6/a.want)), ""
	case PropertyColor:
		target.Temperature, target.Color = 0, hue.HueHex(a.want)
	default:
		target.Brightness = a.want
	}
}

// adjust adds a dial step. Steps update the wanted value at once, while a single
// writer per property sends the latest one at the pace the Bridge accepts.
func (s *Session) adjust(ctx context.Context, cmd Command) func() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	fail := func(err error) func() error { return func() error { return err } }

	if !s.connected {
		return fail(hue.Errorf(cmp.Or(s.reason, hue.KindUnreachable), "bridge is not connected"))
	}
	target, ok := s.resources[cmd.ID]
	if !ok || target.Type != cmd.Type {
		return fail(hue.Errorf(hue.KindNotFound, "%s %s", cmd.Type, cmd.ID))
	}
	key := dialed{cmd.ID, cmp.Or(cmd.Property, PropertyBrightness)}
	a, active := s.adjustments[key]
	if !active {
		a = s.newAdjustmentLocked(target, key.property)
	}
	if a == nil || cmd.Delta == 0 {
		return fail(hue.Errorf(hue.KindInvalid, "%s %s has no %s to adjust", cmd.Type, cmd.ID, key.property))
	}
	if !active {
		// Only turning up the brightness lights a target that is off.
		if !target.On.On && (key.property != PropertyBrightness || cmd.Delta < 0) {
			return fail(nil)
		}
		switch key.property {
		case PropertyTemperature:
			delete(s.adjustments, dialed{cmd.ID, PropertyColor})
		case PropertyColor:
			delete(s.adjustments, dialed{cmd.ID, PropertyTemperature})
		}
		s.adjustments[key] = a
	}
	a.turn(cmd.Delta)
	a.pending = true
	s.publishLocked()
	if a.running {
		return fail(nil)
	}
	a.running = true
	return func() error { return s.writeAdjustment(ctx, cmd, key, a) }
}

// newAdjustmentLocked starts at the current value of target. It returns nil if the
// target has no such property.
func (s *Session) newAdjustmentLocked(target hue.Resource, property Property) *adjustment {
	a := &adjustment{property: property}
	if target.On == nil {
		return nil
	}
	if property == PropertyBrightness {
		if target.Dimming == nil {
			return nil
		}
		if target.On.On {
			a.want = target.Dimming.Brightness
		}
		return a
	}

	lights := []hue.Resource{target}
	if target.Type == hue.TypeGroupedLight {
		lights = s.groupLightsLocked(target.ID)
	}
	mirek, xy := appearance(lights)
	switch {
	case property == PropertyTemperature && target.ColorTemperature != nil:
		low, high := target.ColorTemperature.Range()
		a.low, a.high = float64(low), float64(high)
		// From a color, start at a warm white.
		a.want = min(max(cmp.Or(mirek, warmWhite), a.low), a.high)
	case property == PropertyColor && target.Color != nil:
		if xy == nil {
			// A white light also reports where its tone is on the color plane.
			for _, light := range lights {
				if light.Color != nil && light.Color.XY != nil {
					xy = light.Color.XY
					break
				}
			}
		}
		if xy != nil {
			a.want = xy.Hue()
		}
	default:
		return nil
	}
	return a
}

func (s *Session) groupLightsLocked(id string) []hue.Resource {
	resources := slices.Collect(maps.Values(s.resources))
	for _, r := range resources {
		if (r.Type == hue.TypeRoom || r.Type == hue.TypeZone) && slices.ContainsFunc(r.Services, func(service hue.Ref) bool { return service.ID == id }) {
			return lightsOf(r, resources)
		}
	}
	return nil
}

func (s *Session) dropAdjustmentsLocked(id string) {
	maps.DeleteFunc(s.adjustments, func(key dialed, _ *adjustment) bool { return key.id == id })
}

func (s *Session) writeAdjustment(ctx context.Context, cmd Command, key dialed, a *adjustment) error {
	interval := lightInterval
	if cmd.Type == hue.TypeGroupedLight {
		interval = groupInterval
	}
	for {
		want, ok := s.nextAdjustment(key, a)
		if !ok {
			return nil
		}
		if err := s.enqueue(ctx, a.command(cmd, want))(); err != nil {
			s.endAdjustment(key, a)
			return err
		}
		select {
		case <-time.After(interval):
		case <-ctx.Done():
			return nil
		}
	}
}

// nextAdjustment returns the value to write. Without one, the writer must stop
// and the adjustment ends once late reports from the Bridge have arrived.
func (s *Session) nextAdjustment(key dialed, a *adjustment) (float64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.adjustments[key] != a {
		return 0, false // Replaced by another command or by turning off.
	}
	if !a.pending {
		a.running = false
		want := a.want
		time.AfterFunc(settleDelay, func() {
			s.mu.Lock()
			idle := !a.running && a.want == want
			s.mu.Unlock()
			if idle {
				s.endAdjustment(key, a)
			}
		})
		return 0, false
	}
	a.pending = false
	return a.want, true
}

func (s *Session) endAdjustment(key dialed, a *adjustment) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.adjustments[key] == a {
		delete(s.adjustments, key)
		s.publishLocked()
	}
}
