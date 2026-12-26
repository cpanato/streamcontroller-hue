package session

import (
	"cmp"
	"context"
	"log/slog"
	"maps"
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

// Light is a light as shown to the user.
type Light struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Room      string `json:"room,omitempty"`
	On        bool   `json:"on"`
	Reachable bool   `json:"reachable"`
}

// Status is a short description of the light for the terminal.
func (l Light) Status() string {
	switch {
	case !l.Reachable:
		return "?"
	case l.On:
		return "on"
	default:
		return "off"
	}
}

// State is a consistent view of the Bridge. While disconnected, Lights holds
// the last known values, which must not be presented as current.
type State struct {
	Connected bool     `json:"connected"`
	Reason    hue.Kind `json:"reason,omitempty"`
	Lights    []Light  `json:"lights"`
}

// Session tracks one Bridge.
type Session struct {
	client     *hue.Client
	publish    func(State)
	minBackoff time.Duration
	maxBackoff time.Duration

	mu        sync.Mutex
	connected bool
	reason    hue.Kind
	resources map[string]hue.Resource
	last      *State
	locks     map[string]chan struct{}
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
		locks:      make(map[string]chan struct{}),
	}
}

// Run keeps the session connected until ctx is done.
func (s *Session) Run(ctx context.Context) {
	defer s.client.Close()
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

// Toggle inverts a target. Commands issued while disconnected fail at once, and
// time spent waiting for earlier commands counts against the deadline, so a
// click never takes effect long after it happened.
func (s *Session) Toggle(ctx context.Context, rtype, id string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()

	s.mu.Lock()
	connected, reason := s.connected, s.reason
	lock, ok := s.locks[id]
	if !ok {
		lock = make(chan struct{}, 1)
		s.locks[id] = lock
	}
	s.mu.Unlock()
	if !connected {
		return false, hue.Errorf(cmp.Or(reason, hue.KindUnreachable), "bridge is not connected")
	}

	select {
	case lock <- struct{}{}:
		defer func() { <-lock }()
	case <-ctx.Done():
		return false, hue.Errorf(hue.KindTimeout, "waiting for earlier commands: %w", ctx.Err())
	}

	on, err := Toggle(ctx, s.client, rtype, id)
	if err != nil {
		return false, err
	}
	s.apply(hue.Event{Type: hue.EventUpdate, Resources: []hue.Resource{{ID: id, Type: rtype, On: &hue.On{On: on}}}})
	return on, nil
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
	state := State{Connected: s.connected, Reason: s.reason, Lights: Lights(slices.Collect(maps.Values(s.resources)))}
	if s.last != nil && reflect.DeepEqual(*s.last, state) {
		return
	}
	s.last = &state
	s.publish(state)
}

// Lights derives the user visible lights, sorted by name, from an inventory.
func Lights(resources []hue.Resource) []Light {
	rooms := make(map[string]string)
	unreachable := make(map[string]struct{})
	for _, r := range resources {
		switch r.Type {
		case hue.TypeRoom:
			for _, child := range r.Children {
				if r.Metadata != nil {
					rooms[child.ID] = r.Metadata.Name
				}
			}
		case hue.TypeConnectivity:
			if r.Owner != nil && r.Status != "" && r.Status != "connected" {
				unreachable[r.Owner.ID] = struct{}{}
			}
		}
	}

	out := make([]Light, 0, len(resources))
	for _, r := range resources {
		if r.Type != hue.TypeLight || r.On == nil {
			continue
		}
		light := Light{ID: r.ID, Name: r.ID, On: r.On.On, Reachable: true}
		if r.Metadata != nil {
			light.Name = r.Metadata.Name
		}
		if r.Owner != nil {
			light.Room = rooms[r.Owner.ID]
			_, down := unreachable[r.Owner.ID]
			light.Reachable = !down
		}
		out = append(out, light)
	}
	slices.SortFunc(out, func(a, b Light) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Room, b.Room), cmp.Compare(a.ID, b.ID))
	})
	return out
}
