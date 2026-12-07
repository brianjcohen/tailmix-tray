//go:build (linux || freebsd || openbsd || netbsd) && !android

package desktop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/godbus/dbus/v5"
)

// Notify shows a desktop notification through the freedesktop.org
// notification service, which every major desktop and most notification
// daemons (dunst, mako, swaync) provide.
func Notify(title, body string) error {
	conn, err := dbus.SessionBus()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	obj := conn.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications")
	return obj.CallWithContext(ctx, "org.freedesktop.Notifications.Notify", 0,
		"tailmix", uint32(0), "network-vpn", title, body,
		[]string{}, map[string]dbus.Variant{}, int32(8000)).Err
}

// RunAsAdmin runs a program as root after the desktop's polkit agent asks
// for an administrator's password. Every major desktop runs a polkit agent.
func RunAsAdmin(ctx context.Context, path string, args ...string) error {
	if _, err := exec.LookPath("pkexec"); err != nil {
		return errors.New("pkexec (polkit) is not installed")
	}
	cmd := exec.CommandContext(ctx, "pkexec", append([]string{path}, args...)...)
	// Ask pkexec to stop rather than killing it, so it can withdraw its
	// request and the polkit agent can close the password dialog.
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	if cmd.ProcessState != nil && cmd.ProcessState.Success() {
		// It finished, even if the time limit passed meanwhile and Wait
		// reports that: once authorized, the root program ignores the
		// stop signal and goes on to do its work.
		return nil
	}
	if ctxErr := promptContextErr(ctx); ctxErr != nil {
		return ctxErr
	}
	msg := strings.TrimSpace(string(out))
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		switch exit.ExitCode() {
		case 126: // The user dismissed the prompt.
			return ErrCanceled
		case 127:
			// Not authorized, no polkit agent to ask, or the program
			// could not be run; pkexec says which.
			if msg == "" {
				msg = "not authorized; is a polkit authentication agent running?"
			}
			return errors.New(msg)
		}
	}
	if msg != "" {
		return fmt.Errorf("%w: %s", err, msg)
	}
	return err
}

// MenuLabel escapes text for a dbusmenu label, where "_" marks a keyboard
// mnemonic.
func MenuLabel(text string) string { return strings.ReplaceAll(text, "_", "__") }

// OpenURL opens url in the user's browser.
func OpenURL(url string) error {
	cmd := exec.Command("xdg-open", url)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait() // Reap it, so it does not linger as a zombie.
	return nil
}

// PanelTheme guesses the panel's color scheme. GNOME's top bar is dark
// whatever the color scheme, so GNOME-based desktops are Dark. On KDE Plasma
// the panel takes its colors from the Plasma theme, which is read first.
// Otherwise, and for Plasma themes without colors of their own, the
// desktop's color scheme from the XDG desktop portal is the best hint:
// Cinnamon and others theme their panels with it.
func PanelTheme() Theme {
	for _, d := range strings.Split(os.Getenv("XDG_CURRENT_DESKTOP"), ":") {
		switch strings.ToLower(d) {
		case "gnome", "unity", "pantheon":
			return Dark
		case "kde":
			// Plasma's panel takes its colors from the Plasma theme, which
			// can differ from the color scheme apps use: openSUSE ships a
			// dark panel with light apps. Themes without colors of their
			// own follow the color scheme, which the portal reports.
			if t := plasmaPanel(configDirs(), dataDirs()); t != Unknown {
				return t
			}
		}
	}
	conn, err := dbus.SessionBus()
	if err != nil {
		return Unknown
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	portal := conn.Object("org.freedesktop.portal.Desktop", "/org/freedesktop/portal/desktop")
	var v dbus.Variant
	err = portal.CallWithContext(ctx, "org.freedesktop.portal.Settings.ReadOne", 0,
		"org.freedesktop.appearance", "color-scheme").Store(&v)
	if err != nil {
		// Portals before Settings version 2 have only Read, which wraps
		// the value in a second variant.
		err = portal.CallWithContext(ctx, "org.freedesktop.portal.Settings.Read", 0,
			"org.freedesktop.appearance", "color-scheme").Store(&v)
		if inner, ok := v.Value().(dbus.Variant); ok {
			v = inner
		}
	}
	if err != nil {
		return Unknown
	}
	// 0: no preference, 1: prefer dark, 2: prefer light.
	switch scheme, _ := v.Value().(uint32); scheme {
	case 1:
		return Dark
	case 2:
		return Light
	}
	return Unknown
}

// plasmaPanel reads the panel's color from the Plasma theme named in
// plasmarc: its colors file's window background. The files are read with
// KDE's own reader where it is installed and answers in time (see kdeRead),
// and otherwise the way KConfig reads them (see kconfigValue). It returns
// Unknown when the theme
// has no colors file, as themes that follow the color scheme do, or when
// that file sets no usable window background.
func plasmaPanel(configs, datas []string) Theme {
	rcs := make([]string, len(configs))
	for i, dir := range configs {
		rcs[i] = filepath.Join(dir, "plasmarc")
	}
	kde := &kdeReader{}
	name, ok, read := kde.read(configs, "plasmarc", "Theme", "name")
	if !read {
		name, ok = kconfigValue(rcs, "Theme", "name")
	}
	if !ok {
		name = "default"
	}
	if name == "" || strings.ContainsAny(name, "/\\") || name == "." || name == ".." {
		return Unknown
	}
	// Plasma reads only the first colors file it finds, even one it cannot
	// read. A color it lacks comes from the color scheme: KDE's reader
	// finds it in kdeglobals, and otherwise the caller asks the portal.
	for _, dir := range datas {
		path := filepath.Join(dir, "plasma", "desktoptheme", name, "colors")
		if fi, err := os.Stat(path); err != nil || !fi.Mode().IsRegular() {
			continue
		}
		v, ok, read := kde.read(configs, path, "Colors:Window", "BackgroundNormal")
		if !read {
			v, ok = kconfigValue([]string{path}, "Colors:Window", "BackgroundNormal")
		}
		if !ok {
			return Unknown
		}
		r, g, b, ok := parseKColor(v)
		if !ok {
			return Unknown
		}
		if 0.2126*float64(r)+0.7152*float64(g)+0.0722*float64(b) < 128 {
			return Dark
		}
		return Light
	}
	return Unknown
}

// kdeReaders are KDE's own config readers, newest first. They come with
// KConfig, though some distributions package them separately. Tests
// replace them.
var kdeReaders = []string{"kreadconfig6", "kreadconfig5"}

// kdeReadTimeout bounds one read. KConfig blocks on a FIFO, and a reader
// can be slow to start at login; either way the Go port answers instead.
var kdeReadTimeout = 2 * time.Second

// kdeUnset is the default the reader is told to print when the key is not
// set, so that an empty value can be told apart.
const kdeUnset = "\x01tailmix-tray: unset\x01"

// kdeReader reads with KDE's own reader until one read fails to answer in
// time, after which it leaves the rest to the Go port, so that a slow
// reader delays startup only once.
type kdeReader struct{ off bool }

// read reads a key with KDE's own reader, which reads what Plasma does,
// language-specific entries included, as long as the tray runs with the
// same locale as Plasma. file is a name looked up in the config
// directories, as plasmarc, or an absolute path; configs are the config
// directories, highest priority first, passed on as XDG_CONFIG_HOME and
// XDG_CONFIG_DIRS. Like Plasma, it includes the kdeglobals files where the
// reader can (kreadconfig6). read is false if no reader answered, so the
// caller falls back to kconfigValue.
func (k *kdeReader) read(configs []string, file, group, key string) (value string, ok, read bool) {
	if k.off {
		return "", false, false
	}
	for _, name := range kdeReaders {
		path, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		args := []string{"--file", file, "--group", group, "--key", key, "--default", kdeUnset}
		if name == "kreadconfig6" {
			args = append([]string{"--include-globals"}, args...)
		}
		ctx, cancel := context.WithTimeout(context.Background(), kdeReadTimeout)
		cmd := exec.CommandContext(ctx, path, args...)
		cmd.Env = kdeEnv(configs)
		cmd.WaitDelay = 500 * time.Millisecond
		out, err := cmd.Output()
		timedOut := err != nil && ctx.Err() != nil
		cancel()
		if timedOut {
			k.off = true
			return "", false, false
		}
		if err != nil || !utf8.Valid(out) {
			continue
		}
		v := strings.TrimSuffix(string(out), "\n")
		if v == kdeUnset {
			return "", false, true
		}
		return v, true, true
	}
	return "", false, false
}

// kdeEnv is the environment with the config directories set to configs.
// With no system directories it names one that doesn't exist, since Qt
// reads an empty XDG_CONFIG_DIRS as /etc/xdg. Without LC_ALL it sets
// LC_CTYPE to UTF-8, so the reader doesn't mangle the value printing it.
func kdeEnv(configs []string) []string {
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return strings.HasPrefix(kv, "XDG_CONFIG_HOME=") || strings.HasPrefix(kv, "XDG_CONFIG_DIRS=")
	})
	if os.Getenv("LC_ALL") == "" {
		env = append(slices.DeleteFunc(env, func(kv string) bool { return strings.HasPrefix(kv, "LC_CTYPE=") }), "LC_CTYPE=C.UTF-8")
	}
	if len(configs) == 0 {
		return env
	}
	sys := strings.Join(configs[1:], ":")
	if sys == "" {
		sys = "/nonexistent/tailmix-tray"
	}
	return append(env, "XDG_CONFIG_HOME="+configs[0], "XDG_CONFIG_DIRS="+sys)
}

// configDirs lists the XDG config directories, highest priority first: the
// user's own, then Plasma's kdedefaults if it exists, then the system ones.
func configDirs() []string {
	dirs := xdgDirs("XDG_CONFIG_HOME", ".config", "XDG_CONFIG_DIRS", "/etc/xdg")
	// Plasma keeps the global theme's defaults in $XDG_CONFIG_HOME/kdedefaults
	// and adds it to XDG_CONFIG_DIRS for the session. A tray started outside
	// the session, as from a systemd unit that lacks the variable, would
	// miss them, so add it after the user's own directory if it is absent.
	if len(dirs) > 0 {
		kd := filepath.Join(dirs[0], "kdedefaults")
		if !slices.ContainsFunc(dirs, func(d string) bool { return filepath.Clean(d) == kd }) {
			if fi, err := os.Stat(kd); err == nil && fi.IsDir() {
				dirs = slices.Insert(dirs, 1, kd)
			}
		}
	}
	return dirs
}

// dataDirs lists the XDG data directories, the user's first.
func dataDirs() []string {
	return xdgDirs("XDG_DATA_HOME", ".local/share", "XDG_DATA_DIRS", "/usr/local/share:/usr/share")
}

func xdgDirs(homeVar, homeRel, sysVar, sysDefault string) []string {
	var dirs []string
	if d := os.Getenv(homeVar); filepath.IsAbs(d) {
		dirs = append(dirs, d)
	} else if h, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(h, homeRel))
	}
	sys := os.Getenv(sysVar)
	if sys == "" {
		sys = sysDefault
	}
	for _, d := range filepath.SplitList(sys) {
		if filepath.IsAbs(d) {
			dirs = append(dirs, d)
		}
	}
	return dirs
}
