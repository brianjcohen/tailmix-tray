//go:build ((linux || freebsd || openbsd || netbsd) && !android) || (darwin && !ios) || windows

package tray

import (
	"errors"
	"os/user"
	"testing"

	"github.com/brianjcohen/tailmix-tray/internal/daemon"
)

func TestIsOperatorResolvesOncePerList(t *testing.T) {
	lookups := 0
	a := New(Options{
		Account: &daemon.Account{Name: "alex", UID: 1000, GIDs: []uint32{1000}},
		// Only UserID is set: GroupID must fall back, not be nil.
		Resolver: &daemon.Resolver{UserID: func(name string) (string, error) {
			lookups++
			switch name {
			case "alex":
				return "1000", nil
			case "flaky":
				return "", errors.New("directory server timed out")
			}
			return "", user.UnknownUserError(name)
		}},
	})
	if a.resolve.GroupID == nil {
		t.Fatal("unset GroupID was not filled in")
	}
	for range 3 {
		if a.isOperator([]string{"sam"}) {
			t.Fatal("sam's list admits alex")
		}
	}
	if lookups != 1 {
		t.Fatalf("%d lookups for an unchanged list, want 1", lookups)
	}
	if !a.isOperator([]string{"sam", "alex"}) || lookups != 3 {
		t.Fatalf("changed list: lookups = %d, want 3 and a match", lookups)
	}
	if a.isOperator(nil) {
		t.Fatal("empty list admits alex")
	}
	// A transient failure is not remembered: each call looks again.
	before := lookups
	a.isOperator([]string{"flaky"})
	a.isOperator([]string{"flaky"})
	if lookups-before != 2 {
		t.Fatalf("%d lookups after a transient failure, want 2", lookups-before)
	}

	root := New(Options{Account: &daemon.Account{Name: "root", UID: 0}})
	if !root.isOperator(nil) {
		t.Fatal("root not admitted with an empty list")
	}
}
