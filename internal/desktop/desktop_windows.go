//go:build windows

package desktop

import (
	"context"
	"errors"
	"os/exec"
	"strings"
)

// Notify is not implemented on Windows yet. A toast notification belongs
// here if tailmix ever runs on Windows.
func Notify(title, body string) error {
	return errors.New("notifications are not implemented on Windows")
}

// RunAsAdmin is not implemented on Windows, where tailmix does not run.
func RunAsAdmin(ctx context.Context, path string, args ...string) error {
	return errors.New("running as administrator is not implemented on Windows")
}

// MenuLabel escapes text for a Windows menu, where "&" marks a mnemonic.
func MenuLabel(text string) string { return strings.ReplaceAll(text, "&", "&&") }

// OpenURL opens url in the user's browser.
func OpenURL(url string) error {
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait() // Reap it, so it does not linger as a zombie.
	return nil
}

// PanelTheme is Unknown until it reads the taskbar theme from the registry.
func PanelTheme() Theme { return Unknown }
