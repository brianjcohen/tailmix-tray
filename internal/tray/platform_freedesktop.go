//go:build (linux || freebsd || openbsd || netbsd) && !android

package tray

import (
	"context"
	"errors"
	"fmt"
	"log"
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

// Registering with a tray host: how long to give a new host to export its
// watcher, doubling between tries up to the longest. Tries go on for as
// long as the host is there and refuses.
var (
	registerWait    = time.Second
	registerMaxWait = 30 * time.Second
)

// retryWait is the wait before try n+1, after n tries.
func retryWait(n int) time.Duration {
	wait := registerWait
	for range n {
		if wait >= registerMaxWait {
			break
		}
		wait *= 2
	}
	return min(wait, registerMaxWait)
}

// keepRegistered registers the item with each new tray host, and with the
// one already there when it starts, until stop is closed.
//
// The library means to do this, but its loop ends for good at the first
// signal on the shared connection with fewer than three arguments, and then
// the icon is lost at the next panel restart or suspend
// (https://github.com/fyne-io/systray/issues/131). This registers whether
// or not the library also did. The watchers of KDE, GNOME's AppIndicator
// extension, waybar, XFCE, LXQt and xapp (Cinnamon, MATE) all take a
// repeated registration without showing a second icon; snixembed's and
// Budgie's are unchecked. Remove it once a release has the fix
// (https://github.com/fyne-io/systray/pull/132).
//
// A dead library loop also leaves its signal channel full, so godbus parks
// a goroutine for each later signal on the connection until the tray exits.
// The tray's connection carries few signals, so that is accepted too.
func keepRegistered(conn *dbus.Conn, stop <-chan struct{}) {
	signals, err := watchHosts(conn)
	if err != nil {
		log.Printf("watch for tray hosts: %v", err)
		return
	}
	registerWithHosts(conn, signals, stop)
}

// watchHosts subscribes to tray hosts appearing and leaving. The channel
// gets every signal on conn.
func watchHosts(conn *dbus.Conn) (chan *dbus.Signal, error) {
	if err := conn.AddMatchSignal(
		dbus.WithMatchObjectPath("/org/freedesktop/DBus"),
		dbus.WithMatchInterface("org.freedesktop.DBus"),
		dbus.WithMatchSender("org.freedesktop.DBus"),
		dbus.WithMatchMember("NameOwnerChanged"),
		dbus.WithMatchArg(0, watcherName),
	); err != nil {
		return nil, err
	}
	signals := make(chan *dbus.Signal, 16)
	conn.Signal(signals)
	return signals, nil
}

func isClosed(c <-chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}

// hostPresent reports whether a tray host is running. Tests replace it.
var hostPresent = func(conn *dbus.Conn) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var owned bool
	err := conn.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.NameHasOwner", 0, watcherName).Store(&owned)
	return owned, err
}

// registerItem registers the item with the tray host. Tests replace it.
var registerItem = func(conn *dbus.Conn) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return conn.Object(watcherName, watcherPath).CallWithContext(ctx, watcherName+".RegisterStatusNotifierItem", 0, itemPath).Err
}

func registerWithHosts(conn *dbus.Conn, signals chan *dbus.Signal, stop <-chan struct{}) {
	defer conn.RemoveSignal(signals)
	var next <-chan time.Time // the next try, if one is due
	tries := 0
	// A host may appear while the library starts, before either watches.
	owned, err := hostPresent(conn)
	if err != nil && !isClosed(stop) {
		log.Printf("look for a tray host: %v", err)
	}
	if owned || err != nil {
		// Not knowing, try: with no host, the try just fails.
		next = time.After(registerWait)
	}
	for {
		select {
		case <-stop:
			return
		case sig, ok := <-signals:
			if !ok {
				return // The connection closed.
			}
			if sig.Name != "org.freedesktop.DBus.NameOwnerChanged" || sig.Sender != "org.freedesktop.DBus" || len(sig.Body) != 3 {
				continue
			}
			if name, _ := sig.Body[0].(string); name != watcherName {
				continue
			}
			tries, next = 0, nil
			if owner, _ := sig.Body[2].(string); owner != "" {
				next = time.After(registerWait)
			}
		case <-next:
			if isClosed(stop) {
				return // Quitting: the connection is closing.
			}
			err := registerItem(conn)
			tries++
			var dbusErr dbus.Error
			switch {
			case err == nil:
				next = nil
			case errors.As(err, &dbusErr) && dbusErr.Name == "org.freedesktop.DBus.Error.ServiceUnknown":
				next = nil // No host after all; one appearing is announced.
			default:
				if tries == 5 {
					log.Printf("register with the tray host, still trying: %v", err)
				}
				next = time.After(retryWait(tries))
			}
		}
	}
}
