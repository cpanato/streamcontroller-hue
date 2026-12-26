package session

import (
	"strings"
	"testing"

	"github.com/cpanato/streamcontroller-hue/internal/hue"
	"github.com/cpanato/streamcontroller-hue/internal/huetest"
)

func turn(rtype, id string, property Property, delta float64) Command {
	return Command{Operation: Adjust, Type: rtype, ID: id, Property: property, Delta: delta}
}

func (h *harness) lit(t *testing.T) {
	t.Helper()
	h.bridge.SetLight(huetest.DeskLight, true)
	h.bridge.SetLight(huetest.OfficeGroup, true)
	h.wait(t, "lights on", func(s State) bool {
		light, _ := find(s, huetest.DeskLight)
		group, _ := find(s, huetest.OfficeGroup)
		return light.On && group.On
	})
}

func shows(id string, kelvin int, color string) func(State) bool {
	return func(s State) bool {
		target, _ := find(s, id)
		return target.Temperature == kelvin && target.Color == color
	}
}

func TestFixedColors(t *testing.T) {
	for _, tt := range []struct {
		name   string
		cmd    Command
		write  string
		kelvin int
		color  string
	}{
		{"temperature", Command{Operation: Temperature, Temperature: 4000}, "=true~250", 4000, ""},
		{"warmer than the light supports", Command{Operation: Temperature, Temperature: 2000}, "=true~454", 2203, ""},
		{"color", Command{Operation: Color, Color: "#0000ff"}, "=true#0.15,0.06", 0, "#0000ff"},
	} {
		for _, target := range []struct{ rtype, id string }{{hue.TypeLight, huetest.DeskLight}, {hue.TypeGroupedLight, huetest.OfficeGroup}} {
			t.Run(tt.name+" "+target.rtype, func(t *testing.T) {
				h := start(t)
				cmd := tt.cmd
				cmd.Type, cmd.ID = target.rtype, target.id
				if err := h.Start(t.Context(), cmd)(); err != nil {
					t.Fatalf("command: %v", err)
				}
				if target.rtype == hue.TypeGroupedLight && cmd.Temperature == 2000 {
					return // The Bridge limits each light of a group.
				}
				if got := strings.Join(h.bridge.Writes(), " "); got != target.id+tt.write {
					t.Errorf("writes: got = %q, want = %q", got, target.id+tt.write)
				}
				h.wait(t, "new color", func(s State) bool {
					got, _ := find(s, target.id)
					return got.On && got.Temperature == tt.kelvin && (got.Color == tt.color || strings.HasSuffix(got.Color, "ff") && tt.color != "")
				})
			})
		}
	}
}

func TestDialingColors(t *testing.T) {
	for _, tt := range []struct {
		name     string
		property Property
		delta    float64
		want     string
	}{
		{"cooler", PropertyTemperature, 10, "=true~336"},
		{"warmest", PropertyTemperature, -100, "=true~454"},
		{"coolest", PropertyTemperature, 100, "=true~153"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := start(t)
			h.lit(t)
			if err := h.Start(t.Context(), turn(hue.TypeLight, huetest.DeskLight, tt.property, tt.delta))(); err != nil {
				t.Fatalf("adjust: %v", err)
			}
			if got := strings.Join(h.bridge.Writes(), " "); got != huetest.DeskLight+tt.want {
				t.Errorf("writes: got = %q, want = %q", got, huetest.DeskLight+tt.want)
			}
		})
	}
}

func TestDialingGoesAroundTheColorWheel(t *testing.T) {
	h := start(t)
	if err := h.Start(t.Context(), Command{Operation: Color, Type: hue.TypeLight, ID: huetest.DeskLight, Color: "#ff0000"})(); err != nil {
		t.Fatalf("color: %v", err)
	}
	for _, step := range []struct {
		delta float64
		want  string
	}{{-100.0 / 3, "#0000ff"}, {200.0 / 3, "#00ff00"}} {
		// Returns once the last value is written, or at once if a writer is active.
		perform := h.Start(t.Context(), turn(hue.TypeLight, huetest.DeskLight, PropertyColor, step.delta))
		states := h.seen()
		got, _ := find(states[len(states)-1], huetest.DeskLight)
		if want, _ := hue.ParseColor(step.want); !near(got.Color, want) {
			t.Errorf("after %v: got = %s, want = %s", step.delta, got.Color, step.want)
		}
		if err := perform(); err != nil {
			t.Fatalf("adjust: %v", err)
		}
	}
}

func near(hex string, want hue.XY) bool {
	got, err := hue.ParseColor(hex)
	return err == nil && max(got.X-want.X, want.X-got.X, got.Y-want.Y, want.Y-got.Y) < 0.02
}

func TestGroupDialStartsAtItsLights(t *testing.T) {
	h := start(t)
	h.lit(t)
	h.wait(t, "temperature of the light", shows(huetest.OfficeGroup, 2732, ""))
	if err := h.Start(t.Context(), turn(hue.TypeGroupedLight, huetest.OfficeGroup, PropertyTemperature, 10))(); err != nil {
		t.Fatalf("adjust: %v", err)
	}
	if got, want := strings.Join(h.bridge.Writes(), " "), huetest.OfficeGroup+"=true~331"; got != want {
		t.Errorf("writes: got = %q, want = %q", got, want)
	}
}

func TestTwoDialsOnOneLight(t *testing.T) {
	h := start(t)
	h.lit(t)
	first := h.Start(t.Context(), turn(hue.TypeLight, huetest.DeskLight, PropertyBrightness, 10))
	second := h.Start(t.Context(), turn(hue.TypeLight, huetest.DeskLight, PropertyTemperature, 10))
	errs := make(chan error, 2)
	for _, perform := range []func() error{first, second} {
		go func() { errs <- perform() }()
	}
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatalf("adjust: %v", err)
		}
	}
	got := strings.Join(h.bridge.Writes(), " ")
	if !strings.Contains(got, "@60") || !strings.Contains(got, "~336") {
		t.Errorf("writes: got = %q, want both values", got)
	}
}

func TestColorDialsLeaveLightsOff(t *testing.T) {
	h := start(t)
	for _, property := range []Property{PropertyTemperature, PropertyColor} {
		if err := h.Start(t.Context(), turn(hue.TypeLight, huetest.DeskLight, property, 10))(); err != nil {
			t.Errorf("%s: %v", property, err)
		}
	}
	if got := h.bridge.Writes(); len(got) != 0 {
		t.Errorf("writes: got = %v, want none", got)
	}
}

func TestUnsupportedColors(t *testing.T) {
	h := start(t)
	for _, cmd := range []Command{
		{Operation: Temperature, Type: hue.TypeLight, ID: huetest.ShelfLight, Temperature: 4000},
		{Operation: Color, Type: hue.TypeLight, ID: huetest.ShelfLight, Color: "#ff0000"},
		{Operation: Color, Type: hue.TypeLight, ID: huetest.DeskLight, Color: "red"},
		{Operation: Temperature, Type: hue.TypeLight, ID: ""},
		turn(hue.TypeLight, huetest.ShelfLight, PropertyTemperature, 5),
		turn(hue.TypeLight, huetest.ShelfLight, PropertyColor, 5),
		turn(hue.TypeLight, huetest.DeskLight, "size", 5),
	} {
		if err := h.Start(t.Context(), cmd)(); hue.KindOf(err) != hue.KindInvalid {
			t.Errorf("%+v: got = %v, want kind %q", cmd, err, hue.KindInvalid)
		}
	}
	if got := h.bridge.Writes(); len(got) != 0 {
		t.Errorf("writes: got = %v, want none", got)
	}
}
