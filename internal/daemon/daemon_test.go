//go:build unix

package daemon

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// serve runs handler on a Unix socket and returns a client for it.
func serve(t *testing.T, handler http.Handler) *Client {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tailmixd.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: handler}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return New(Dialer(path))
}

func TestReadEvents(t *testing.T) {
	stream := ": comment\n" +
		"event: invalidate\ndata: {\"revision\":1}\n\n" +
		"data: no type\n\n" +
		"event:invalidate\ndata:{\"revision\":2}\n\n" +
		"\n" + // a blank line with no event dispatches nothing
		"event: other\n\n" +
		"event: invalidate\n" // unterminated: not dispatched
	var got []string
	if err := readEvents(strings.NewReader(stream), func(e string) { got = append(got, e) }); err != nil {
		t.Fatal(err)
	}
	if want := []string{"invalidate", "message", "invalidate", "other"}; !slices.Equal(got, want) {
		t.Fatalf("events = %q, want %q", got, want)
	}
}

func TestStatusAndActions(t *testing.T) {
	var calls []string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/status", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"state":"up","profiles":[{"id":"p_1","name":"work","enabled":true,"runtimeState":"running","selfIps":["100.64.0.1"],"futureField":1}],
			"exitNodes":{"selected":{"profileName":"work","nodeId":"n1","state":"installed"}}}`)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		var body [512]byte
		n, _ := r.Body.Read(body[:])
		calls = append(calls, strings.TrimSpace(r.Method+" "+r.URL.EscapedPath()+" "+string(body[:n])))
		fmt.Fprint(w, `{}`)
	})
	c := serve(t, mux)
	ctx := context.Background()

	st, err := c.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.State != "up" || len(st.Profiles) != 1 || st.Profiles[0].SelfIPs[0].String() != "100.64.0.1" ||
		st.ExitNodes.Selected == nil || st.ExitNodes.Selected.NodeID != "n1" {
		t.Fatalf("status = %+v", st)
	}

	for _, err := range []error{
		c.SetExitNode(ctx, "work", "n1"),
		c.ClearExitNode(ctx),
		c.ProfileAction(ctx, "my work", "restart"),
		c.SetUp(ctx, false),
		c.SetUp(ctx, true),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	want := []string{
		`PUT /v1/exit-node {"profileName":"work","peer":"n1"}`,
		`DELETE /v1/exit-node`,
		`POST /v1/profiles/by-name/my%20work/restart`,
		`POST /v1/down`,
		`POST /v1/up`,
	}
	if !slices.Equal(calls, want) {
		t.Fatalf("calls =\n%s\nwant\n%s", strings.Join(calls, "\n"), strings.Join(want, "\n"))
	}
	if err := c.ProfileAction(ctx, "work", "delete"); err == nil {
		t.Fatal("unknown profile action was sent")
	}
}

func TestErrors(t *testing.T) {
	c := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/down":
			w.WriteHeader(http.StatusForbidden)
		case "/v1/up":
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `{"code":"permission_denied","message":"tailmix management commands require root or an operator"}`)
		default:
			w.WriteHeader(http.StatusBadGateway)
			fmt.Fprint(w, `not json`)
		}
	}))
	err := c.SetUp(context.Background(), true)
	if !PermissionDenied(err) || err.Error() != "tailmix management commands require root or an operator" {
		t.Fatalf("SetUp error = %v, want permission denied with tailmixd's message", err)
	}
	if err := c.SetUp(context.Background(), false); !PermissionDenied(err) || !strings.Contains(err.Error(), "403") {
		t.Fatalf("SetUp error for an empty 403 = %v, want permission denied naming the status", err)
	}
	if err := c.ClearExitNode(context.Background()); err == nil || PermissionDenied(err) || !strings.Contains(err.Error(), "502") {
		t.Fatalf("ClearExitNode error = %v, want one naming the HTTP status", err)
	}

	gone := New(Dialer(filepath.Join(t.TempDir(), "missing.sock")))
	if _, err := gone.Status(context.Background()); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("Status error with no daemon = %v, want ErrUnreachable", err)
	}
	if err := gone.Watch(context.Background(), func() {}); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("Watch error with no daemon = %v, want ErrUnreachable", err)
	}
}

func TestWatch(t *testing.T) {
	send := make(chan string)
	c := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/events" || r.Header.Get("Accept") != "text/event-stream" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: invalidate\ndata: {\"revision\":1}\n\n")
		w.(http.Flusher).Flush()
		for frame := range send {
			fmt.Fprint(w, frame)
			w.(http.Flusher).Flush()
		}
	}))
	changes := make(chan struct{}, 10)
	done := make(chan error, 1)
	go func() { done <- c.Watch(context.Background(), func() { changes <- struct{}{} }) }()

	wait := func(what string) {
		t.Helper()
		select {
		case <-changes:
		case <-time.After(5 * time.Second):
			t.Fatalf("no change for %s", what)
		}
	}
	wait("the initial event")
	send <- "event: invalidate\ndata: {\"revision\":2}\n\n"
	wait("a later event")
	close(send)
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "event stream ended") {
			t.Fatalf("Watch returned %v, want stream ended", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Watch did not return when the stream ended")
	}
	if len(changes) != 0 {
		t.Fatalf("%d extra changes", len(changes))
	}
}

func TestIsOperator(t *testing.T) {
	resolve := Resolver{
		UserID: func(name string) (string, error) {
			ids := map[string]string{"alex": "1000", "alex-alias": "1000", "sam": "1001"}
			if id, ok := ids[name]; ok {
				return id, nil
			}
			return "", errors.New("unknown user")
		},
		GroupID: func(name string) (string, error) {
			ids := map[string]string{"alex": "1000", "wheel": "10", "admin": "20"}
			if id, ok := ids[name]; ok {
				return id, nil
			}
			return "", errors.New("unknown group")
		},
	}
	me := Account{Name: "alex", UID: 1000, GIDs: []uint32{1000, 10}}
	for _, test := range []struct {
		operators []string
		want      bool
	}{
		{nil, false},
		{[]string{"sam"}, false},
		{[]string{"sam", "alex"}, true},
		{[]string{"user:alex"}, true},
		{[]string{"alex-alias"}, true}, // another name for the same uid
		{[]string{"uid:1000"}, true},
		{[]string{"uid:01000"}, true},
		{[]string{"uid:1001"}, false},
		{[]string{"gid:10"}, true},
		{[]string{"gid:010"}, true},
		{[]string{"group:wheel"}, true},
		{[]string{"group:alex"}, true}, // the primary group
		{[]string{"group:admin", "gid:20"}, false},
		// tailmixd does not trim, so these resolve to nothing there.
		{[]string{" alex"}, false},
		{[]string{"uid: 1000"}, false},
		{[]string{"uid:x", "nobody-known", "bogus:1000", "uid:"}, false},
	} {
		if got := IsOperator(test.operators, me, resolve); got != test.want {
			t.Errorf("IsOperator(%q) = %v, want %v", test.operators, got, test.want)
		}
	}
	if !IsOperator(nil, Account{Name: "root", UID: 0}, resolve) {
		t.Error("root is not an operator")
	}
}

func TestCheckOperatorSure(t *testing.T) {
	resolve := Resolver{
		UserID: func(name string) (string, error) {
			switch name {
			case "alex":
				return "1000", nil
			case "gone":
				return "", user.UnknownUserError(name)
			}
			return "", errors.New("directory server timed out")
		},
		GroupID: func(name string) (string, error) { return "", user.UnknownGroupError(name) },
	}
	me := Account{Name: "alex", UID: 1000}
	for _, test := range []struct {
		operators []string
		is, sure  bool
	}{
		{[]string{"gone", "group:none"}, false, true}, // missing names are answers
		{[]string{"ldapuser"}, false, false},          // a failed lookup is not
		{[]string{"ldapuser", "alex"}, true, true},    // unless the user matched anyway
	} {
		is, sure := CheckOperator(test.operators, me, resolve)
		if is != test.is || sure != test.sure {
			t.Errorf("CheckOperator(%q) = %v, %v; want %v, %v", test.operators, is, sure, test.is, test.sure)
		}
	}
}
