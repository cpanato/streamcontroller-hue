package huetest_test

import (
	"fmt"

	"github.com/cpanato/streamcontroller-hue/internal/huetest"
)

func ExampleNew() {
	bridge := huetest.New()
	defer bridge.Close()
	bridge.SetLight(huetest.DeskLight, true)
	fmt.Println(len(bridge.Pin()), len(bridge.Writes()))
	// Output: 64 0
}
