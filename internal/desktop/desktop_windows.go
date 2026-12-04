//go:build windows

package desktop

import (
	"errors"
	"os/exec"
)

// Notify is not implemented on Windows yet. A toast notification belongs
// here if tailmix ever runs on Windows.
func Notify(title, body string) error {
	return errors.New("notifications are not implemented on Windows")
}

// OpenURL opens url in the user's browser.
func OpenURL(url string) error {
	return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}

// PanelTheme is Unknown until it reads the taskbar theme from the registry.
func PanelTheme() Theme { return Unknown }
