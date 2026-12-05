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
// plasmarc: its colors file's window background. The files are read the way
// KConfig reads them (see kconfigValue). It returns Unknown when the theme
// has no colors file, as themes that follow the color scheme do, or when
// that file sets no usable window background.
func plasmaPanel(configs, datas []string) Theme {
	rcs := make([]string, len(configs))
	for i, dir := range configs {
		rcs[i] = filepath.Join(dir, "plasmarc")
	}
	name, ok := kconfigValue(rcs, "Theme", "name")
	if !ok {
		name = "default"
	}
	if name == "" || strings.ContainsAny(name, "/\\") || name == "." || name == ".." {
		return Unknown
	}
	// Plasma reads only the first colors file it finds. A color it lacks
	// comes from the color scheme, which the caller asks the portal for.
	for _, dir := range datas {
		path := filepath.Join(dir, "plasma", "desktoptheme", name, "colors")
		if f, err := os.Open(path); err != nil {
			continue
		} else if fi, err := f.Stat(); f.Close() != nil || err != nil || !fi.Mode().IsRegular() {
			continue
		}
		v, ok := kconfigValue([]string{path}, "Colors:Window", "BackgroundNormal")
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
