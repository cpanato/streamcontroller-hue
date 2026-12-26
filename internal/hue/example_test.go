package hue_test

import (
	"context"
	"fmt"

	"github.com/cpanato/streamcontroller-hue/internal/hue"
	"github.com/cpanato/streamcontroller-hue/internal/huetest"
)

func Example() {
	bridge := huetest.New()
	defer bridge.Close()
	ctx := context.Background()

	info, err := hue.Probe(ctx, bridge.Address())
	if err != nil {
		panic(err)
	}
	bridge.PressLink()
	creds, err := hue.Pair(ctx, info.Address, info.Pin)
	if err != nil {
		panic(err)
	}
	client, err := hue.New(creds)
	if err != nil {
		panic(err)
	}
	defer client.Close()

	if err := client.Set(ctx, hue.TypeLight, huetest.DeskLight, hue.Change{On: hue.On{On: true}}); err != nil {
		panic(err)
	}
	light, err := client.Get(ctx, hue.TypeLight, huetest.DeskLight)
	if err != nil {
		panic(err)
	}
	fmt.Println(light.Metadata.Name, light.On.On)
	// Output: Lamp true
}
