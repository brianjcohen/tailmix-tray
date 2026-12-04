//go:build !((linux || freebsd || openbsd || netbsd) && !android) && !(darwin && !ios) && !windows

package desktop

import (
	"errors"
	"runtime"
)

var errUnsupported = errors.New("not supported on " + runtime.GOOS)

func Notify(title, body string) error { return errUnsupported }
func OpenURL(url string) error        { return errUnsupported }
func PanelTheme() Theme               { return Unknown }

func RunAsAdmin(path string, args ...string) error { return errUnsupported }
