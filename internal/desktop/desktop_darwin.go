//go:build darwin && !ios

package desktop

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// RunAsAdmin runs a program as root after macOS asks for an administrator's
// password.
func RunAsAdmin(ctx context.Context, path string, args ...string) error {
	shell := shellQuote(path)
	for _, a := range args {
		shell += " " + shellQuote(a)
	}
	script := "do shell script " + strconv.Quote(shell) + " with administrator privileges"
	cmd := exec.CommandContext(ctx, "osascript", "-e", script)
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	if err == nil {
		// It finished, even if the time limit passed meanwhile: once
		// authorized, the root program ignores the stop signal.
		return nil
	}
	if ctxErr := promptContextErr(ctx); ctxErr != nil {
		return ctxErr
	}
	if err != nil {
		if strings.Contains(string(out), "(-128)") { // User canceled.
			return ErrCanceled
		}
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// Notify shows a notification through Notification Center.
func Notify(title, body string) error {
	script := "display notification " + strconv.Quote(body) + " with title " + strconv.Quote(title)
	return exec.Command("osascript", "-e", script).Run()
}

// MenuLabel returns text unchanged: macOS menus have no mnemonics.
func MenuLabel(text string) string { return text }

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
