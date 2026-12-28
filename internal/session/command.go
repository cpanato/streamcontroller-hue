package session

import (
	"context"
	"math"
	"time"

	"github.com/cpanato/streamcontroller-hue/internal/hue"
)

const settleTimeout = 3 * time.Second

// Operation is what a command does to its target.
type Operation string

// Operations. Recall applies to scenes and the others to lights and groups.
const (
	Toggle     Operation = "toggle"
	TurnOn     Operation = "on"
	TurnOff    Operation = "off"
	Brightness Operation = "brightness"
	// Temperature and Color also turn the target on.
	Temperature Operation = "temperature"
	Color       Operation = "color"
	Recall      Operation = "recall"
	// Adjust changes Property by Delta. Only a Session supports it.
	Adjust Operation = "adjust"
)

// Property is what the Adjust operation changes.
type Property string

// Properties. A higher temperature is cooler, and colors go around the wheel.
const (
	PropertyBrightness  Property = "brightness"
	PropertyTemperature Property = "temperature"
	PropertyColor       Property = "color"
)

// Limits of the Temperature operation in kelvin.
const (
	minKelvin = 1e6 / hue.MaxMirek
	maxKelvin = 1e6 / hue.MinMirek
)

// Command changes one target.
type Command struct {
	Operation Operation `json:"operation"`
	Type      string    `json:"type"`
	ID        string    `json:"id"`
	// Brightness is a percentage from 1 to 100, for the Brightness operation.
	Brightness float64 `json:"brightness,omitempty"`
	// Temperature is in kelvin, for the Temperature operation.
	Temperature float64 `json:"temperature,omitempty"`
	// Color is an sRGB color such as "#ff8800", for the Color operation.
	Color string `json:"color,omitempty"`
	// Property is what Adjust changes, by default the brightness.
	Property Property `json:"property,omitempty"`
	// Delta is a percentage of the range of Property, for the Adjust operation.
	Delta float64 `json:"delta,omitempty"`
}

func (c Command) validate() error {
	valid, lights := false, c.Type == hue.TypeLight || c.Type == hue.TypeGroupedLight
	switch c.Operation {
	case Toggle, TurnOn, TurnOff, Color:
		valid = lights
	case Brightness:
		valid = lights && c.Brightness >= 1 && c.Brightness <= 100
	case Temperature:
		// The rounding of a conversion from mirek may exceed the limits.
		valid = lights && c.Temperature >= minKelvin-1 && c.Temperature <= maxKelvin+1
	case Recall:
		valid = c.Type == hue.TypeScene
	}
	if !valid || c.ID == "" {
		return hue.Errorf(hue.KindInvalid, "unsupported command %q for %q", c.Operation, c.Type)
	}
	return nil
}

// Execute performs a command and returns the resulting state, or nil for a scene. A toggle reads the current state and writes the opposite explicitly.
// When the outcome of a write is unknown, the state is read back and the write
// is never repeated.
func Execute(ctx context.Context, client *hue.Client, cmd Command) (*hue.Change, error) {
	if err := cmd.validate(); err != nil {
		return nil, err
	}
	if cmd.Operation == Recall {
		return nil, client.Recall(ctx, cmd.ID)
	}

	change := hue.Change{On: hue.On{On: cmd.Operation != TurnOff}}
	switch cmd.Operation {
	case Toggle:
		current, err := client.Get(ctx, cmd.Type, cmd.ID)
		if err != nil {
			return nil, err
		}
		if current.On == nil {
			return nil, hue.Errorf(hue.KindRejected, "%s %s has no power state", cmd.Type, cmd.ID)
		}
		change.On.On = !current.On.On
	case Brightness:
		change.Dimming = &hue.Dimming{Brightness: cmd.Brightness}
	case Temperature:
		change.ColorTemperature = &hue.ColorTemperature{Mirek: new(int(math.Round(1e6 / cmd.Temperature)))}
	case Color:
		xy, err := hue.ParseColor(cmd.Color)
		if err != nil {
			return nil, err
		}
		change.Color = &hue.Color{XY: &xy}
	}

	err := client.Set(ctx, cmd.Type, cmd.ID, change)
	if err == nil {
		return &change, nil
	}
	if kind := hue.KindOf(err); kind != hue.KindTimeout && kind != hue.KindUnreachable {
		return nil, err
	}
	// The command deadline is spent, so the check needs its own.
	settle, cancel := context.WithTimeout(context.WithoutCancel(ctx), settleTimeout)
	defer cancel()
	after, readErr := client.Get(settle, cmd.Type, cmd.ID)
	if readErr != nil || !matches(after, change) {
		return nil, err
	}
	return &change, nil
}

func matches(r hue.Resource, change hue.Change) bool {
	if r.On == nil || *r.On != change.On {
		return false
	}
	// The Bridge rounds values to what the lamp can show. Groups do not report
	// colors, so their outcome stays unknown.
	switch {
	case change.Dimming != nil:
		return r.Dimming != nil && math.Abs(r.Dimming.Brightness-change.Dimming.Brightness) <= 1
	case change.ColorTemperature != nil:
		got := r.ColorTemperature
		return got != nil && got.Mirek != nil && max(*got.Mirek-*change.ColorTemperature.Mirek, *change.ColorTemperature.Mirek-*got.Mirek) <= 1
	case change.Color != nil:
		if r.Color == nil || r.Color.XY == nil {
			return false
		}
		return math.Hypot(r.Color.XY.X-change.Color.XY.X, r.Color.XY.Y-change.Color.XY.Y) <= 0.02
	}
	return true
}
