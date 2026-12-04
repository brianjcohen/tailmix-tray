// Package desktop holds what the tray needs from the desktop beyond the tray
// icon itself: notifications, opening URLs and the panel's color scheme.
// Each platform has its own file; adding a platform means adding one.
package desktop

import "errors"

// ErrCanceled is returned by RunAsAdmin when the user dismisses the
// authentication prompt.
var ErrCanceled = errors.New("authentication was canceled")

// Theme is the panel's color scheme as far as it can be told.
type Theme int

const (
	// Unknown: no reliable hint.
	Unknown Theme = iota
	Dark
	Light
)
