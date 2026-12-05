package icon

import (
	"bytes"
	"image/color"
	"image/png"
	"testing"

	"github.com/brianjcohen/tailmix-tray/internal/model"
)

func TestStates(t *testing.T) {
	at := func(glyph model.Glyph, alert bool, style Style, x, y int) color.NRGBA {
		return Image(model.Icon{Glyph: glyph, Alert: alert}, style).NRGBAAt(x, y)
	}
	const (
		near, mid, far = Size / 6, Size / 2, Size * 5 / 6 // dot centers
	)
	full := func(c color.NRGBA) bool { return c.A == 0xff }

	// Online: the X (corners and centre) is lit, the edge dots are faint.
	for _, p := range [][2]int{{near, near}, {far, near}, {mid, mid}, {near, far}, {far, far}} {
		if c := at(model.Online, false, ForDarkPanel, p[0], p[1]); !full(c) {
			t.Errorf("online dot %v alpha %d, want lit", p, c.A)
		}
	}
	for _, p := range [][2]int{{mid, near}, {near, mid}, {far, mid}, {mid, far}} {
		if c := at(model.Online, false, ForDarkPanel, p[0], p[1]); full(c) || c.A == 0 {
			t.Errorf("online edge dot %v alpha %d, want faint", p, c.A)
		}
		if c := at(model.ExitNode, false, ForDarkPanel, p[0], p[1]); !full(c) {
			t.Errorf("exit-node edge dot %v alpha %d, want lit", p, c.A)
		}
	}
	// Offline: only the X remains, faint; the edge dots and their halos
	// are gone.
	for _, p := range [][2]int{{near, near}, {mid, mid}, {far, far}} {
		if c := at(model.Offline, false, ForDarkPanel, p[0], p[1]); full(c) || c.A == 0 {
			t.Errorf("offline X dot %v alpha %d, want faint", p, c.A)
		}
	}
	for _, p := range [][2]int{{mid, near}, {near, mid}, {far, mid}, {mid, far}} {
		for _, dx := range []int{0, Size / 8} { // centre, and the halo's edge
			if c := at(model.Offline, false, ForDarkPanel, p[0]+dx, p[1]); c.A != 0 {
				t.Errorf("offline edge dot %v+%d alpha %d, want empty", p, dx, c.A)
			}
		}
	}
	if c := at(model.Offline, true, ForDarkPanel, far, far); c != amber {
		t.Errorf("offline alert dot = %v, want amber", c)
	}
	// Between dots stays clear.
	if c := at(model.ExitNode, false, ForDarkPanel, Size/3, Size/3); c.A != 0 {
		t.Errorf("gap between dots alpha %d, want empty", c.A)
	}

	if c := at(model.Online, true, ForLightPanel, far, far); c != amber {
		t.Errorf("alert dot = %v, want amber", c)
	}
	if c := at(model.Online, false, ForLightPanel, far, far); c == amber {
		t.Error("alert dot drawn without an alert")
	}

	light := at(model.Online, false, ForLightPanel, mid, mid)
	dark := at(model.Online, false, ForDarkPanel, mid, mid)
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
