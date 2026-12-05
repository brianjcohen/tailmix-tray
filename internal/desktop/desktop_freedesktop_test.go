//go:build (linux || freebsd || openbsd || netbsd) && !android

package desktop

import (
	"os"
	"path/filepath"
	"slices"
	"syscall"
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

	// Plasma uses only the first colors file it finds: a user copy of a
	// theme overrides the system one, even when the copy has no window
	// background of its own.
	write(filepath.Join(user, "plasmarc"), "[Theme]\nname=openSUSEdark\n")
	theme(userData, "openSUSEdark", "250,250,250")
	if got := plasmaPanel(configs, datas); got != Light {
		t.Errorf("user theme copy: plasmaPanel = %v, want Light", got)
	}
	write(filepath.Join(userData, "plasma", "desktoptheme", "openSUSEdark", "colors"), "[Colors:View]\nBackgroundNormal=0,0,0\n")
	if got := plasmaPanel(configs, datas); got != Unknown {
		t.Errorf("user theme copy without a window color: plasmaPanel = %v, want Unknown", got)
	}
	// A colors path that is not a regular file is skipped, as Plasma does.
	userColors := filepath.Join(userData, "plasma", "desktoptheme", "openSUSEdark", "colors")
	if err := os.Remove(userColors); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(userColors, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := plasmaPanel(configs, datas); got != Dark {
		t.Errorf("colors directory in the user copy: plasmaPanel = %v, want Dark from the system copy", got)
	}
	if err := os.Remove(userColors); err != nil {
		t.Fatal(err)
	}
	// A FIFO is skipped too, instead of blocking the read.
	if err := syscall.Mkfifo(userColors, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := plasmaPanel(configs, datas); got != Dark {
		t.Errorf("colors FIFO in the user copy: plasmaPanel = %v, want Dark from the system copy", got)
	}
	if err := syscall.Mkfifo(filepath.Join(user, "plasmarc.fifo"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := kconfigValue([]string{filepath.Join(user, "plasmarc.fifo")}, "Theme", "name"); ok {
		t.Error("read a value from a FIFO")
	}
	if err := os.Remove(userColors); err != nil {
		t.Fatal(err)
	}
	theme(userData, "openSUSEdark", "#31363b")
	if got := plasmaPanel(configs, datas); got != Dark {
		t.Errorf("hex color: plasmaPanel = %v, want Dark", got)
	}
}

func TestKConfigValue(t *testing.T) {
	dir := t.TempDir()
	file := func(name, body string) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	t.Setenv("TRAY_TEST_THEME", "fromenv")
	cases := []struct {
		name      string
		user, sys string
		want      string
		wantOK    bool
	}{
		{"user overrides system", "[Theme]\nname=u\n", "[Theme]\nname=s\n", "u", true},
		{"system when the user has none", "[Other]\nname=u\n", "[Theme]\nname=s\n", "s", true},
		{"last entry in a file wins", "[Theme]\nname=a\nname=b\n", "", "b", true},
		{"group can repeat", "[Theme]\nname=a\n[Other]\nx=1\n[Theme]\nname=b\n", "", "b", true},
		{"immutable group", "[Theme]\nname=u\n", "[Theme][$i]\nname=s\n", "s", true},
		{"immutable key", "[Theme]\nname=u\n", "[Theme]\nname[$i]=s\n", "s", true},
		{"immutable file", "[Theme]\nname=u\n", "[$i]\n[Theme]\nname=s\n", "s", true},
		{"immutable file after a default-group entry", "[Theme]\nname=u\n", "x=1\n[$i]\n[Theme]\nname=s\n", "s", true},
		{"immutable file after a group", "[Theme]\nname=u\n", "[Other]\na=1\n[$i]\n[Theme]\nname=s\n", "s", true},
		{"lock ends at the next header of the group", "", "[Theme][$i]\nother=1\n[Theme]\nname=a\nname=b\n", "b", true},
		{"immutable key holds in its own file", "", "[Theme]\nname[$i]=s\nname=t\n", "s", true},
		{"immutable group holds in its own file", "", "[Theme][$i]\nname=s\nname=t\n", "s", true},
		{"immutable group without the key", "[Theme]\nname=u\n", "[Theme][$i]\nother=1\n", "", false},
		{"expansion", "[Theme]\nname[$e]=${TRAY_TEST_THEME}\n", "", "fromenv", true},
		{"literal dollar", "[Theme]\nname[$e]=a$$b\n", "", "a$b", true},
		{"odd dollars kept", "[Theme]\nname[$e]=a$-b${c$(d)$\n", "", "a$-b${c$(d)$", true},
		{"plain variable", "[Theme]\nname[$e]=x$TRAY_TEST_THEME.y\n", "", "xfromenv.y", true},
		{"hex escape", "[Theme]\nname=my\\x2dtheme\n", "", "my-theme", true},
		{"no expansion without the flag", "[Theme]\nname=$TRAY_TEST_THEME\n", "", "$TRAY_TEST_THEME", true},
		{"localized key ignored", "[Theme]\nname[de]=x\nname[de][$i]=y\n", "[Theme]\nname=s\n", "s", true},
		{"deleted key", "[Theme]\nname[$d]=\n", "[Theme]\nname=s\n", "", false},
		{"escapes", "[Theme]\nname=\\sa\\\\b\n", "", " a\\b", true},
		{"comments and spaces", "# c\n[Theme]\n  name = u \n", "", "u", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			paths := []string{file("user", c.user), file("sys", c.sys), filepath.Join(dir, "missing")}
			got, ok := kconfigValue(paths, "Theme", "name")
			if got != c.want || ok != c.wantOK {
				t.Errorf("kconfigValue = %q, %v; want %q, %v", got, ok, c.want, c.wantOK)
			}
		})
	}
}

func TestParseKColor(t *testing.T) {
	cases := []struct {
		in      string
		r, g, b int
		ok      bool
	}{
		{"49,54,59", 49, 54, 59, true},
		{" 239, 240, 241 ", 239, 240, 241, true},
		{"1,2,3,128", 1, 2, 3, true},
		{"#31363b", 0x31, 0x36, 0x3b, true},
		{"#ff31363b", 0x31, 0x36, 0x3b, true},
		{"#fff", 255, 255, 255, true},
		{"256,0,0", 0, 0, 0, false},
		{"1,2", 0, 0, 0, false},
		{"49,54,59,abc", 0, 0, 0, false},
		{"#12345", 0, 0, 0, false},
		{"black", 0, 0, 0, false},
	}
	for _, c := range cases {
		r, g, b, ok := parseKColor(c.in)
		if ok != c.ok || ok && (r != c.r || g != c.g || b != c.b) {
			t.Errorf("parseKColor(%q) = %d,%d,%d,%v; want %d,%d,%d,%v", c.in, r, g, b, ok, c.r, c.g, c.b, c.ok)
		}
	}
}

func TestConfigDirsKDEDefaults(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("XDG_CONFIG_DIRS", "/etc/xdg")
	if got := configDirs(); !slices.Equal(got, []string{home, "/etc/xdg"}) {
		t.Errorf("without kdedefaults: %v", got)
	}
	kd := filepath.Join(home, "kdedefaults")
	if err := os.Mkdir(kd, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := configDirs(); !slices.Equal(got, []string{home, kd, "/etc/xdg"}) {
		t.Errorf("kdedefaults not added after the user's directory: %v", got)
	}
	t.Setenv("XDG_CONFIG_DIRS", "/etc/xdg:"+kd+"/")
	if got := configDirs(); !slices.Equal(got, []string{home, "/etc/xdg", kd + "/"}) {
		t.Errorf("kdedefaults already listed should be left in place: %v", got)
	}
}
