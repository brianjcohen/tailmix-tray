//go:build (linux || freebsd || openbsd || netbsd) && !android

package desktop

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMenuLabel(t *testing.T) {
	// dbusmenu reads "_" as a mnemonic marker and "__" as an underscore.
	if got := MenuLabel("Allow john_doe to control tailmix…"); got != "Allow john__doe to control tailmix…" {
		t.Fatalf("MenuLabel = %q", got)
	}
}

func TestPlasmaPanel(t *testing.T) {
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	user, sysConf := filepath.Join(root, "config"), filepath.Join(root, "etc-xdg")
	userData, sysData := filepath.Join(root, "data"), filepath.Join(root, "usr-share")
	theme := func(dir, name, bg string) {
		write(filepath.Join(dir, "plasma", "desktoptheme", name, "colors"),
			"[Colors:View]\nBackgroundNormal=255,255,255\n\n[Colors:Window]\nBackgroundNormal="+bg+"\n")
	}
	theme(sysData, "openSUSEdark", "49,54,59")
	theme(sysData, "breeze-light", "239, 240, 241")
	write(filepath.Join(sysData, "plasma", "desktoptheme", "default", "metadata.json"), "{}")
	configs, datas := []string{user, sysConf}, []string{userData, sysData}

	cases := []struct {
		name     string
		userRC   string
		systemRC string
		want     Theme
	}{
		{"dark theme from the user's plasmarc", "[Theme]\nname=openSUSEdark\n", "", Dark},
		{"light theme, spaces in the color", "[Theme]\nname=breeze-light\n", "", Light},
		{"system default when the user sets none", "", "[Theme]\nname=openSUSEdark\n", Dark},
		{"user setting wins", "[Theme]\nname=breeze-light\n", "[Theme]\nname=openSUSEdark\n", Light},
		{"theme without colors follows the color scheme", "[Theme]\nname=default\n", "", Unknown},
		{"no plasmarc: default theme", "", "", Unknown},
		{"name from another section is ignored", "[Other]\nname=openSUSEdark\n", "", Unknown},
		{"path in the name is refused", "[Theme]\nname=../../usr-share/plasma/desktoptheme/openSUSEdark\n", "", Unknown},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			os.Remove(filepath.Join(user, "plasmarc"))
			os.Remove(filepath.Join(sysConf, "plasmarc"))
			if c.userRC != "" {
				write(filepath.Join(user, "plasmarc"), c.userRC)
			}
			if c.systemRC != "" {
				write(filepath.Join(sysConf, "plasmarc"), c.systemRC)
			}
			if got := plasmaPanel(configs, datas); got != c.want {
				t.Errorf("plasmaPanel = %v, want %v", got, c.want)
			}
		})
	}

	// A user copy of a theme overrides the system one.
	write(filepath.Join(user, "plasmarc"), "[Theme]\nname=openSUSEdark\n")
	theme(userData, "openSUSEdark", "250,250,250")
	if got := plasmaPanel(configs, datas); got != Light {
		t.Errorf("user theme copy: plasmaPanel = %v, want Light", got)
	}
}
