package session

import (
	"context"
	"time"

	"github.com/cpanato/streamcontroller-hue/internal/hue"
)

const settleTimeout = 3 * time.Second

// Toggle reads the current power state of a light or grouped light, writes the
// opposite one explicitly and returns it. When the outcome of the write is
// unknown it reads the state back instead of writing again.
func Toggle(ctx context.Context, client *hue.Client, rtype, id string) (bool, error) {
	current, err := client.Get(ctx, rtype, id)
	if err != nil {
		return false, err
	}
	if current.On == nil {
		return false, hue.Errorf(hue.KindRejected, "%s %s has no power state", rtype, id)
	}
	want := !current.On.On
	err = client.SetOn(ctx, rtype, id, want)
	if err == nil {
		return want, nil
	}
	if kind := hue.KindOf(err); kind != hue.KindTimeout && kind != hue.KindUnreachable {
		return false, err
	}

	// The command deadline is spent, so the check needs its own.
	settle, cancel := context.WithTimeout(context.WithoutCancel(ctx), settleTimeout)
	defer cancel()
	after, readErr := client.Get(settle, rtype, id)
	if readErr != nil || after.On == nil || after.On.On != want {
		return false, err
	}
	return want, nil
}
