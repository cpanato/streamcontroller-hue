package session

import (
	"cmp"
	"context"
	"log/slog"
	"maps"
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/cpanato/streamcontroller-hue/internal/hue"
)

const (
	defaultMinBackoff = time.Second
	defaultMaxBackoff = 30 * time.Second
	commandTimeout    = 5 * time.Second
	// A stream that lasted this long counts as a healthy connection.
	healthyStream = 5 * time.Second
)

// Target is a light, a grouped light or a scene as shown to the user.
type Target struct {
	Type string `json:"type"`
	ID   string `json:"id"`
	Name string `json:"name"`
	// Area is the room of a light, or the room or zone of a scene.
	Area string `json:"area,omitempty"`
	// Kind is "plug" for a smart plug. It tells whether a grouped light, or the area of a scene, is a room or a
	// zone, which may share a name.
	Kind     string `json:"kind,omitempty"`
	On       bool   `json:"on"`
	Dimmable bool   `json:"dimmable"`
	// Brightness is a percentage, kept by the Bridge while the target is off.
	Brightness     float64 `json:"brightness"`
	HasTemperature bool    `json:"has_temperature"`
	HasColor       bool    `json:"has_color"`
	// Temperature is the white tone in kelvin, or 0 while the target shows a color.
	Temperature int `json:"temperature"`
	// Color is an sRGB color such as "#ff8800", or empty while the target is white.
	// A group reports what its lights show, which may be both.
	Color     string `json:"color"`
	Reachable bool   `json:"reachable"`
}

// State is a consistent view of the Bridge. While disconnected, Targets holds
// the last known values, which must not be presented as current.
type State struct {
	Connected bool     `json:"connected"`
	Reason    hue.Kind `json:"reason,omitempty"`
	Targets   []Target `json:"targets"`
}

// Session tracks one Bridge.
type Session struct {
	client     *hue.Client
	publish    func(State)
	minBackoff time.Duration
	maxBackoff time.Duration

	mu        sync.Mutex
	closed    bool
	connected bool
	reason    hue.Kind
	resources map[string]hue.Resource
	last      *State
	// queues holds, per target, a channel closed when its last command ends.
	queues map[string]chan struct{}
	// adjustments holds the values being dialed.
	adjustments map[dialed]*adjustment
}

// New returns a session that reports every state change to publish. Calls to
// publish are sequential and must not call back into the Session.
func New(client *hue.Client, publish func(State)) *Session {
	return &Session{
		client:     client,
		publish:    publish,
		minBackoff: defaultMinBackoff,
		maxBackoff: defaultMaxBackoff,
		resources:  make(map[string]hue.Resource),
		queues:     make(map[string]chan struct{}),

		adjustments: make(map[dialed]*adjustment),
	}
}

// Run keeps the session connected until ctx is done. Nothing is published after
// it returns.
func (s *Session) Run(ctx context.Context) {
	defer s.close()
	backoff := s.minBackoff
	for {
		var opened time.Time
		err := s.client.Stream(ctx, func() error {
			resources, err := s.client.Resources(ctx)
			if err != nil {
				return err
			}
			opened = time.Now()
			s.reset(resources)
			return nil
		}, s.apply)
		if ctx.Err() != nil {
			return
		}
		s.disconnect(hue.KindOf(err))
		if !opened.IsZero() && time.Since(opened) >= healthyStream {
			backoff = s.minBackoff
		}
		slog.WarnContext(ctx, "bridge disconnected", "error", err, "retry_in", backoff)
		// Jitter only shortens the wait, which keeps maxBackoff an upper bound.
		timer := time.NewTimer(backoff - rand.N(backoff/4+1))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		backoff = min(backoff*2, s.maxBackoff)
	}
}

// Start reserves the place of a command among those for the same target and
// returns the function that performs it, which must be called once and may block.
// Commands take effect in the order of the calls to Start.
//
// A command fails at once while disconnected, and its deadline includes the time
// spent waiting for earlier ones, so a click never takes effect long after it
// happened.
func (s *Session) Start(ctx context.Context, cmd Command) func() error {
	if cmd.Operation == Adjust {
		return s.adjust(ctx, cmd)
	}
	s.mu.Lock()
	s.dropAdjustmentsLocked(cmd.ID) // An explicit command replaces what was dialed.
	s.mu.Unlock()
	return s.enqueue(ctx, cmd)
}

func (s *Session) enqueue(ctx context.Context, cmd Command) func() error {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)

	s.mu.Lock()
	connected, reason := s.connected, s.reason
	cmd, unsupported := fit(cmd, s.resources[cmd.ID])
	previous, mine := s.queues[cmd.ID], make(chan struct{})
	if connected && unsupported == nil {
		s.queues[cmd.ID] = mine
	}
	s.mu.Unlock()

	return func() error {
		defer cancel()
		if !connected {
			return hue.Errorf(cmp.Or(reason, hue.KindUnreachable), "bridge is not connected")
		}
		if unsupported != nil {
			return unsupported
		}
		if previous != nil {
			select {
			case <-previous:
			case <-ctx.Done():
				// Later commands still have to wait for the earlier one.
				go func() {
					<-previous
					close(mine)
				}()
				return hue.Errorf(hue.KindTimeout, "waiting for earlier commands: %w", ctx.Err())
			}
		}
		defer close(mine)

		change, err := Execute(ctx, s.client, cmd)
		if err != nil || change == nil {
			return err
		}
		result := hue.Resource{ID: cmd.ID, Type: cmd.Type, On: &change.On, Dimming: change.Dimming}
		if cmd.Type == hue.TypeLight {
			result.Color, result.ColorTemperature = change.Color, change.ColorTemperature
			if change.Color != nil {
				result.ColorTemperature = &hue.ColorTemperature{} // Not white anymore.
			}
		}
		s.apply(hue.Event{Type: hue.EventUpdate, Resources: []hue.Resource{result}})
		return nil
	}
}

func (s *Session) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed, s.connected, s.reason = true, false, hue.KindUnreachable
	s.client.Close()
}

func (s *Session) reset(resources []hue.Resource) {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.resources)
	for _, r := range resources {
		s.resources[r.ID] = r
	}
	s.connected, s.reason = true, ""
	s.publishLocked()
}

func (s *Session) disconnect(reason hue.Kind) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.connected, s.reason = false, reason
	s.publishLocked()
}

func (s *Session) apply(event hue.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range event.Resources {
		if r.On != nil && !r.On.On {
			s.dropAdjustmentsLocked(r.ID)
		}
		known, ok := s.resources[r.ID]
		switch {
		case event.Type == hue.EventDelete:
			delete(s.resources, r.ID)
		case event.Type == hue.EventAdd:
			s.resources[r.ID] = r
		case event.Type == hue.EventUpdate && ok:
			s.resources[r.ID] = known.Merge(r)
		}
	}
	s.publishLocked()
}

// publishLocked reports the state if it differs from the last one reported.
func (s *Session) publishLocked() {
	if s.closed {
		return
	}
	state := State{Connected: s.connected, Reason: s.reason, Targets: Targets(slices.Collect(maps.Values(s.resources)))}
	for i, target := range state.Targets {
		for _, property := range []Property{PropertyBrightness, PropertyTemperature, PropertyColor} {
			if a, ok := s.adjustments[dialed{target.ID, property}]; ok {
				a.show(&state.Targets[i])
			}
		}
	}
	if s.last != nil && reflect.DeepEqual(*s.last, state) {
		return
	}
	s.last = &state
	s.publish(state)
}

// fit limits a temperature to what a light supports. It fails if the target has
// no such control, because the Bridge may accept the command and ignore it.
func fit(cmd Command, target hue.Resource) (Command, error) {
	if target.ID == "" {
		return cmd, nil // The Bridge answers for unknown targets.
	}
	switch {
	case cmd.Operation == Temperature && target.ColorTemperature != nil:
		low, high := target.ColorTemperature.Range()
		cmd.Temperature = min(max(cmd.Temperature, 1e6/float64(high)), 1e6/float64(low))
	case cmd.Operation == Temperature, cmd.Operation == Color && target.Color == nil:
		return cmd, hue.Errorf(hue.KindInvalid, "%s %s does not support %s", cmd.Type, cmd.ID, cmd.Operation)
	}
	return cmd, nil
}

// Targets derives what the user can control from an inventory, sorted by type
// and name. Scenes are sorted by area first.
func Targets(resources []hue.Resource) []Target {
	byID := make(map[string]hue.Resource, len(resources))
	unreachable := make(map[string]struct{})
	for _, r := range resources {
		byID[r.ID] = r
		if r.Type == hue.TypeConnectivity && r.Owner != nil && r.Status != "" && r.Status != "connected" {
			unreachable[r.Owner.ID] = struct{}{}
		}
	}

	// Rooms list devices and zones list lights, so membership uses both IDs.
	rooms := make(map[string]string)
	reachable := make(map[string]struct{})
	out := make([]Target, 0, len(resources))
	for _, r := range resources {
		if r.Type == hue.TypeRoom {
			for _, child := range r.Children {
				rooms[child.ID] = name(r)
			}
		}
	}
	for _, r := range resources {
		if r.Type != hue.TypeLight || r.On == nil {
			continue
		}
		target := Target{Type: r.Type, ID: r.ID, Name: name(r), On: r.On.On, Dimmable: r.Dimming != nil, Brightness: brightness(r), Reachable: true}
		target.describe(r, []hue.Resource{r})
		if r.Metadata != nil && r.Metadata.Archetype == hue.ArchetypePlug {
			target.Kind = hue.ArchetypePlug
		}
		if r.Owner != nil {
			target.Area = rooms[r.Owner.ID]
			_, down := unreachable[r.Owner.ID]
			target.Reachable = !down
		}
		if target.Reachable {
			reachable[r.ID] = struct{}{}
			if r.Owner != nil {
				reachable[r.Owner.ID] = struct{}{}
			}
		}
		out = append(out, target)
	}

	for _, r := range resources {
		switch r.Type {
		case hue.TypeRoom, hue.TypeZone:
			for _, service := range r.Services {
				group := byID[service.ID]
				if group.Type != hue.TypeGroupedLight || group.On == nil {
					continue
				}
				target := Target{
					Type: group.Type, ID: group.ID, Name: name(r), Kind: r.Type,
					On: group.On.On, Dimmable: group.Dimming != nil, Brightness: brightness(group),
					Reachable: slices.ContainsFunc(r.Children, func(child hue.Ref) bool {
						_, ok := reachable[child.ID]
						return ok
					}),
				}
				target.describe(group, lightsOf(r, resources))
				out = append(out, target)
			}
		case hue.TypeScene:
			target := Target{Type: r.Type, ID: r.ID, Name: name(r), Reachable: true}
			if r.Group != nil {
				target.Area, target.Kind = name(byID[r.Group.ID]), r.Group.Type
			}
			out = append(out, target)
		}
	}
	slices.SortFunc(out, func(a, b Target) int {
		byArea := 0
		if a.Type == hue.TypeScene {
			byArea = cmp.Compare(a.Area, b.Area)
		}
		return cmp.Or(cmp.Compare(a.Type, b.Type), byArea,
			cmp.Compare(a.Name, b.Name), cmp.Compare(a.Area, b.Area), cmp.Compare(a.ID, b.ID))
	})
	return out
}

// lightsOf returns the lights of a room or zone, sorted by ID.
func lightsOf(area hue.Resource, resources []hue.Resource) []hue.Resource {
	children := make(map[string]struct{}, len(area.Children))
	for _, child := range area.Children {
		children[child.ID] = struct{}{}
	}
	var out []hue.Resource
	for _, r := range resources {
		if r.Type != hue.TypeLight {
			continue
		}
		_, listed := children[r.ID]
		if !listed && r.Owner != nil {
			_, listed = children[r.Owner.ID]
		}
		if listed {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b hue.Resource) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

// describe fills in what the target can show, and what its lights are showing.
func (t *Target) describe(r hue.Resource, lights []hue.Resource) {
	t.HasTemperature, t.HasColor = r.ColorTemperature != nil, r.Color != nil
	mirek, xy := appearance(lights)
	if mirek > 0 {
		t.Temperature = int(math.Round(1e6 / mirek))
	}
	if xy != nil {
		t.Color = xy.Hex()
	}
}

// appearance returns the mean white tone and the first color among lights, using
// those that are on if there are any.
func appearance(lights []hue.Resource) (mirek float64, xy *hue.XY) {
	isOn := func(r hue.Resource) bool { return r.On != nil && r.On.On }
	anyOn := slices.ContainsFunc(lights, isOn)
	sum, count := 0, 0
	for _, r := range lights {
		if anyOn && !isOn(r) {
			continue
		}
		if r.ColorTemperature != nil && r.ColorTemperature.Mirek != nil && *r.ColorTemperature.Mirek > 0 {
			sum += *r.ColorTemperature.Mirek
			count++
		} else if xy == nil && r.Color != nil {
			xy = r.Color.XY
		}
	}
	if count > 0 {
		mirek = float64(sum) / float64(count)
	}
	return mirek, xy
}

func brightness(r hue.Resource) float64 {
	if r.Dimming == nil {
		return 0
	}
	return r.Dimming.Brightness
}

func name(r hue.Resource) string {
	if r.Metadata == nil || r.Metadata.Name == "" {
		return r.ID
	}
	return r.Metadata.Name
}
