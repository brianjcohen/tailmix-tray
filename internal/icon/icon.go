// Package icon draws the tray icon from a 3×3 grid of dots. Connected, the
// corners and centre are filled: an X of two lines of nodes crossing at this
// machine. With an exit node all nine dots are filled. Offline, the X is
// drawn as hollow rings, a shape rather than only a dimmer color, so it
// reads at small sizes and in one-color menu bars. When anything needs the
// user's attention, the bottom-right dot becomes an amber warning triangle:
// a shape of its own, so it still shows where the host draws the icon in
// one color, as macOS does.
package icon

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"

	"github.com/brianjcohen/tailmix-tray/internal/model"
)

// Size is the icon's width and height in pixels. Tray hosts scale it down.
const Size = 64

// Style picks colors for the panel behind the icon.
type Style int

const (
	// ForDarkPanel draws a light glyph.
	ForDarkPanel Style = iota
	// ForLightPanel draws a dark glyph.
	ForLightPanel
	// Template draws a black glyph that the host recolors, as macOS does for
	// menu bar template images.
	Template
)

var amber = color.NRGBA{0xf2, 0xa1, 0x2c, 0xff}

const (
	pitch  = float64(Size) / 3    // spacing between dot centers
	radius = float64(Size) * 0.12 // dot radius
	stroke = float64(Size) * 0.05 // ring width when offline
	rim    = float64(Size) * 0.03 // halo width around each mark, inside rings too
)

// Image draws the icon for state.
func Image(state model.Icon, style Style) *image.NRGBA {
	fg := color.NRGBA{0xf4, 0xf4, 0xf4, 0xff}
	halo := color.NRGBA{0x10, 0x10, 0x10, 0x60}
	switch style {
	case ForLightPanel:
		fg = color.NRGBA{0x26, 0x26, 0x26, 0xff}
		halo = color.NRGBA{0xff, 0xff, 0xff, 0x60}
	case Template:
		fg = color.NRGBA{0, 0, 0, 0xff}
		halo = color.NRGBA{}
	}
	img := image.NewNRGBA(image.Rect(0, 0, Size, Size))
	paint(img, func(x, y float64) (color.NRGBA, bool) {
		col, row := min(int(x/pitch), 2), min(int(y/pitch), 2)
		d := math.Hypot(x-(float64(col)+0.5)*pitch, y-(float64(row)+0.5)*pitch)
		if state.Alert && col == 2 && row == 2 {
			switch triangle(x-(2.5*pitch), y-(2.5*pitch)) {
			case inside:
				return amber, true
			case edge:
				if halo.A > 0 {
					return halo, true
				}
			}
			return color.NRGBA{}, false
		}
		switch dotShape(state.Glyph, col, row) {
		case filled:
			if d <= radius {
				return fg, true
			}
		case ring:
			if d <= radius && d >= radius-stroke {
				return fg, true
			}
			if d < radius-stroke && d >= radius-stroke-rim && halo.A > 0 {
				return halo, true
			}
		default:
			return color.NRGBA{}, false
		}
		if d > radius && d <= radius+rim && halo.A > 0 {
			return halo, true
		}
		return color.NRGBA{}, false
	})
	return img
}

type place int

const (
	outside place = iota
	edge          // within the halo's width of the shape
	inside
)

// triangle places the point (dx, dy), relative to the alert cell's center,
// against the warning triangle: point up, base down, a little larger than a
// dot so it reads as a different shape.
func triangle(dx, dy float64) place {
	h := radius * 2.7 // height
	top, base := -h*0.55, h*0.45
	halfWidth := func(y float64) float64 { return (y - top) / (base - top) * h * 0.62 }
	switch {
	case dy >= top && dy <= base && math.Abs(dx) <= halfWidth(dy):
		return inside
	case dy >= top-rim && dy <= base+rim && math.Abs(dx) <= halfWidth(dy)+rim*1.3:
		return edge
	}
	return outside
}

type shape int

const (
	none shape = iota
	filled
	ring
)

// dotShape returns how the dot in column col and row row is drawn for
// glyph: the X filled when online, all nine filled with an exit node, and
// the X as rings offline.
func dotShape(glyph model.Glyph, col, row int) shape {
	if glyph == model.ExitNode {
		return filled
	}
	if (col+row)%2 != 0 { // not a corner or the centre
		return none
	}
	if glyph == model.Offline {
		return ring
	}
	return filled
}

// PNG returns the icon for state encoded as PNG.
func PNG(state model.Icon, style Style) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, Image(state, style)); err != nil {
		panic(err) // Encoding an in-memory NRGBA image cannot fail.
	}
	return b.Bytes()
}

// paint fills img from shade, which returns a point's color and whether it
// covers the point, antialiasing by sampling each pixel 4×4 times.
func paint(img *image.NRGBA, shade func(x, y float64) (color.NRGBA, bool)) {
	const n = 4
	for py := range Size {
		for px := range Size {
			var r, g, b, a float64
			for sy := range n {
				for sx := range n {
					c, ok := shade(float64(px)+(float64(sx)+0.5)/n, float64(py)+(float64(sy)+0.5)/n)
					if !ok {
						continue
					}
					w := float64(c.A) / 255
					r += float64(c.R) * w
					g += float64(c.G) * w
					b += float64(c.B) * w
					a += w
				}
			}
			if a == 0 {
				continue
			}
			img.SetNRGBA(px, py, color.NRGBA{
				R: uint8(r / a), G: uint8(g / a), B: uint8(b / a),
				A: uint8(math.Round(a / (n * n) * 255)),
			})
		}
	}
}
