//go:build (linux || freebsd || openbsd || netbsd) && !android

package tray

import (
	"fmt"
	"log"
	"strings"
	"time"

	"fyne.io/systray"
	"github.com/godbus/dbus/v5"

	"github.com/brianjcohen/tailmix-tray/internal/icon"
	"github.com/brianjcohen/tailmix-tray/internal/model"
)

// setIdentity names the StatusNotifierItem. The library uses the title it
// has when the item is exported as the item's Id, which tray hosts use to
// remember settings such as "always shown", so it must be set first and
// never change. Hosts show it as the item's name.
func setIdentity() { systray.SetTitle("tailmix") }

func setIcon(state model.Icon, style icon.Style) { systray.SetIcon(icon.PNG(state, style)) }

// runPlatform runs the tray until stop is closed. The library calls its
// ready callback before it exports the item on D-Bus, so anything the
// callback sets can be lost and the item can show stale state until its next
// change. Hold ready back until start has exported the item.
//
// Without a session bus the library only logs, leaves no item and later
// panics closing a connection it never made, so check for one first.
func runPlatform(ready func(), stop <-chan struct{}) error {
	if _, err := dbus.SessionBus(); err != nil {
		return fmt.Errorf("no D-Bus session bus, so no tray to show: %w", err)
	}
	exported := make(chan struct{})
	start, end := systray.RunWithExternalLoop(func() {
		<-exported
		ready()
	}, nil)
	start()
	close(exported)
	if conn, err := dbus.SessionBus(); err == nil {
		go keepRegistered(conn, stop)
	}
	<-stop
	end()
	return nil
}

const (
	watcherName = "org.kde.StatusNotifierWatcher"
	watcherPath = "/StatusNotifierWatcher"
	itemPath    = "/StatusNotifierItem" // the library's
)

// registerDelay is how long keepRegistered gives the library to register
// with a new tray host before checking.
var registerDelay = time.Second

// keepRegistered registers the item with each new tray host if the library
// has not, until stop is closed. The library means to, but its loop ends
// for good at the first other signal on the shared connection with fewer
// than three arguments, such as a notification closing, and then the icon
// is lost at the next panel restart or suspend
// (https://github.com/fyne-io/systray/issues/131). Remove this once a
// release has the fix (https://github.com/fyne-io/systray/pull/132).
func keepRegistered(conn *dbus.Conn, stop <-chan struct{}) {
	if err := conn.AddMatchSignal(
		dbus.WithMatchObjectPath("/org/freedesktop/DBus"),
		dbus.WithMatchInterface("org.freedesktop.DBus"),
		dbus.WithMatchSender("org.freedesktop.DBus"),
		dbus.WithMatchMember("NameOwnerChanged"),
		dbus.WithMatchArg(0, watcherName),
	); err != nil {
		log.Printf("watch for tray hosts: %v", err)
		return
	}
	signals := make(chan *dbus.Signal, 16)
	conn.Signal(signals)
	defer conn.RemoveSignal(signals)
	var check <-chan time.Time
	for {
		select {
		case <-stop:
			return
		case sig, ok := <-signals:
			if !ok {
				return // The connection closed.
			}
			// The channel gets every signal on the connection.
			if sig.Name != "org.freedesktop.DBus.NameOwnerChanged" || sig.Sender != "org.freedesktop.DBus" || len(sig.Body) != 3 {
				continue
			}
			name, _ := sig.Body[0].(string)
			owner, _ := sig.Body[2].(string)
			if name == watcherName && owner != "" {
				check = time.After(registerDelay)
			}
		case <-check:
			check = nil
			ensureRegistered(conn)
		}
	}
}

// ensureRegistered registers the item with the tray host unless the host
// already lists it. Hosts list items as the owner's bus name followed by
// the item's path.
func ensureRegistered(conn *dbus.Conn) {
	watcher := conn.Object(watcherName, watcherPath)
	if v, err := watcher.GetProperty(watcherName + ".RegisteredStatusNotifierItems"); err == nil {
		if items, ok := v.Value().([]string); ok && len(conn.Names()) > 0 {
			me := conn.Names()[0]
			for _, item := range items {
				if item == me || strings.HasPrefix(item, me+"/") {
					return
				}
			}
		}
	}
	if call := watcher.Call(watcherName+".RegisterStatusNotifierItem", 0, itemPath); call.Err != nil {
		log.Printf("register with the tray host: %v", call.Err)
	}
}
