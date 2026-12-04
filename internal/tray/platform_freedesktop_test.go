//go:build linux

package tray

import (
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// fakeWatcher is a tray host's StatusNotifierWatcher that records who
// registers.
type fakeWatcher struct {
	mu         sync.Mutex
	items      []string
	registered chan string
}

func (w *fakeWatcher) RegisterStatusNotifierItem(path string, sender dbus.Sender) *dbus.Error {
	w.mu.Lock()
	w.items = append(w.items, string(sender)+path)
	w.mu.Unlock()
	w.registered <- string(sender) + path
	return nil
}

func (w *fakeWatcher) Get(iface, prop string) (dbus.Variant, *dbus.Error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return dbus.MakeVariant(append([]string{}, w.items...)), nil
}

// startWatcher starts a tray host on its own connection, listing items.
func startWatcher(t *testing.T, items ...string) (*fakeWatcher, *dbus.Conn) {
	t.Helper()
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	w := &fakeWatcher{items: items, registered: make(chan string, 4)}
	conn.ExportMethodTable(map[string]any{"RegisterStatusNotifierItem": w.RegisterStatusNotifierItem}, watcherPath, watcherName)
	conn.ExportMethodTable(map[string]any{"Get": w.Get}, watcherPath, "org.freedesktop.DBus.Properties")
	if reply, err := conn.RequestName(watcherName, dbus.NameFlagDoNotQueue); err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("own %s: %v %v", watcherName, reply, err)
	}
	return w, conn
}

func TestKeepRegistered(t *testing.T) {
	defer func(d time.Duration) { registerDelay = d }(registerDelay)
	registerDelay = 50 * time.Millisecond
	sessionBus(t)

	tray, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	defer tray.Close()
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() { keepRegistered(tray, stop); close(done) }()
	time.Sleep(100 * time.Millisecond) // Let it add its match rule.
	me := tray.Names()[0]

	// A signal with fewer than three arguments, of the kind that ends the
	// library's own loop, must not end this one.
	if err := tray.AddMatchSignal(dbus.WithMatchInterface("org.example.Noise")); err != nil {
		t.Fatal(err)
	}
	noise, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	defer noise.Close()
	if err := noise.Emit("/", "org.example.Noise.Closed", uint32(1)); err != nil {
		t.Fatal(err)
	}

	// A new host that does not list the item gets it registered, twice
	// over, as after two panel restarts.
	for range 2 {
		w, conn := startWatcher(t)
		select {
		case got := <-w.registered:
			if got != me+itemPath {
				t.Errorf("registered %q, want %q", got, me+itemPath)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("not registered with a new tray host")
		}
		conn.Close()
	}

	// A host that already lists it, as when the library registered, is
	// left alone.
	w, conn := startWatcher(t, me+itemPath)
	defer conn.Close()
	select {
	case got := <-w.registered:
		t.Errorf("registered %q again", got)
	case <-time.After(10 * registerDelay):
	}

	close(stop)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("did not stop")
	}
}
