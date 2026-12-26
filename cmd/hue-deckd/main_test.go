package main

import (
	"strings"
	"testing"

	"github.com/cpanato/streamcontroller-hue/internal/hue"
	"github.com/cpanato/streamcontroller-hue/internal/session"
)

func TestParseCommand(t *testing.T) {
	for _, tt := range []struct {
		args string
		want session.Command
		ok   bool
	}{
		{"toggle light a", session.Command{Operation: session.Toggle, Type: hue.TypeLight, ID: "a"}, true},
		{"off group a", session.Command{Operation: session.TurnOff, Type: hue.TypeGroupedLight, ID: "a"}, true},
		{"brightness light a 40", session.Command{Operation: session.Brightness, Type: hue.TypeLight, ID: "a", Brightness: 40}, true},
		{"scene a", session.Command{Operation: session.Recall, Type: hue.TypeScene, ID: "a"}, true},
		{"", session.Command{}, false},
		{"toggle a", session.Command{}, false},
		{"toggle room a", session.Command{}, false},
		{"brightness light a", session.Command{}, false},
		{"brightness light a high", session.Command{}, false},
		{"recall light a", session.Command{}, false},
	} {
		t.Run(tt.args, func(t *testing.T) {
			got, err := parseCommand(strings.Fields(tt.args))
			if (err == nil) != tt.ok || got != tt.want {
				t.Errorf("parseCommand: got = %+v, %v, want = %+v, ok %t", got, err, tt.want, tt.ok)
			}
		})
	}
}
