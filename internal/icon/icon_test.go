package icon

import (
	"bytes"
	"image/color"
	"image/png"
	"testing"

	"github.com/brianjcohen/tailmix-tray/internal/model"
)

func TestStates(t *testing.T) {
	const (
		near, mid, far = Size / 6, Size / 2, Size * 5 / 6 // dot centers
		ringX          = 6                                // on the ring of a dot centered at Size/6 + 6
	)
	xDots := [][2]int{{near, near}, {far, near}, {mid, mid}, {near, far}, {far, far}}
	edgeDots := [][2]int{{mid, near}, {near, mid}, {far, mid}, {mid, far}}
	opaque := func(c color.NRGBA) bool { return c.A == 0xff }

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
			for _, dx := range []int{0, Size / 8} { // the dot, and its halo
				if c := at(model.Online, false, p[0]+dx, p[1]); c.A != 0 {
					t.Errorf("style %d: online edge dot %v+%d alpha %d, want empty", style, p, dx, c.A)
				}
			}
			// With an exit node every dot is filled.
			if c := at(model.ExitNode, false, p[0], p[1]); !opaque(c) {
				t.Errorf("style %d: exit-node edge dot %v alpha %d, want filled", style, p, c.A)
			}
		}
		// Offline: the X as rings, hollow in the middle, no edge dots.
		for _, p := range xDots[:4] { // the alert covers the last
			if c := at(model.Offline, false, p[0], p[1]); c.A != 0 {
				t.Errorf("style %d: offline X dot %v center alpha %d, want hollow", style, p, c.A)
			}
			if c := at(model.Offline, false, p[0]+ringX, p[1]); !opaque(c) {
				t.Errorf("style %d: offline X dot %v ring alpha %d, want drawn", style, p, c.A)
			}
		}
		for _, p := range edgeDots {
			if c := at(model.Offline, false, p[0], p[1]); c.A != 0 {
				t.Errorf("style %d: offline edge dot %v alpha %d, want empty", style, p, c.A)
			}
		}
		// The alert turns the bottom-right dot amber in every state.
		for _, g := range []model.Glyph{model.Offline, model.Online, model.ExitNode} {
			if c := at(g, true, far, far); c != amber {
				t.Errorf("style %d glyph %d: alert dot = %v, want amber", style, g, c)
			}
			if c := at(g, false, far, far); c == amber {
				t.Errorf("style %d glyph %d: amber without an alert", style, g)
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
