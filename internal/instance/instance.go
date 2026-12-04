// Package instance keeps one tray running per user session.
package instance

import "errors"

// ErrRunning is returned by Lock when another tray holds the lock.
var ErrRunning = errors.New("another tailmix-tray is already running")
