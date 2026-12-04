package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
)

// ErrUnreachable wraps failures to connect to tailmixd at all.
var ErrUnreachable = errors.New("tailmixd is not reachable")

// DialFunc connects to tailmixd's control socket.
type DialFunc func(ctx context.Context) (net.Conn, error)

// Client calls tailmixd's control API. It sets no timeouts of its own:
// callers bound each call with their context, and Watch runs indefinitely.
type Client struct {
	http *http.Client
}

// New returns a client that reaches tailmixd through dial.
func New(dial DialFunc) *Client {
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dial(ctx)
		},
	}
	return &Client{http: &http.Client{Transport: transport}}
}

func (c *Client) Status(ctx context.Context) (Status, error) {
	var out Status
	err := c.do(ctx, http.MethodGet, "/v1/status", nil, &out)
	return out, err
}

func (c *Client) ExitNodes(ctx context.Context) (ExitNodes, error) {
	var out ExitNodes
	err := c.do(ctx, http.MethodGet, "/v1/exit-node", nil, &out)
	return out, err
}

// SetExitNode makes the peer with the given node ID, in the named profile,
// the exit node for the whole machine.
func (c *Client) SetExitNode(ctx context.Context, profileName, nodeID string) error {
	body := struct {
		ProfileName string `json:"profileName"`
		Peer        string `json:"peer"`
	}{profileName, nodeID}
	return c.do(ctx, http.MethodPut, "/v1/exit-node", body, nil)
}

// ClearExitNode stops using an exit node.
func (c *Client) ClearExitNode(ctx context.Context) error {
	return c.do(ctx, http.MethodDelete, "/v1/exit-node", nil, nil)
}

// ProfileAction runs "enable", "disable" or "restart" on the named profile.
func (c *Client) ProfileAction(ctx context.Context, profileName, action string) error {
	switch action {
	case "enable", "disable", "restart":
	default:
		return fmt.Errorf("unknown profile action %q", action)
	}
	return c.do(ctx, http.MethodPost, "/v1/profiles/by-name/"+url.PathEscape(profileName)+"/"+action, nil, nil)
}

// SetUp starts every enabled profile (up) or stops every profile without
// changing which are enabled (down).
func (c *Client) SetUp(ctx context.Context, up bool) error {
	path := "/v1/down"
	if up {
		path = "/v1/up"
	}
	return c.do(ctx, http.MethodPost, path, nil, nil)
}

// Operators lists who may change tailmix besides root: user names, and
// "uid:N", "gid:N" or "group:NAME" entries. Anyone may read it.
func (c *Client) Operators(ctx context.Context) ([]string, error) {
	var out struct {
		Operators []string `json:"operators"`
	}
	err := c.do(ctx, http.MethodGet, "/v1/operators", nil, &out)
	return out.Operators, err
}

// AddOperator lets the named user change tailmix. Only root may call it.
func (c *Client) AddOperator(ctx context.Context, name string) error {
	body := struct {
		Add []string `json:"add"`
	}{[]string{name}}
	return c.do(ctx, http.MethodPatch, "/v1/operators", body, nil)
}

func (c *Client) do(ctx context.Context, method, path string, request, response any) error {
	var body io.Reader
	if request != nil {
		encoded, err := json.Marshal(request)
		if err != nil {
			return err
		}
		body = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://tailmixd"+path, body)
	if err != nil {
		return err
	}
	if request != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return responseError(res)
	}
	if response == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<20))
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(response); err != nil {
		return fmt.Errorf("decode tailmixd response: %w", err)
	}
	return nil
}

func responseError(res *http.Response) error {
	var apiErr Error
	decodeErr := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&apiErr)
	if res.StatusCode == http.StatusForbidden && apiErr.Code == "" {
		// tailmixd answers 403 only for permissions; keep that meaning
		// even if the body is missing or unreadable.
		apiErr.Code = "permission_denied"
	}
	if decodeErr != nil || apiErr.Message == "" {
		apiErr.Message = "tailmixd returned " + res.Status
	}
	return &apiErr
}

func asError(err error, target **Error) bool {
	return errors.As(err, target)
}
