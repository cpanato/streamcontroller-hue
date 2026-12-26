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
	Recall     Operation = "recall"
	// Adjust changes the brightness by Delta. Only a Session supports it.
	Adjust Operation = "adjust"
)

// Command changes one target.
type Command struct {
	Operation Operation `json:"operation"`
	Type      string    `json:"type"`
	ID        string    `json:"id"`
	// Brightness is a percentage from 1 to 100, for the Brightness operation.
	Brightness float64 `json:"brightness,omitempty"`
	// Delta is a number of percentage points, for the Adjust operation.
	Delta float64 `json:"delta,omitempty"`
}

func (c Command) validate() error {
	valid := false
	switch c.Operation {
	case Toggle, TurnOn, TurnOff:
		valid = c.Type == hue.TypeLight || c.Type == hue.TypeGroupedLight
	case Brightness:
		valid = (c.Type == hue.TypeLight || c.Type == hue.TypeGroupedLight) && c.Brightness >= 1 && c.Brightness <= 100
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
	// The Bridge rounds brightness to the steps of the lamp.
	return change.Dimming == nil || r.Dimming != nil && math.Abs(r.Dimming.Brightness-change.Dimming.Brightness) <= 1
}
