//go:build !unix

package daemon

import (
	"context"
	"fmt"
	"net"
	"runtime"
)

// tailmix runs only on Linux and macOS. If tailmixd is ported to another
// platform, such as Windows, its control API transport (a named pipe, say)
// goes here: everything above this file is platform-neutral.

// DefaultSocketPath returns "" where tailmixd does not run.
func DefaultSocketPath() string { return "" }

// Dialer returns a DialFunc that always fails where tailmixd does not run.
func Dialer(string) DialFunc {
	return func(context.Context) (net.Conn, error) {
		return nil, fmt.Errorf("tailmixd does not run on %s", runtime.GOOS)
	}
}
