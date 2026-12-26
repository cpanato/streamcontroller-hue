package session

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/cpanato/streamcontroller-hue/internal/hue"
	"github.com/cpanato/streamcontroller-hue/internal/huetest"
)

type harness struct {
	*Session
	bridge *huetest.Bridge

	mu     sync.Mutex
	states []State
}

func start(t *testing.T) *harness {
	t.Helper()
	b := huetest.New()
	client, err := hue.New(hue.Credentials{Address: b.Address(), Pin: b.Pin(), Key: huetest.Key})
	if err != nil {
		t.Fatalf("hue.New: %v", err)
	}
	h := &harness{bridge: b}
	h.Session = New(client, func(s State) {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.states = append(h.states, s)
	})
	h.minBackoff, h.maxBackoff = 10*time.Millisecond, 50*time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
		b.Close()
	})
	h.wait(t, "connected", func(s State) bool { return s.Connected })
	return h
}

func (h *harness) seen() []State {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.states)
}

func (h *harness) wait(t *testing.T, what string, ok func(State) bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if states := h.seen(); len(states) > 0 && ok(states[len(states)-1]) {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s, states: %+v", what, h.seen())
}

func find(s State, id string) (Light, bool) {
	i := slices.IndexFunc(s.Lights, func(l Light) bool { return l.ID == id })
	if i < 0 {
		return Light{}, false
	}
	return s.Lights[i], true
}

func lightIs(id string, on bool) func(State) bool {
	return func(s State) bool {
		l, ok := find(s, id)
		return ok && s.Connected && l.On == on
	}
}

func TestPartialUpdateKeepsOtherFields(t *testing.T) {
	h := start(t)
	h.bridge.SetLight(huetest.DeskLight, true)
	h.wait(t, "light on", lightIs(huetest.DeskLight, true))

	states := h.seen()
	got, _ := find(states[len(states)-1], huetest.DeskLight)
	if want := (Light{ID: huetest.DeskLight, Name: "Lamp", Room: "Office", On: true, Reachable: true}); got != want {
		t.Errorf("light: got = %+v, want = %+v", got, want)
	}
	// Same name, different target.
	if other, _ := find(states[len(states)-1], huetest.ShelfLight); other.On || other.Room != "Bedroom" {
		t.Errorf("other light changed: %+v", other)
	}
}

func TestUnpoweredLightIsUnreachable(t *testing.T) {
	h := start(t)
	h.bridge.SetReachable(false)
	h.wait(t, "unreachable", func(s State) bool { l, _ := find(s, huetest.DeskLight); return !l.Reachable })
	h.bridge.SetReachable(true)
	h.wait(t, "reachable", func(s State) bool { l, _ := find(s, huetest.DeskLight); return l.Reachable })
}

func TestReconnectReadsFullState(t *testing.T) {
	h := start(t)
	// Every read fails until the queue drains, so the change below happens
	// while the session is disconnected and can only be learned by reading.
	h.bridge.FailNext(http.MethodGet, http.StatusInternalServerError, http.StatusInternalServerError)
	h.bridge.DropStreams()
	h.wait(t, "disconnected", func(s State) bool { return !s.Connected })
	h.bridge.SetLight(huetest.DeskLight, true)
	h.wait(t, "fresh state", lightIs(huetest.DeskLight, true))
	if got := h.bridge.Streams(); got != 1 {
		t.Errorf("streams: got = %d, want = 1", got)
	}
}

func TestRapidTogglesAreSerialized(t *testing.T) {
	h := start(t)
	var wg sync.WaitGroup
	for range 7 {
		wg.Go(func() {
			if _, err := h.Toggle(t.Context(), hue.TypeLight, huetest.DeskLight); err != nil {
				t.Errorf("Toggle: %v", err)
			}
		})
	}
	wg.Wait()
	want := make([]string, 0, 7)
	for i := range 7 {
		want = append(want, fmt.Sprintf("%s=%t", huetest.DeskLight, i%2 == 0))
	}
	if got := h.bridge.Writes(); !slices.Equal(got, want) {
		t.Errorf("writes: got = %v, want = %v", got, want)
	}
}

func TestTimedOutWriteIsCheckedNotRepeated(t *testing.T) {
	h := start(t)
	h.bridge.DelayWrites(2 * time.Second)
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	on, err := h.Toggle(ctx, hue.TypeLight, huetest.DeskLight)
	if err != nil || !on {
		t.Errorf("Toggle: got = %v, %v, want = true, nil", on, err)
	}
	if got := len(h.bridge.Writes()); got != 1 {
		t.Errorf("writes: got = %d, want = 1", got)
	}
}

func TestToggleFailures(t *testing.T) {
	for _, tt := range []struct {
		name   string
		status int
		want   hue.Kind
	}{
		{"rate limited", http.StatusTooManyRequests, hue.KindRateLimited},
		{"forbidden", http.StatusForbidden, hue.KindAuth},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := start(t)
			h.bridge.FailNext(http.MethodPut, tt.status)
			if _, err := h.Toggle(t.Context(), hue.TypeLight, huetest.DeskLight); hue.KindOf(err) != tt.want {
				t.Errorf("kind: got = %v, want = %q", err, tt.want)
			}
			if got := h.bridge.Writes(); len(got) != 0 {
				t.Errorf("writes: got = %v, want none", got)
			}
		})
	}
}

func TestRemovedTarget(t *testing.T) {
	h := start(t)
	h.bridge.Remove(huetest.DeskLight)
	h.wait(t, "removal", func(s State) bool { _, ok := find(s, huetest.DeskLight); return !ok })
	if _, err := h.Toggle(t.Context(), hue.TypeLight, huetest.DeskLight); hue.KindOf(err) != hue.KindNotFound {
		t.Errorf("kind: got = %v, want = %q", err, hue.KindNotFound)
	}
	if got := h.bridge.Writes(); len(got) != 0 {
		t.Errorf("writes reached another light: %v", got)
	}
}

func TestCommandsWhileDisconnectedAreNotReplayed(t *testing.T) {
	h := start(t)
	h.disconnect(hue.KindUnreachable)
	if _, err := h.Toggle(t.Context(), hue.TypeLight, huetest.DeskLight); hue.KindOf(err) != hue.KindUnreachable {
		t.Errorf("kind: got = %v, want = %q", err, hue.KindUnreachable)
	}
	h.bridge.DropStreams()
	h.wait(t, "reconnected", func(s State) bool { return s.Connected })
	if got := h.bridge.Writes(); len(got) != 0 {
		t.Errorf("writes: got = %v, want none", got)
	}
}

func TestQueuedCommandExpires(t *testing.T) {
	h := start(t)
	lock := make(chan struct{}, 1)
	lock <- struct{}{}
	h.Session.mu.Lock()
	h.locks[huetest.DeskLight] = lock
	h.Session.mu.Unlock()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	_, err := h.Toggle(ctx, hue.TypeLight, huetest.DeskLight)
	if hue.KindOf(err) != hue.KindTimeout || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error: got = %v, want a timeout", err)
	}
}

func TestIdenticalStatesAreNotPublished(t *testing.T) {
	h := start(t)
	before := len(h.seen())
	h.bridge.SetLight(huetest.DeskLight, false)
	h.bridge.SetLight(huetest.DeskLight, true)
	h.wait(t, "light on", lightIs(huetest.DeskLight, true))
	if got := len(h.seen()) - before; got != 1 {
		t.Errorf("published states: got = %d, want = 1", got)
	}
}
