//go:build unix

package instance

import (
	"errors"
	"testing"
)

func TestLockIsExclusive(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	release, err := Lock()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Lock(); !errors.Is(err, ErrRunning) {
		t.Fatalf("second Lock = %v, want ErrRunning", err)
	}
	release()
	release2, err := Lock()
	if err != nil {
		t.Fatalf("Lock after release = %v", err)
	}
	release2()
}
