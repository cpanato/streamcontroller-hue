package hue

import (
	"math"
	"testing"
)

func TestParseColor(t *testing.T) {
	for _, tt := range []struct {
		hex  string
		want XY
		back string
	}{
		{"#ff0000", XY{0.6401, 0.33}, "#ff0000"},
		{"#00ff00", XY{0.3, 0.6}, "#00ff00"},
		{"#0000ff", XY{0.15, 0.06}, "#0000ff"},
		{"#ffffff", XY{0.3127, 0.329}, "#ffffff"},
		{"#000000", XY{0.3127, 0.329}, "#ffffff"},
		{"#808080", XY{0.3127, 0.329}, "#ffffff"},
	} {
		got, err := ParseColor(tt.hex)
		if err != nil {
			t.Fatalf("ParseColor(%q): %v", tt.hex, err)
		}
		if math.Abs(got.X-tt.want.X) > 0.001 || math.Abs(got.Y-tt.want.Y) > 0.001 {
			t.Errorf("ParseColor(%q): got = %v, want = %v", tt.hex, got, tt.want)
		}
		if back := got.Hex(); !similar(back, tt.back) {
			t.Errorf("Hex of %q: got = %s, want = %s", tt.hex, back, tt.back)
		}
	}
	for _, bad := range []string{"", "red", "#fff", "#gg0000", "ff0000#", "#ff00001"} {
		if _, err := ParseColor(bad); KindOf(err) != KindInvalid {
			t.Errorf("ParseColor(%q): got = %v, want kind %q", bad, err, KindInvalid)
		}
	}
}

// similar tolerates the rounding of the conversion.
func similar(a, b string) bool {
	for i := 1; i < 7; i += 2 {
		if math.Abs(float64(channelOf(a, i))-float64(channelOf(b, i))) > 8 {
			return false
		}
	}
	return true
}

func channelOf(hex string, at int) (v int) {
	for _, c := range hex[at : at+2] {
		v *= 16
		if c >= 'a' {
			v += int(c-'a') + 10
		} else {
			v += int(c - '0')
		}
	}
	return v
}

// The dial reads the hue back from the light, so it must survive the round trip.
func TestHueRoundTrip(t *testing.T) {
	for degrees := 0.0; degrees < 360; degrees += 5 {
		xy, err := ParseColor(HueHex(degrees))
		if err != nil {
			t.Fatalf("ParseColor: %v", err)
		}
		diff := math.Abs(xy.Hue() - degrees)
		if min(diff, 360-diff) > 2 {
			t.Errorf("hue: got = %.1f, want = %.1f", xy.Hue(), degrees)
		}
	}
	if got := HueHex(-60); got != "#ff00ff" {
		t.Errorf("negative angle: got = %s, want = #ff00ff", got)
	}
}

func TestDegenerateColors(t *testing.T) {
	for _, xy := range []XY{{}, {X: 1}, {X: 0.7, Y: 0.3}, {X: 0.17, Y: 0.7}, {X: 0.1532, Y: 0.0475}} {
		if hue := xy.Hue(); math.IsNaN(hue) || hue < 0 || hue >= 360 {
			t.Errorf("Hue of %v: got = %v", xy, hue)
		}
		if hex := xy.Hex(); len(hex) != 7 {
			t.Errorf("Hex of %v: got = %q", xy, hex)
		}
	}
}
