// Command tailmix-tray shows tailmixd's state in the desktop's tray and lets
// the user switch the exit node and manage profiles from its menu.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"syscall"

	"github.com/brianjcohen/tailmix-tray/internal/daemon"
	"github.com/brianjcohen/tailmix-tray/internal/desktop"
	"github.com/brianjcohen/tailmix-tray/internal/icon"
	"github.com/brianjcohen/tailmix-tray/internal/instance"
	"github.com/brianjcohen/tailmix-tray/internal/tray"
)

func main() {
	log.SetFlags(0)
	log.SetPrefix("tailmix-tray: ")
	socket := flag.String("socket", daemon.DefaultSocketPath(), "path of tailmixd's control socket")
	panel := flag.String("panel", "auto", "color of the panel behind the icon: auto, dark or light")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "Usage: tailmix-tray [flags]\n\nShow tailmix in the desktop's system tray.\n\nFlags:\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() > 0 {
		flag.Usage()
		os.Exit(2)
	}
	if *showVersion {
		fmt.Println("tailmix-tray", version())
		return
	}
	if !tray.Supported {
		log.Fatalf("no tray support on %s", runtime.GOOS)
	}
	style, err := panelStyle(*panel)
	if err != nil {
		log.Print(err)
		flag.Usage()
		os.Exit(2)
	}

	release, err := instance.Lock()
	if errors.Is(err, instance.ErrRunning) {
		log.Print(err)
		return
	}
	if err != nil {
		log.Fatal(err)
	}
	defer release()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err = tray.New(tray.Options{
		Client: daemon.New(daemon.Dialer(*socket)),
		Style:  style,
		Logf:   log.Printf,
	}).Run(ctx)
	if err != nil {
		log.Fatal(err)
	}
}

func panelStyle(panel string) (icon.Style, error) {
	switch panel {
	case "dark":
		return icon.ForDarkPanel, nil
	case "light":
		return icon.ForLightPanel, nil
	case "auto":
		if desktop.PanelTheme() == desktop.Light {
			return icon.ForLightPanel, nil
		}
		// Most panels are dark, and GNOME's always is.
		return icon.ForDarkPanel, nil
	}
	return 0, fmt.Errorf("unknown -panel %q: want auto, dark or light", panel)
}

func version() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "(devel)"
}
