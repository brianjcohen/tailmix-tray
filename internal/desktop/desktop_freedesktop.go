//go:build (linux || freebsd || openbsd || netbsd) && !android

package desktop

import (
	"context"
	"os"
	"os/exec"
	"strings"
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

// OpenURL opens url in the user's browser.
func OpenURL(url string) error {
	return exec.Command("xdg-open", url).Start()
}

// PanelTheme guesses the panel's color scheme. GNOME's top bar is dark
// whatever the color scheme, so GNOME-based desktops are Dark. Elsewhere the
// desktop's color scheme, from the XDG desktop portal, is the best hint:
// KDE, Cinnamon and others theme their panels with it.
func PanelTheme() Theme {
	for _, d := range strings.Split(os.Getenv("XDG_CURRENT_DESKTOP"), ":") {
		switch strings.ToLower(d) {
		case "gnome", "unity", "pantheon":
			return Dark
		}
	}
	conn, err := dbus.SessionBus()
	if err != nil {
		return Unknown
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var v dbus.Variant
	err = conn.Object("org.freedesktop.portal.Desktop", "/org/freedesktop/portal/desktop").
		CallWithContext(ctx, "org.freedesktop.portal.Settings.ReadOne", 0,
			"org.freedesktop.appearance", "color-scheme").Store(&v)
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
