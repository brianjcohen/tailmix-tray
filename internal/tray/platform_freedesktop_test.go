//go:build linux

package tray

import (
	"context"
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

// restoreRegistration returns a function that puts back what tests replace.
func restoreRegistration() func() {
	wait, most, reg, present := registerWait, registerMaxWait, registerItem, hostPresent
	return func() { registerWait, registerMaxWait, registerItem, hostPresent = wait, most, reg, present }
}

// runRegister runs registerWithHosts on a new connection and returns that
// connection and a function that stops the loop and reports how long it
// took to return.
func runRegister(t *testing.T) (*dbus.Conn, func() time.Duration) {
	t.Helper()
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	signals, err := watchHosts(conn)
	if err != nil {
		t.Fatal(err)
	}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() { registerWithHosts(conn, signals, stop); close(done) }()
	var took time.Duration
	end := sync.OnceFunc(func() {
		start := time.Now()
		close(stop)
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Error("did not stop")
		}
		took = time.Since(start)
	})
	t.Cleanup(end)
	return conn, func() time.Duration { end(); return took }
}

func TestRegisterNoHost(t *testing.T) {
	defer restoreRegistration()()
	registerWait, registerMaxWait = 10*time.Millisecond, 10*time.Millisecond
	sessionBus(t)
	// A missing host can look like any error, such as a failed activation;
	// asking the bus settles it, and the tries stop.
	var attempts atomic.Int32
	registerItem = func(context.Context, *dbus.Conn) error {
		attempts.Add(1)
		return errors.New("activation failed")
	}
	_, stop := runRegister(t)
	time.Sleep(50 * registerWait)
	if n := attempts.Load(); n != 1 {
		t.Errorf("%d tries with no host, want 1", n)
	}
	stop()
}

func TestRegisterTimeoutNoHost(t *testing.T) {
	defer restoreRegistration()()
	defer func(d time.Duration) { tryTimeout = d }(tryTimeout)
	registerWait, registerMaxWait, tryTimeout = 10*time.Millisecond, 10*time.Millisecond, 20*time.Millisecond
	sessionBus(t)
	// A try that runs out of time, as with a hung activation, still asks
	// whether a host is there, and stops if none is.
	var attempts atomic.Int32
	registerItem = func(ctx context.Context, _ *dbus.Conn) error {
		attempts.Add(1)
		<-ctx.Done()
		return ctx.Err()
	}
	_, stop := runRegister(t)
	time.Sleep(50 * registerWait)
	if n := attempts.Load(); n != 1 {
		t.Errorf("%d tries with no host, want 1", n)
	}
	stop()
}

func TestRegisterSlowHost(t *testing.T) {
	defer restoreRegistration()()
	registerWait, registerMaxWait = 10*time.Millisecond, 10*time.Millisecond
	sessionBus(t)
	// The first host never answers; the try must not hold up the next
	// host or quitting. hang makes every try hang until it is stopped.
	var calls atomic.Int32
	var hang atomic.Bool
	register := registerItem
	registerItem = func(ctx context.Context, conn *dbus.Conn) error {
		if calls.Add(1) == 1 || hang.Load() {
			<-ctx.Done()
			return ctx.Err()
		}
		return register(ctx, conn)
	}
	_, end1 := startWatcher(t, 0)
	_, stop := runRegister(t)
	waitFor(t, "the first try", func() bool { return calls.Load() > 0 })
	end1()
	w, end2 := startWatcher(t, 0)
	select {
	case <-w.registered:
	case <-time.After(tryTimeout / 2):
		t.Fatal("a stuck try held up registering with a new host")
	}
	end2()

	// Quitting while a try hangs.
	hang.Store(true)
	before := calls.Load()
	startWatcher(t, 0)
	waitFor(t, "a try with the hanging host", func() bool { return calls.Load() > before })
	if took := stop(); took > time.Second {
		t.Errorf("quitting took %v with a try hanging", took)
	}
}

func TestKeepRegistered(t *testing.T) {
	defer restoreRegistration()()
	// Tries go on at a steady pace, so only a host leaving can stop them.
	registerWait, registerMaxWait = 20*time.Millisecond, 20*time.Millisecond
	// Looking for a host fails: the tray must keep trying while the
	// refusing host is there.
	hostPresent = func(context.Context, *dbus.Conn) (bool, error) { return false, errors.New("bus busy") }
	// Count the tray's own tries, which go on even with no host to see them.
	var attempts atomic.Int32
	register := registerItem
	registerItem = func(ctx context.Context, conn *dbus.Conn) error {
		attempts.Add(1)
		return register(ctx, conn)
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
