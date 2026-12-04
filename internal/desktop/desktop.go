// Package desktop holds what the tray needs from the desktop beyond the tray
// icon itself: notifications, opening URLs and the panel's color scheme.
// Each platform has its own file; adding a platform means adding one.
package desktop

import (
	"context"
	"errors"
)

// ErrCanceled is returned by RunAsAdmin when the user dismisses the
// authentication prompt.
var ErrCanceled = errors.New("authentication was canceled")

// ErrTimedOut reports an administrator prompt stopped by its time limit.
// The work may still have been done, if the password was given just
// before.
var ErrTimedOut = errors.New("timed out waiting for an administrator's password; if it was entered, the change may still have been made")

// promptContextErr explains why an administrator prompt stopped early, if
// its context ended: it timed out, or the tray is quitting, which needs no
// report.
func promptContextErr(ctx context.Context) error {
	switch ctx.Err() {
	case nil:
		return nil
	case context.DeadlineExceeded:
		return ErrTimedOut
	default:
		return ErrCanceled
	}
}

// Theme is the panel's color scheme as far as it can be told.
type Theme int

const (
	// Unknown: no reliable hint.
	Unknown Theme = iota
	Dark
	Light
)
