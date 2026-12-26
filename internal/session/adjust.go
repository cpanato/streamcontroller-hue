package session

import (
	"cmp"
	"context"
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
)

// adjustment is the brightness that a dial is setting.
type adjustment struct {
	want    float64
	pending bool
	running bool
}

// adjust adds a dial step. Steps update the wanted value at once, while a single
// writer per target sends the latest one at the pace the Bridge accepts.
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
	if target.On == nil || target.Dimming == nil || cmd.Delta == 0 {
		return fail(hue.Errorf(hue.KindInvalid, "%s %s has no brightness to adjust", cmd.Type, cmd.ID))
	}

	a, active := s.adjustments[cmd.ID]
	if !active {
		a = &adjustment{}
		if target.On.On {
			a.want = target.Dimming.Brightness
		} else if cmd.Delta < 0 {
			return fail(nil) // Turning down a light that is off keeps it off.
		}
		s.adjustments[cmd.ID] = a
	}
	// Dialing down stops at the minimum, because turning off is a separate command.
	a.want = min(max(a.want+cmd.Delta, 1), 100)
	a.pending = true
	s.publishLocked()
	if a.running {
		return fail(nil)
	}
	a.running = true
	return func() error { return s.writeAdjustment(ctx, cmd, a) }
}

func (s *Session) writeAdjustment(ctx context.Context, cmd Command, a *adjustment) error {
	interval := lightInterval
	if cmd.Type == hue.TypeGroupedLight {
		interval = groupInterval
	}
	for {
		want, ok := s.nextAdjustment(cmd.ID, a)
		if !ok {
			return nil
		}
		if err := s.enqueue(ctx, Command{Operation: Brightness, Type: cmd.Type, ID: cmd.ID, Brightness: want})(); err != nil {
			s.endAdjustment(cmd.ID, a)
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
func (s *Session) nextAdjustment(id string, a *adjustment) (float64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.adjustments[id] != a {
		return 0, false // Replaced by an explicit command or by turning off.
	}
	if !a.pending {
		a.running = false
		want := a.want
		time.AfterFunc(settleDelay, func() {
			s.mu.Lock()
			idle := !a.running && a.want == want
			s.mu.Unlock()
			if idle {
				s.endAdjustment(id, a)
			}
		})
		return 0, false
	}
	a.pending = false
	return a.want, true
}

func (s *Session) endAdjustment(id string, a *adjustment) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.adjustments[id] == a {
		delete(s.adjustments, id)
		s.publishLocked()
	}
}
