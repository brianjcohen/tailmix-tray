//go:build linux

package tray

import (
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// fakeWatcher is a tray host's StatusNotifierWatcher. It refuses the
// first refuse registrations, as a host that is still starting might.
type fakeWatcher struct {
	mu         sync.Mutex
	refuse     int
	registered chan string
}

func (w *fakeWatcher) RegisterStatusNotifierItem(path string, sender dbus.Sender) *dbus.Error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.refuse > 0 {
		w.refuse--
		return dbus.NewError("org.freedesktop.DBus.Error.UnknownObject", nil)
	}
	w.registered <- string(sender) + path
	return nil
}

// startWatcher starts a tray host on its own connection and returns a
// function that stops it.
func startWatcher(t *testing.T, refuse int) (*fakeWatcher, func()) {
	t.Helper()
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	w := &fakeWatcher{refuse: refuse, registered: make(chan string, 4)}
	conn.ExportMethodTable(map[string]any{"RegisterStatusNotifierItem": w.RegisterStatusNotifierItem}, watcherPath, watcherName)
	if reply, err := conn.RequestName(watcherName, dbus.NameFlagDoNotQueue); err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("own %s: %v %v", watcherName, reply, err)
	}
	return w, func() {
		conn.ReleaseName(watcherName)
		conn.Close()
	}
}

func TestKeepRegistered(t *testing.T) {
	defer func(d time.Duration) { registerWait = d }(registerWait)
	registerWait = 20 * time.Millisecond
	sessionBus(t)

	tray, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	defer tray.Close()
	signals, err := watchHosts(tray)
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() { registerWithHosts(tray, signals, stop); close(done) }()
	me := tray.Names()[0]

	expect := func(w *fakeWatcher, want bool) {
		t.Helper()
		select {
		case got := <-w.registered:
			if !want {
				t.Fatalf("registered %q while the library still does", got)
			}
			if got != me+itemPath {
				t.Fatalf("registered %q, want %q", got, me+itemPath)
			}
		case <-time.After(time.Second):
			if want {
				t.Fatal("not registered with a new tray host")
			}
		}
	}

	// While the library's loop is alive, it registers; this must not.
	w, end := startWatcher(t, 0)
	expect(w, false)
	end()

	// A signal with fewer than three arguments ends the library's loop.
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

	// From then on, each new host gets the item, after retries if it
	// refuses at first.
	for _, refuse := range []int{0, 2} {
		w, end := startWatcher(t, refuse)
		expect(w, true)
		end()
	}

	close(stop)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("did not stop")
	}
}
