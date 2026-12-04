//go:build ((linux || freebsd || openbsd || netbsd) && !android) || (darwin && !ios) || windows

package tray

import (
	"errors"
	"os/user"
	"sync/atomic"
	"testing"
	"time"

	"github.com/brianjcohen/tailmix-tray/internal/daemon"
)

func TestOfferGrant(t *testing.T) {
	defer func(wait, most time.Duration, tries int) {
		opsRetryWait, opsRetryMax, opsRetryTries = wait, most, tries
	}(opsRetryWait, opsRetryMax, opsRetryTries)
	opsRetryWait, opsRetryMax, opsRetryTries = 20*time.Millisecond, 40*time.Millisecond, 2
	var flaky atomic.Bool
	flaky.Store(true)

	var lookups atomic.Int32
	a := New(Options{
		Account: &daemon.Account{Name: "alex", UID: 1000, GIDs: []uint32{1000}},
		// Only UserID is set: GroupID must fall back, not be nil.
		Resolver: &daemon.Resolver{UserID: func(name string) (string, error) {
			lookups.Add(1)
			switch name {
			case "alex":
				return "1000", nil
			case "flaky":
				if flaky.Load() {
					return "", errors.New("directory server timed out")
				}
				return "1000", nil // The directory is back: it is alex.
			}
			return "", user.UnknownUserError(name)
		}},
	})
	if a.resolve.GroupID == nil {
		t.Fatal("unset GroupID was not filled in")
	}
	// settle answers offerGrant once the background check it starts, and
	// any retries, have finished.
	settle := func(ops []string) bool {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for {
			a.ops.mu.Lock()
			known := a.ops.known && a.ops.key == joinOps(ops)
			a.ops.mu.Unlock()
			offer := a.offerGrant(ops)
			if known {
				return offer
			}
			if offer {
				t.Fatal("offered before knowing")
			}
			select {
			case <-a.refresh:
			case <-deadline:
				t.Fatalf("no answer for %q", ops)
			}
		}
	}

	if !settle([]string{"sam"}) {
		t.Fatal("not offered to a non-operator")
	}
	before := lookups.Load()
	for range 3 {
		a.offerGrant([]string{"sam"})
	}
	if lookups.Load() != before {
		t.Fatal("unchanged list looked up again")
	}
	if settle([]string{"sam", "alex"}) {
		t.Fatal("offered to an operator")
	}

	// An unsure answer is retried, then shown after opsRetryTries, and
	// checks go on until one is sure.
	before = lookups.Load()
	if !settle([]string{"flaky"}) {
		t.Fatal("not offered after retries ran out")
	}
	if n := lookups.Load() - before; n < int32(opsRetryTries) {
		t.Fatalf("%d lookups for an unsure list, want at least %d", n, opsRetryTries)
	}
	flaky.Store(false)
	deadline := time.Now().Add(5 * time.Second)
	for a.offerGrant([]string{"flaky"}) {
		if time.Now().After(deadline) {
			t.Fatal("still offered after the directory recovered")
		}
		time.Sleep(10 * time.Millisecond)
	}
	settled := lookups.Load()
	time.Sleep(200 * time.Millisecond)
	if lookups.Load() != settled {
		t.Fatal("still checking after a sure answer")
	}

	// Starting over, as after a grant, checks again even for the same list.
	settled = lookups.Load()
	a.forgetOperators()
	a.offerGrant([]string{"flaky"})
	for deadline := time.Now().Add(5 * time.Second); ; {
		a.ops.mu.Lock()
		idle := !a.ops.running
		a.ops.mu.Unlock()
		if idle && lookups.Load() > settled {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("recheck did not look again")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if a.offerGrant([]string{"flaky"}) {
		t.Fatal("offered to an operator after a recheck")
	}

	root := New(Options{Account: &daemon.Account{Name: "root", UID: 0}})
	if root.settleForTest(t) {
		t.Fatal("offered to root")
	}
}

// settleForTest answers offerGrant for an empty list once known.
func (a *App) settleForTest(t *testing.T) bool {
	t.Helper()
	a.offerGrant(nil)
	select {
	case <-a.refresh:
	case <-time.After(5 * time.Second):
		t.Fatal("no answer")
	}
	return a.offerGrant(nil)
}
