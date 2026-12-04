//go:build (linux || freebsd || openbsd || netbsd) && !android

package desktop

import "testing"

func TestMenuLabel(t *testing.T) {
	// dbusmenu reads "_" as a mnemonic marker and "__" as an underscore.
	if got := MenuLabel("Allow john_doe to control tailmix…"); got != "Allow john__doe to control tailmix…" {
		t.Fatalf("MenuLabel = %q", got)
	}
}
