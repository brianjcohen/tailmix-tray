//go:build unix

package instance

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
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

func TestLockRefusesSharedFallbackDir(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", "")
	t.Setenv("TMPDIR", tmp)
	dir := filepath.Join(tmp, "tailmix-tray-"+strconv.Itoa(os.Getuid()))
	if err := os.Mkdir(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	if _, err := Lock(); err == nil {
		t.Fatal("Lock used a fallback directory others can write to")
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	release, err := Lock()
	if err != nil {
		t.Fatalf("Lock with a private fallback directory = %v", err)
	}
	release()
}
