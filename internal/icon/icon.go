// Package icon draws the tray icon: a 3×3 grid of dots with the corners and
// the centre lit, an X of two lines of nodes crossing at this machine. All
// nine dots light up when traffic leaves through an exit node, only a faint
// X remains when offline, and the bottom-right dot turns amber when anything
// needs the user's attention.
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
	if state.Glyph == model.Offline {
		halo.A /= 2
	}

	faint := fg
	faint.A = 0x55
	if style == Template {
		faint.A = 0x48
	}

	const (
		s      = float64(Size)
		pitch  = s / 3    // spacing between dot centers
		radius = s * 0.12 // dot radius
		rim    = s * 0.03 // halo width around each dot
	)
	img := image.NewNRGBA(image.Rect(0, 0, Size, Size))
	paint(img, func(x, y float64) (color.NRGBA, bool) {
		col, row := min(int(x/pitch), 2), min(int(y/pitch), 2)
		d := math.Hypot(x-(float64(col)+0.5)*pitch, y-(float64(row)+0.5)*pitch)
		if state.Alert && col == 2 && row == 2 {
			if d <= radius*1.2 {
				return amber, true
			}
			return color.NRGBA{}, false
		}
		xDot := (col+row)%2 == 0 // corners and centre
		if state.Glyph == model.Offline && !xDot {
			// Offline keeps only a faint X, so it never shows a full grid
			// of faint dots like Tailscale's disconnected icon.
			return color.NRGBA{}, false
		}
		switch {
		case d <= radius:
			if lit(state.Glyph, col, row) {
				return fg, true
			}
			return faint, true
		case d <= radius+rim && halo.A > 0:
			return halo, true
		}
		return color.NRGBA{}, false
	})
	return img
}

// lit reports whether the dot in column col and row row is drawn at full
// strength for glyph: the X when online, every dot with an exit node, none
// offline (when only the X is drawn, faint).
func lit(glyph model.Glyph, col, row int) bool {
	switch glyph {
	case model.ExitNode:
		return true
	case model.Offline:
		return false
	}
	return (col+row)%2 == 0 // corners and centre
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
