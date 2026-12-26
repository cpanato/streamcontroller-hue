package session_test

import (
	"context"
	"fmt"

	"github.com/cpanato/streamcontroller-hue/internal/hue"
	"github.com/cpanato/streamcontroller-hue/internal/huetest"
	"github.com/cpanato/streamcontroller-hue/internal/session"
)

func ExampleSession() {
	bridge := huetest.New()
	defer bridge.Close()
	client, err := hue.New(hue.Credentials{Address: bridge.Address(), Pin: bridge.Pin(), Key: huetest.Key})
	if err != nil {
		panic(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	connected := make(chan struct{}, 1)
	s := session.New(client, func(state session.State) {
		if state.Connected {
			select {
			case connected <- struct{}{}:
			default:
			}
		}
	})
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.Run(ctx)
	}()
	<-connected
	fmt.Println(s.Toggle(ctx, hue.TypeLight, huetest.DeskLight))
	cancel()
	<-done
	// Output: true <nil>
}

func ExampleToggle() {
	bridge := huetest.New()
	defer bridge.Close()
	client, err := hue.New(hue.Credentials{Address: bridge.Address(), Pin: bridge.Pin(), Key: huetest.Key})
	if err != nil {
		panic(err)
	}
	defer client.Close()
	fmt.Println(session.Toggle(context.Background(), client, hue.TypeLight, huetest.DeskLight))
	// Output: true <nil>
}
