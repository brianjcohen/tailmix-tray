package icon

import (
	"bytes"
	"image/color"
	"image/png"
	"math"
	"testing"

	"github.com/brianjcohen/tailmix-tray/internal/model"
)

func TestStates(t *testing.T) {
	const (
		near, mid, far = Size / 6, Size / 2, Size * 5 / 6 // dot centers
		gapX           = (near + mid) / 2                 // between two dots in a row
	)
	var (
		ringX = int(math.Floor(radius - stroke/2)) // on a ring, right of its center
		haloX = int(math.Floor(radius + rim/2))    // in a dot's halo
	)
	xDots := [][2]int{{near, near}, {far, near}, {mid, mid}, {near, far}, {far, far}}
	edgeDots := [][2]int{{mid, near}, {near, mid}, {far, mid}, {mid, far}}
	opaque := func(c color.NRGBA) bool { return c.A == 0xff }
	glyphs := []model.Glyph{model.Offline, model.Online, model.ExitNode}

	for _, style := range []Style{ForDarkPanel, ForLightPanel, Template} {
		at := func(glyph model.Glyph, alert bool, x, y int) color.NRGBA {
			return Image(model.Icon{Glyph: glyph, Alert: alert}, style).NRGBAAt(x, y)
		}
		// Online: the X is filled; the edge dots, halos included, are gone.
		for _, p := range xDots {
			if c := at(model.Online, false, p[0], p[1]); !opaque(c) {
				t.Errorf("style %d: online X dot %v alpha %d, want filled", style, p, c.A)
			}
		}
		for _, p := range edgeDots {
			for _, g := range []model.Glyph{model.Online, model.Offline} {
				for _, dx := range []int{0, haloX} { // the dot, and its halo
					if c := at(g, false, p[0]+dx, p[1]); c.A != 0 {
						t.Errorf("style %d glyph %d: edge dot %v+%d alpha %d, want empty", style, g, p, dx, c.A)
					}
				}
			}
			// With an exit node every dot is filled.
			if c := at(model.ExitNode, false, p[0], p[1]); !opaque(c) {
				t.Errorf("style %d: exit-node edge dot %v alpha %d, want filled", style, p, c.A)
			}
		}
		// The gap between dots stays clear, even with all nine.
		for _, g := range glyphs {
			if c := at(g, false, gapX, near); c.A != 0 {
				t.Errorf("style %d glyph %d: gap between dots alpha %d, want clear", style, g, c.A)
			}
		}
		// Offline: the X as rings, hollow in the middle.
		for _, p := range xDots {
			if c := at(model.Offline, false, p[0], p[1]); c.A != 0 {
				t.Errorf("style %d: offline X dot %v center alpha %d, want hollow", style, p, c.A)
			}
			if c := at(model.Offline, false, p[0]+ringX, p[1]); !opaque(c) {
				t.Errorf("style %d: offline X dot %v ring alpha %d, want drawn", style, p, c.A)
			}
			// Rings have a halo inside as well as out, except in Template.
			// Probe the pixel holding the point midway through the inner
			// halo, measured from the ring's true center.
			cx := (math.Floor(float64(p[0])/pitch) + 0.5) * pitch
			hx := int(math.Floor(cx + radius - stroke - rim/4))
			if c := at(model.Offline, false, hx, p[1]); style != Template && c.A == 0 {
				t.Errorf("style %d: offline X dot %v has no inner halo", style, p)
			}
		}

		// The alert replaces the bottom-right dot with a triangle, in every
		// state: amber in its body, wide at the base and narrow at the top,
		// so it differs from a dot in shape as well as color.
		for _, g := range glyphs {
			if c := at(g, true, far, far); c != amber {
				t.Errorf("style %d glyph %d: alert body = %v, want amber", style, g, c)
			}
			if c := at(g, true, far+int(math.Floor(triHalf*0.6)), far+int(math.Floor(triBase*0.8))); c != amber {
				t.Errorf("style %d glyph %d: alert near a base corner = %v, want amber", style, g, c)
			}
			if c := at(g, true, far-5, far-7); opaque(c) {
				t.Errorf("style %d glyph %d: alert drawn beside its top, where a dot would be", style, g)
			}
			// It stays inside its cell, clear of the dots beside it, which
			// all nine are with an exit node.
			edgeOfCell := int(math.Floor(2 * pitch)) // the column and row just outside the alert's cell
			for _, p := range [][2]int{{edgeOfCell, far}, {far, edgeOfCell}, {edgeOfCell, Size - 2}} {
				if c := at(model.ExitNode, true, p[0], p[1]); c.A != 0 {
					t.Errorf("style %d: alert or its neighbor reaches %v: alpha %d", style, p, c.A)
				}
			}
			if c := at(g, false, far, far); c == amber {
				t.Errorf("style %d glyph %d: amber without an alert", style, g)
			}
			// Its outline, as around every other mark (#7).
			c := at(g, true, far, far+int(math.Floor(triBase+rim/2)))
			if hasHalo := style != Template; (c.A != 0 && c != amber) != hasHalo {
				t.Errorf("style %d glyph %d: alert outline = %v", style, g, c)
			}
		}
	}

	light := Image(model.Icon{Glyph: model.Online}, ForLightPanel).NRGBAAt(mid, mid)
	dark := Image(model.Icon{Glyph: model.Online}, ForDarkPanel).NRGBAAt(mid, mid)
	if light.R >= dark.R {
		t.Errorf("glyph for a light panel (%v) is not darker than for a dark one (%v)", light, dark)
	}
}

func TestPNG(t *testing.T) {
	img, err := png.Decode(bytes.NewReader(PNG(model.Icon{Glyph: model.ExitNode, Alert: true}, Template)))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != Size || b.Dy() != Size {
		t.Fatalf("size %v, want %d×%d", b, Size, Size)
	}
}
