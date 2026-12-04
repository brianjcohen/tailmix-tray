//go:build ((linux || freebsd || openbsd || netbsd) && !android) || (darwin && !ios) || windows

// Package tray runs the tray icon and menu for tailmixd.
package tray

import (
	"context"
	"errors"
	"os/user"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"fyne.io/systray"

	"github.com/brianjcohen/tailmix-tray/internal/daemon"
	"github.com/brianjcohen/tailmix-tray/internal/desktop"
	"github.com/brianjcohen/tailmix-tray/internal/icon"
	"github.com/brianjcohen/tailmix-tray/internal/model"
)

// Supported reports whether this platform has a tray.
const Supported = true

const (
	fetchTimeout  = 10 * time.Second
	actionTimeout = 30 * time.Second
	// grantTimeout is long because it includes typing a password.
	grantTimeout = 5 * time.Minute
	maxBackoff   = 15 * time.Second
)

// Options configures an App.
type Options struct {
	Client *daemon.Client
	// Style picks icon colors for the panel. macOS ignores it and uses a
	// template icon.
	Style icon.Style
	Logf  func(format string, args ...any)

	// Account is the user running the tray, to check against tailmixd's
	// operators. Without it the tray never offers to make the user one.
	Account *daemon.Account
	// Resolver resolves names in the operator list; it defaults to
	// daemon.SystemResolver.
	Resolver *daemon.Resolver
	// GrantControl makes the user a tailmix operator, typically by running
	// this program as root with -add-operator.
	GrantControl func(ctx context.Context) error

	// Notify and OpenURL default to the desktop package's.
	Notify  func(title, body string) error
	OpenURL func(url string) error
}

// App is the tray. Its state is only touched by the goroutine running loop,
// except where noted.
type App struct {
	client  *daemon.Client
	style   icon.Style
	logf    func(string, ...any)
	notify  func(string, string) error
	openURL func(string) error
	account *daemon.Account
	resolve daemon.Resolver
	grant   func(context.Context) error

	ctx      context.Context
	refresh  chan struct{}
	stop     chan struct{}
	stopOnce sync.Once
	// dirty forces the next update to redraw the menu: set after a failed
	// action and after any checkbox action, since some tray hosts toggle a
	// clicked checkbox themselves.
	dirty atomic.Bool
	// granting is set while a password prompt from GrantControl is open.
	granting atomic.Bool

	// opsKey and opsResult cache isOperator: resolving names can mean
	// slow directory lookups, and the list rarely changes.
	opsCached  bool
	opsKey     string
	opsResult  bool
	shown      bool
	view       model.View
	menuCancel context.CancelFunc
}

func New(opts Options) *App {
	a := &App{
		client:  opts.Client,
		style:   opts.Style,
		logf:    opts.Logf,
		notify:  opts.Notify,
		openURL: opts.OpenURL,
		account: opts.Account,
		grant:   opts.GrantControl,
		refresh: make(chan struct{}, 1),
		stop:    make(chan struct{}),
	}
	if a.logf == nil {
		a.logf = func(string, ...any) {}
	}
	if a.notify == nil {
		a.notify = desktop.Notify
	}
	if a.openURL == nil {
		a.openURL = desktop.OpenURL
	}
	a.resolve = daemon.SystemResolver
	if r := opts.Resolver; r != nil {
		if r.UserID != nil {
			a.resolve.UserID = r.UserID
		}
		if r.GroupID != nil {
			a.resolve.GroupID = r.GroupID
		}
	}
	return a
}

// Run shows the tray until Quit is called or ctx is done. Call it from the
// main goroutine: macOS requires its event loop there. It returns an error
// if there is no tray to show.
func (a *App) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	a.ctx = ctx
	go func() {
		select {
		case <-ctx.Done():
			a.Quit()
		case <-a.stop:
		}
	}()

	setIdentity()
	setIcon(model.Icon{Glyph: model.Offline}, a.style)
	systray.SetTooltip("tailmix")
	return runPlatform(func() {
		go a.watch(ctx)
		go a.loop(ctx)
	}, a.stop)
}

// Quit removes the tray and makes Run return. It is safe to call from any
// goroutine, more than once.
func (a *App) Quit() {
	a.stopOnce.Do(func() { close(a.stop) })
}

// poke asks loop to refresh. It never blocks; refreshes coalesce.
func (a *App) poke() {
	select {
	case a.refresh <- struct{}{}:
	default:
	}
}

// watch follows tailmixd's change notifications, reconnecting with backoff
// whenever the stream ends, as it does when tailmixd restarts.
func (a *App) watch(ctx context.Context) {
	backoff := time.Second
	lastErr := ""
	for {
		connected := false
		err := a.client.Watch(ctx, func() {
			connected = true
			a.poke()
		})
		if ctx.Err() != nil {
			return
		}
		if msg := err.Error(); msg != lastErr {
			a.logf("%s", msg)
			lastErr = msg
		}
		if connected {
			backoff = time.Second
			lastErr = ""
		}
		a.poke()
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(2*backoff, maxBackoff)
	}
}

func (a *App) loop(ctx context.Context) {
	a.update(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-a.refresh:
			a.update(ctx)
		}
	}
}

// isOperator reports whether the account is in tailmixd's operator list,
// resolving names only when the list has changed since the last call. An
// answer that a failed lookup may have changed is not kept, so the next
// call tries again; "no such user" or "no such group" is an answer.
func (a *App) isOperator(ops []string) bool {
	key := strings.Join(ops, "\x00")
	if a.opsCached && a.opsKey == key {
		return a.opsResult
	}
	transient := false
	check := func(lookup func(string) (string, error)) func(string) (string, error) {
		return func(name string) (string, error) {
			id, err := lookup(name)
			var noUser user.UnknownUserError
			var noGroup user.UnknownGroupError
			if err != nil && !errors.As(err, &noUser) && !errors.As(err, &noGroup) {
				transient = true
			}
			return id, err
		}
	}
	result := daemon.IsOperator(ops, *a.account, daemon.Resolver{
		UserID:  check(a.resolve.UserID),
		GroupID: check(a.resolve.GroupID),
	})
	a.opsKey, a.opsResult, a.opsCached = key, result, !transient
	return result
}

// update fetches tailmixd's state and shows it.
func (a *App) update(ctx context.Context) {
	fctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	st, err := a.client.Status(fctx)
	var exits *daemon.ExitNodes
	if err == nil && st.State == "up" {
		if e, eerr := a.client.ExitNodes(fctx); eerr == nil {
			exits = &e
		} else if ctx.Err() == nil {
			a.logf("list exit nodes: %v", eerr)
		}
	}
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		a.logf("read status: %v", err)
	}
	v := model.Build(st, exits, err)
	if err == nil && a.account != nil && a.grant != nil {
		// On failure, assume control: offering it again would only nag.
		if ops, oerr := a.client.Operators(fctx); oerr == nil && !a.isOperator(ops) {
			v.GrantControl = a.account.Name
		}
	}
	a.show(v)
}

func (a *App) show(v model.View) {
	force := a.dirty.Swap(false)
	if a.shown && !force && reflect.DeepEqual(v, a.view) {
		return
	}
	if !a.shown || v.Icon != a.view.Icon {
		setIcon(v.Icon, a.style)
	}
	if !a.shown || v.Tooltip != a.view.Tooltip {
		systray.SetTooltip(v.Tooltip)
	}
	menuOf := func(v model.View) model.View { v.Icon, v.Tooltip = model.Icon{}, ""; return v }
	if !a.shown || force || !reflect.DeepEqual(menuOf(v), menuOf(a.view)) {
		a.renderMenu(v)
	}
	a.view, a.shown = v, true
}

// act runs an action from the menu in the background, reports a failure as
// a notification, and refreshes either way. tailmixd's change notification
// usually refreshes the menu first.
func (a *App) act(what string, fn func(ctx context.Context) error) {
	a.actFor(what, actionTimeout, fn)
}

// actFor is act with a given time limit.
func (a *App) actFor(what string, timeout time.Duration, fn func(ctx context.Context) error) {
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, timeout)
		defer cancel()
		err := fn(ctx)
		if errors.Is(err, desktop.ErrCanceled) {
			err = nil // The user changed their mind; nothing to report.
		}
		if err != nil && a.ctx.Err() == nil {
			a.logf("%s: %v", what, err)
			a.dirty.Store(true)
			msg := err.Error()
			if daemon.PermissionDenied(err) && !strings.Contains(msg, "operator") {
				msg = "Changing tailmix needs root or a tailmix operator."
			}
			if nerr := a.notify("tailmix: could not "+what, msg); nerr != nil {
				a.logf("notify: %v", nerr)
			}
		}
		a.poke()
	}()
}
