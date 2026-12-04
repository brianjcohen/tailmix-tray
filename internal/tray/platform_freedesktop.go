//go:build (linux || freebsd || openbsd || netbsd) && !android

package tray

import (
	"context"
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

// Registering with a new tray host: the first wait between tries, and how
// many tries. Waits double.
var (
	registerWait  = time.Second
	registerTries = 5
)

// keepRegistered registers the item with each new tray host once the
// library has stopped doing so, until stop is closed.
//
// The library means to register whenever a host appears, but its loop
// ends for good at the first signal on the shared connection with fewer
// than three arguments, and then the icon is lost at the next panel restart
// or suspend (https://github.com/fyne-io/systray/issues/131). Every signal
// it sees, this sees too, so it knows when that happened, and until then
// leaves registering to the library. Remove this once a release has the fix
// (https://github.com/fyne-io/systray/pull/132).
//
// A dead library loop also leaves its signal channel full, so godbus parks
// a goroutine for each later signal on the connection. The tray's
// connection carries few signals, so that is accepted until the fix.
func keepRegistered(conn *dbus.Conn, stop <-chan struct{}) {
	signals, err := watchHosts(conn)
	if err != nil {
		log.Printf("watch for tray hosts: %v", err)
		return
	}
	registerWithHosts(conn, signals, stop)
}

// watchHosts subscribes to every signal on conn, including tray hosts
// appearing.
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

func registerWithHosts(conn *dbus.Conn, signals chan *dbus.Signal, stop <-chan struct{}) {
	defer conn.RemoveSignal(signals)
	libraryRegisters := true
	var retry <-chan time.Time
	tries := 0
	attempt := func() {
		select {
		case <-stop:
			return // Quitting: the connection is closing.
		default:
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		call := conn.Object(watcherName, watcherPath).CallWithContext(ctx, watcherName+".RegisterStatusNotifierItem", 0, itemPath)
		tries++
		switch {
		case call.Err == nil:
			retry = nil
		case tries < registerTries:
			// The host may not have exported its watcher yet.
			retry = time.After(registerWait << (tries - 1))
		default:
			retry = nil
			log.Printf("register with the tray host: %v", call.Err)
		}
	}
	for {
		select {
		case <-stop:
			return
		case sig, ok := <-signals:
			if !ok {
				return // The connection closed.
			}
			if len(sig.Body) < 3 {
				libraryRegisters = false // What ends the library's loop.
				continue
			}
			if libraryRegisters || sig.Name != "org.freedesktop.DBus.NameOwnerChanged" || sig.Sender != "org.freedesktop.DBus" {
				continue
			}
			name, _ := sig.Body[0].(string)
			owner, _ := sig.Body[2].(string)
			if name == watcherName && owner != "" {
				tries = 0
				attempt()
			}
		case <-retry:
			attempt()
		}
	}
}
