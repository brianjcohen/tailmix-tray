//go:build linux

package tray

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// fakeWatcher is a tray host's StatusNotifierWatcher. It refuses the
// first refuse registrations, as a host that is still starting might.
type fakeWatcher struct {
	mu         sync.Mutex
	refuse     int
	tries      atomic.Int32
	registered chan string
}

func (w *fakeWatcher) RegisterStatusNotifierItem(path string, sender dbus.Sender) *dbus.Error {
	w.tries.Add(1)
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
	end := sync.OnceFunc(func() {
		conn.ReleaseName(watcherName)
		conn.Close()
	})
	t.Cleanup(end) // Even if the test stops early.
	return w, end
}

func TestRetryWait(t *testing.T) {
	defer func(wait, most time.Duration) { registerWait, registerMaxWait = wait, most }(registerWait, registerMaxWait)
	registerWait, registerMaxWait = time.Second, 30*time.Second
	for n, want := range []time.Duration{1, 2, 4, 8, 16, 30, 30} {
		if got := retryWait(n); got != want*time.Second {
			t.Errorf("retryWait(%d) = %v, want %v", n, got, want*time.Second)
		}
	}
	if got := retryWait(1 << 20); got != 30*time.Second {
		t.Errorf("retryWait(1<<20) = %v, want the longest wait", got)
	}
}

func TestKeepRegistered(t *testing.T) {
	defer func(wait, most time.Duration, f func(*dbus.Conn) error, present func(*dbus.Conn) (bool, error)) {
		registerWait, registerMaxWait, registerItem, hostPresent = wait, most, f, present
	}(registerWait, registerMaxWait, registerItem, hostPresent)
	// Tries go on at a steady pace, so only a host leaving can stop them.
	registerWait, registerMaxWait = 20*time.Millisecond, 20*time.Millisecond
	// Looking for a host at start fails: the tray must try anyway.
	hostPresent = func(*dbus.Conn) (bool, error) { return false, errors.New("bus busy") }
	// Count the tray's own tries, which go on even with no host to see them.
	var attempts atomic.Int32
	register := registerItem
	registerItem = func(conn *dbus.Conn) error {
		attempts.Add(1)
		return register(conn)
	}
	sessionBus(t)

	// A host already there when the tray starts.
	w, end := startWatcher(t, 0)
	tray, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	defer tray.Close()
	me := tray.Names()[0]
	signals, err := watchHosts(tray)
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() { registerWithHosts(tray, signals, stop); close(done) }()
	// Stop the loop before the deferred restores run, even on failure.
	stopLoop := sync.OnceFunc(func() {
		close(stop)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("did not stop")
		}
	})
	defer stopLoop()

	expect := func(w *fakeWatcher) {
		t.Helper()
		select {
		case got := <-w.registered:
			if got != me+itemPath {
				t.Fatalf("registered %q, want %q", got, me+itemPath)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("not registered with the tray host")
		}
	}
	expect(w)
	end()

	// Each new host gets it, after retries if it refuses at first, as
	// after panel restarts.
	for _, refuse := range []int{0, 2} {
		w, end := startWatcher(t, refuse)
		expect(w)
		end()
	}

	// A host that leaves stops the retries.
	w, end = startWatcher(t, 100)
	for deadline := time.Now().Add(5 * time.Second); w.tries.Load() == 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no try with a refusing host")
		}
	}
	end()
	// Wait out any try already due when the host left, however late its
	// leaving is seen: the count must then hold still for a long while.
	before := attempts.Load()
	for deadline := time.Now().Add(5 * time.Second); ; before = attempts.Load() {
		time.Sleep(20 * registerWait)
		if attempts.Load() == before {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("still trying after the host left")
		}
	}
	time.Sleep(40 * registerWait)
	if attempts.Load() != before {
		t.Error("still trying after the host left")
	}
	stopLoop()
}
