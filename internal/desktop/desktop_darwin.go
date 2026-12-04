//go:build darwin && !ios

package desktop

import (
	"os/exec"
	"strconv"
)

// Notify shows a notification through Notification Center.
func Notify(title, body string) error {
	script := "display notification " + strconv.Quote(body) + " with title " + strconv.Quote(title)
	return exec.Command("osascript", "-e", script).Run()
}

// OpenURL opens url in the user's browser.
func OpenURL(url string) error {
	cmd := exec.Command("open", url)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait() // Reap it, so it does not linger as a zombie.
	return nil
}

// PanelTheme is Unknown: macOS recolors template icons for the menu bar
// itself, so the tray draws one instead of guessing.
func PanelTheme() Theme { return Unknown }
