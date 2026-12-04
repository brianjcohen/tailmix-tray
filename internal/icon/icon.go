// Package icon draws the tray icon: two overlapping rings, one tailnet mixed
// with another. The rings are dimmed when offline, the lens where they
// overlap is filled when traffic leaves through an exit node, and an amber
// dot marks anything that needs the user's attention.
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
		fg.A = 0x70
		halo.A /= 2
	}

	const (
		s      = float64(Size)
		radius = s * 0.27
		stroke = s * 0.085
		offset = s * 0.15
	)
	cy := s / 2
	left, right := s/2-offset, s/2+offset

	img := image.NewNRGBA(image.Rect(0, 0, Size, Size))
	paint(img, func(x, y float64) (color.NRGBA, bool) {
		dl := math.Hypot(x-left, y-cy)
		dr := math.Hypot(x-right, y-cy)
		onRing := math.Abs(dl-radius) <= stroke/2 || math.Abs(dr-radius) <= stroke/2
		inLens := dl < radius && dr < radius
		nearRing := math.Abs(dl-radius) <= stroke/2+s*0.03 || math.Abs(dr-radius) <= stroke/2+s*0.03
		switch {
		case state.Alert && math.Hypot(x-s*0.80, y-s*0.80) <= s*0.15:
			return amber, true
		case state.Alert && math.Hypot(x-s*0.80, y-s*0.80) <= s*0.19:
			// Keep the dot apart from the rings.
			return color.NRGBA{}, true
		case onRing, inLens && state.Glyph == model.ExitNode:
			return fg, true
		case nearRing:
			return halo, true
		}
		return color.NRGBA{}, false
	})
	return img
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
