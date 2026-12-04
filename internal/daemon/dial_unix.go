//go:build unix

package daemon

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
)

// DefaultSocketPath returns where tailmixd listens: tailmixd.sock in
// $TAILMIX_SOCKET_DIR, or in /var/run/tailmix, as the tailmix CLI does.
func DefaultSocketPath() string {
	dir := strings.TrimSpace(os.Getenv("TAILMIX_SOCKET_DIR"))
	if dir == "" {
		dir = "/var/run/tailmix"
	}
	return filepath.Join(dir, "tailmixd.sock")
}

// Dialer returns a DialFunc for tailmixd's control socket at path.
func Dialer(path string) DialFunc {
	return func(ctx context.Context) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", path)
	}
}
