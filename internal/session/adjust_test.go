package session

import (
	"strings"
	"sync"
	"testing"

	"github.com/cpanato/streamcontroller-hue/internal/hue"
	"github.com/cpanato/streamcontroller-hue/internal/huetest"
)

func dial(rtype, id string, delta float64) Command {
	return Command{Operation: Adjust, Type: rtype, ID: id, Delta: delta}
}

func brightnessIs(id string, want float64) func(State) bool {
	return func(s State) bool {
		target, _ := find(s, id)
		return target.On && target.Brightness == want
	}
}

func TestFastDialingIsCoalesced(t *testing.T) {
	for _, tt := range []struct {
		name, rtype, id string
	}{
		{"light", hue.TypeLight, huetest.DeskLight},
		{"room", hue.TypeGroupedLight, huetest.OfficeGroup},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := start(t)
			h.bridge.SetLight(tt.id, true)
			h.wait(t, "on", lightIs(tt.id, true))

			var wg sync.WaitGroup
			for range 8 {
				perform := h.Start(t.Context(), dial(tt.rtype, tt.id, 5))
				wg.Go(func() {
					if err := perform(); err != nil {
						t.Errorf("adjust: %v", err)
					}
				})
			}
			// The key follows the dial before the Bridge does.
			if states := h.seen(); !brightnessIs(tt.id, 90)(states[len(states)-1]) {
				t.Errorf("state does not show the dialed value: %+v", states[len(states)-1])
			}
			wg.Wait()

			writes := h.bridge.Writes()
			if len(writes) > 2 || !strings.HasSuffix(writes[len(writes)-1], "=true@90") {
				t.Errorf("writes: got = %v, want at most 2, ending at 90", writes)
			}
		})
	}
}

func TestDialLimits(t *testing.T) {
	for _, tt := range []struct {
		name  string
		on    bool
		delta float64
		want  string
	}{
		{"never above the maximum", true, 80, "=true@100"},
		{"never turns off", true, -80, "=true@1"},
		{"turns on from the bottom", false, 5, "=true@5"},
		{"stays off", false, -5, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := start(t)
			h.bridge.SetLight(huetest.DeskLight, tt.on)
			h.wait(t, "initial state", lightIs(huetest.DeskLight, tt.on))
			if err := h.Start(t.Context(), dial(hue.TypeLight, huetest.DeskLight, tt.delta))(); err != nil {
				t.Fatalf("adjust: %v", err)
			}
			want := ""
			if tt.want != "" {
				want = huetest.DeskLight + tt.want
			}
			if got := strings.Join(h.bridge.Writes(), " "); got != want {
				t.Errorf("writes: got = %q, want = %q", got, want)
			}
		})
	}
}

func TestExplicitCommandReplacesDialing(t *testing.T) {
	h := start(t)
	first := h.Start(t.Context(), dial(hue.TypeLight, huetest.DeskLight, 30))
	off := h.Start(t.Context(), Command{Operation: TurnOff, Type: hue.TypeLight, ID: huetest.DeskLight})
	for _, perform := range []func() error{first, off} {
		if err := perform(); err != nil {
			t.Fatalf("command: %v", err)
		}
	}
	if got, want := strings.Join(h.bridge.Writes(), " "), huetest.DeskLight+"=false"; got != want {
		t.Errorf("writes: got = %q, want = %q", got, want)
	}
}

func TestDialedValueGivesWayToTheBridge(t *testing.T) {
	h := start(t)
	if err := h.Start(t.Context(), dial(hue.TypeLight, huetest.DeskLight, 30))(); err != nil {
		t.Fatalf("adjust: %v", err)
	}
	// Another app changes the brightness. It shows once the dial is at rest.
	h.apply(hue.Event{Type: hue.EventUpdate, Resources: []hue.Resource{{ID: huetest.DeskLight, Type: hue.TypeLight, Dimming: &hue.Dimming{Brightness: 77}}}})
	h.wait(t, "external brightness", brightnessIs(huetest.DeskLight, 77))
}

func TestInvalidAdjustments(t *testing.T) {
	h := start(t)
	for _, tt := range []struct {
		cmd  Command
		want hue.Kind
	}{
		{dial(hue.TypeLight, huetest.ShelfLight, 5), hue.KindInvalid}, // No dimming.
		{dial(hue.TypeLight, huetest.DeskLight, 0), hue.KindInvalid},
		{dial(hue.TypeLight, "absent", 5), hue.KindNotFound},
		{dial(hue.TypeScene, huetest.OfficeScene, 5), hue.KindInvalid},
	} {
		if err := h.Start(t.Context(), tt.cmd)(); hue.KindOf(err) != tt.want {
			t.Errorf("%+v: got = %v, want kind %q", tt.cmd, err, tt.want)
		}
	}
	h.disconnect(hue.KindUnreachable)
	if err := h.Start(t.Context(), dial(hue.TypeLight, huetest.DeskLight, 5))(); hue.KindOf(err) != hue.KindUnreachable {
		t.Errorf("disconnected: got = %v, want kind %q", err, hue.KindUnreachable)
	}
}
