package icon

import (
	"bytes"
	"image/png"
	"testing"

	"github.com/brianjcohen/tailmix-tray/internal/model"
)

func TestStates(t *testing.T) {
	const s = Size
	alpha := func(state model.Icon, style Style, x, y int) uint8 {
		return Image(state, style).NRGBAAt(x, y).A
	}
	center := s / 2 // inside the lens where the rings overlap
	if a := alpha(model.Icon{Glyph: model.Online}, ForDarkPanel, center, center); a != 0 {
		t.Errorf("lens alpha online = %d, want empty", a)
	}
	if a := alpha(model.Icon{Glyph: model.ExitNode}, ForDarkPanel, center, center); a != 0xff {
		t.Errorf("lens alpha with exit node = %d, want filled", a)
	}

	// A point on the left ring is fainter offline.
	ringX := 5 // the left ring's leftmost stroke: center 22.4, radius 17.3
	online := alpha(model.Icon{Glyph: model.Online}, ForDarkPanel, ringX, center)
	offline := alpha(model.Icon{Glyph: model.Offline}, ForDarkPanel, ringX, center)
	if online != 0xff || offline >= online {
		t.Errorf("ring alpha online %d, offline %d; want opaque, then fainter", online, offline)
	}

	dot := 51 // the alert dot's center, at 0.8 of the size
	if c := Image(model.Icon{Glyph: model.Online, Alert: true}, ForLightPanel).NRGBAAt(dot, dot); c != amber {
		t.Errorf("alert dot = %v, want amber", c)
	}
	if a := alpha(model.Icon{Glyph: model.Online}, ForLightPanel, dot, dot); a == 0xff {
		t.Error("alert dot drawn without an alert")
	}

	light := Image(model.Icon{Glyph: model.Online}, ForLightPanel).NRGBAAt(ringX, center)
	dark := Image(model.Icon{Glyph: model.Online}, ForDarkPanel).NRGBAAt(ringX, center)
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
