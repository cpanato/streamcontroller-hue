// Command fake-bridge runs the simulated Bridge for tests in other languages.
// It prints its address and pin, then obeys one command per line on stdin:
// "press", "on", "off", "remove", "drop" or "writes".
package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"github.com/cpanato/streamcontroller-hue/internal/huetest"
)

func main() {
	b := huetest.New()
	defer b.Close()
	fmt.Println(b.Address(), b.Pin())
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		switch scanner.Text() {
		case "press":
			b.PressLink()
		case "on", "off":
			b.SetLight(huetest.DeskLight, scanner.Text() == "on")
		case "remove":
			b.Remove(huetest.DeskLight)
		case "drop":
			b.DropStreams()
		case "writes":
			fmt.Println(strings.Join(b.Writes(), " "))
		}
	}
}
