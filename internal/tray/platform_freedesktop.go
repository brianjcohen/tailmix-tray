//go:build (linux || freebsd || openbsd || netbsd) && !android

package tray

import (
	"fyne.io/systray"

	"github.com/brianjcohen/tailmix-tray/internal/icon"
	"github.com/brianjcohen/tailmix-tray/internal/model"
)

// setIdentity names the StatusNotifierItem. The library uses the title it
// has when the item is exported as the item's Id, which tray hosts use to
// remember settings such as "always shown", so it must be set first and
// never change. Hosts show it as the item's name.
func setIdentity() { systray.SetTitle("tailmix") }

func setIcon(state model.Icon, style icon.Style) { systray.SetIcon(icon.PNG(state, style)) }

// runPlatform runs the tray until stop is closed. The library calls its
// ready callback before it exports the item on D-Bus, so anything the
// callback sets can be lost and the item can show stale state until its next
// change. Hold ready back until start has exported the item.
func runPlatform(ready func(), stop <-chan struct{}) {
	exported := make(chan struct{})
	start, end := systray.RunWithExternalLoop(func() {
		<-exported
		ready()
	}, nil)
	start()
	close(exported)
	<-stop
	end()
}
