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
	return exec.Command("open", url).Start()
}

// PanelTheme is Unknown: macOS recolors template icons for the menu bar
// itself, so the tray draws one instead of guessing.
func PanelTheme() Theme { return Unknown }
