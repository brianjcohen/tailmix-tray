//go:build unix

package instance

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"golang.org/x/sys/unix"
)

// Lock takes a per-user lock for the life of the process, in
// $XDG_RUNTIME_DIR or else the temporary directory. The kernel drops it when
// the process exits, however it exits. It returns ErrRunning if another
// process holds it.
func Lock() (release func(), err error) {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		// The temporary directory is shared, so another user could create
		// this directory first and hold its lock: use it only if it is ours
		// and private.
		dir = filepath.Join(os.TempDir(), "tailmix-tray-"+strconv.Itoa(os.Getuid()))
		if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		if err := checkPrivateDir(dir); err != nil {
			return nil, err
		}
	}
	path := filepath.Join(dir, "tailmix-tray.lock")
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|unix.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, ErrRunning
		}
		return nil, fmt.Errorf("lock %s: %w", path, err)
	}
	return func() { f.Close() }, nil
}

// checkPrivateDir returns an error unless dir is a directory, not a link,
// owned by the current user and closed to everyone else.
func checkPrivateDir(dir string) error {
	var st unix.Stat_t
	if err := unix.Lstat(dir, &st); err != nil {
		return err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFDIR || int(st.Uid) != os.Getuid() || st.Mode&0o077 != 0 {
		return fmt.Errorf("%s is not a private directory of this user; set XDG_RUNTIME_DIR", dir)
	}
	return nil
}
