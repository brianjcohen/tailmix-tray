//go:build !((linux || freebsd || openbsd || netbsd) && !android) && !(darwin && !ios) && !windows

package desktop

import (
	"context"
	"errors"
	"runtime"
)

var errUnsupported = errors.New("not supported on " + runtime.GOOS)

func Notify(title, body string) error { return errUnsupported }
func OpenURL(url string) error        { return errUnsupported }
func PanelTheme() Theme               { return Unknown }

func RunAsAdmin(ctx context.Context, path string, args ...string) error { return errUnsupported }

func MenuLabel(text string) string { return text }
