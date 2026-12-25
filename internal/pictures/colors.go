package pictures

import (
	"image"
	"image/color"
	"math"
)

// The colours are those of the light theme in web/src/styles/tokens.css, whose tests say that they can be told apart. A
// picture has a ground of its own, so it looks the same in a dark mail program.
var (
	ground = solid(0xffffff)
	ink    = solid(0x1d1b17)
	muted  = solid(0x625e56)
	grid   = solid(0xe4e2dc)
	axis   = solid(0x858074)
)

// Other is the colour of what stands for several small groups. The others are from 1 to 8.
const Other = 0

var palette = [...]uint32{0x827d72, 0x3671d5, 0x28a1b3, 0xb07c0a, 0x61389b, 0xdd6889, 0x2e6b4d, 0x74913a, 0xa53921}

func rgb(hex uint32) color.RGBA {
	return color.RGBA{uint8(hex >> 16), uint8(hex >> 8), uint8(hex), 255} //nolint:gosec // Only these bits are wanted.
}

func solid(hex uint32) *image.Uniform { return image.NewUniform(rgb(hex)) }

// slot is a place in the palette. Unknown ones are Other.
func slot(number int) int {
	if number < 0 || number >= len(palette) {
		return Other
	}
	return number
}

func colorOf(number int) image.Image { return solid(palette[slot(number)]) }

// pale mixes a colour with the ground.
func pale(number int, share float64) *image.Uniform {
	return image.NewUniform(mixed(rgb(palette[slot(number)]), share))
}

func mixed(c color.RGBA, share float64) color.RGBA {
	mix := func(part uint8) uint8 { return uint8(math.Round(255 + (float64(part)-255)*share)) }
	return color.RGBA{mix(c.R), mix(c.G), mix(c.B), 255}
}

// texture is a colour with a pattern of its own, so that areas can be told apart without seeing colours.
type texture struct {
	dark, light color.RGBA
	number      int
}

func textured(number int) image.Image { return patterned(palette[slot(number)], slot(number)) }

// patterned is a colour with the pattern of a place in the palette. The first two have none.
func patterned(hex uint32, pattern int) image.Image {
	if pattern <= 1 {
		return solid(hex)
	}
	dark := rgb(hex)
	return &texture{dark, mixed(dark, 0.45), pattern}
}

func (*texture) ColorModel() color.Model { return color.RGBAModel }
func (*texture) Bounds() image.Rectangle { return image.Rect(-1e9, -1e9, 1e9, 1e9) }

// At implements image.Image.
func (t *texture) At(x, y int) color.Color {
	const period = 8.0
	px, py := (float64(x)+0.5)/scale, (float64(y)+0.5)/scale
	// stripe is how far a place is from the middle of the next stripe.
	stripe := func(at, period float64) float64 { return math.Abs(at - period*math.Round(at/period)) }
	rising, falling := stripe((px+py)/math.Sqrt2, period*0.75), stripe((px-py)/math.Sqrt2, period*0.75)
	distance, half := 0.0, 0.8
	switch t.number {
	case 2:
		distance = rising
	case 3:
		distance, half = math.Hypot(stripe(px, period*0.75), stripe(py, period*0.75)), 1.3
	case 4:
		distance = falling
	case 5:
		distance = stripe(py, period*0.75)
	case 6:
		distance = min(rising, falling)
	case 7:
		distance = stripe(px, period*0.75)
	default:
		distance, half = stripe((px+py)/math.Sqrt2, period*1.5), 2.6
	}
	share := min(max((half-distance)*scale+0.5, 0), 1)
	mix := func(from, to uint8) uint8 {
		return uint8(math.Round(float64(from) + (float64(to)-float64(from))*share))
	}
	return color.RGBA{mix(t.dark.R, t.light.R), mix(t.dark.G, t.light.G), mix(t.dark.B, t.light.B), 255}
}
