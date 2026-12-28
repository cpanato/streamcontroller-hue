package hue

import (
	"fmt"
	"math"
)

// Range of color temperatures that Hue lights support, in mirek. A higher value
// is warmer.
const (
	MinMirek = 153
	MaxMirek = 500
)

// XY is a color in the CIE 1931 space, without its brightness.
type XY struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Color is the color of a light. Groups accept one but do not report it, so XY
// is nil for them.
type Color struct {
	XY *XY `json:"xy,omitempty"`
}

// ColorTemperature is the white tone of a light. Mirek is nil while the light
// shows a color, and always for groups.
type ColorTemperature struct {
	Mirek  *int         `json:"mirek,omitempty"`
	Schema *MirekSchema `json:"mirek_schema,omitempty"`
}

// MirekSchema is the range that a light supports.
type MirekSchema struct {
	Minimum int `json:"mirek_minimum"`
	Maximum int `json:"mirek_maximum"`
}

// Range returns the supported range, or the widest one if it is not known.
func (c ColorTemperature) Range() (minimum, maximum int) {
	if c.Schema == nil || c.Schema.Minimum <= 0 || c.Schema.Maximum <= c.Schema.Minimum {
		return MinMirek, MaxMirek
	}
	return c.Schema.Minimum, c.Schema.Maximum
}

// ParseColor converts an sRGB color such as "#ff8800". Its brightness is lost,
// so black and grays become white.
func ParseColor(hex string) (XY, error) {
	var r, g, b uint8
	if len(hex) != 7 {
		return XY{}, Errorf(KindInvalid, "%q is not a color", hex)
	}
	if _, err := fmt.Sscanf(hex, "#%02x%02x%02x", &r, &g, &b); err != nil {
		return XY{}, Errorf(KindInvalid, "%q is not a color", hex)
	}
	if r == 0 && g == 0 && b == 0 {
		r, g, b = 255, 255, 255
	}
	lr, lg, lb := linear(r), linear(g), linear(b)
	x := 0.4124*lr + 0.3576*lg + 0.1805*lb
	y := 0.2126*lr + 0.7152*lg + 0.0722*lb
	z := 0.0193*lr + 0.1192*lg + 0.9505*lb
	round := func(v float64) float64 { return math.Round(v*1e4) / 1e4 }
	return XY{X: round(x / (x + y + z)), Y: round(y / (x + y + z))}, nil
}

// Hex returns the closest sRGB color at full brightness.
func (c XY) Hex() string {
	r, g, b := c.rgb()
	return fmt.Sprintf("#%02x%02x%02x", gamma(r), gamma(g), gamma(b))
}

// Hue returns the angle of the color on the color wheel, from 0 to 360.
func (c XY) Hue() float64 {
	lr, lg, lb := c.rgb()
	r, g, b := float64(gamma(lr)), float64(gamma(lg)), float64(gamma(lb))
	high, low := max(r, g, b), min(r, g, b)
	if high == low {
		return 0
	}
	var sector float64
	switch high {
	case r:
		sector = (g - b) / (high - low)
	case g:
		sector = 2 + (b-r)/(high-low)
	default:
		sector = 4 + (r-g)/(high-low)
	}
	return math.Mod(sector*60+360, 360)
}

// HueHex returns the most vivid sRGB color at an angle of the color wheel.
func HueHex(degrees float64) string {
	channel := func(offset float64) uint8 {
		k := math.Mod(offset+math.Mod(degrees, 360)/60+6, 6)
		return uint8(math.Round(255 * (1 - max(0, min(k, 4-k, 1)))))
	}
	return fmt.Sprintf("#%02x%02x%02x", channel(5), channel(3), channel(1))
}

// rgb returns linear channels, scaled so that the highest is 1.
func (c XY) rgb() (r, g, b float64) {
	if c.Y <= 0 {
		return 1, 1, 1
	}
	x, z := c.X/c.Y, (1-c.X-c.Y)/c.Y
	r = max(0, 3.2406*x-1.5372-0.4986*z)
	g = max(0, -0.9689*x+1.8758+0.0415*z)
	b = max(0, 0.0557*x-0.2040+1.0570*z)
	high := max(r, g, b)
	return r / high, g / high, b / high
}

func linear(v uint8) float64 {
	c := float64(v) / 255
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

func gamma(c float64) uint8 {
	if c <= 0.0031308 {
		return uint8(math.Round(255 * 12.92 * c))
	}
	return uint8(math.Round(255 * (1.055*math.Pow(c, 1/2.4) - 0.055)))
}
