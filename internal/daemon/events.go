package daemon

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Watch subscribes to tailmixd's change notifications (GET /v1/events) and
// calls onChange for each one, starting with the one tailmixd sends as soon
// as the stream opens. The notifications carry no state: onChange should
// fetch whatever it shows. Watch returns when the stream ends, which is
// always an error, or when ctx is done.
func (c *Client) Watch(ctx context.Context, onChange func()) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://tailmixd/v1/events", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	res, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return responseError(res)
	}
	err = readEvents(res.Body, func(event string) {
		if event == "invalidate" {
			onChange()
		}
	})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err == nil {
		err = io.ErrUnexpectedEOF
	}
	return fmt.Errorf("tailmixd event stream ended: %w", err)
}

// readEvents parses a server-sent event stream and calls dispatch with the
// type of each event. It returns nil at the end of the stream.
func readEvents(r io.Reader, dispatch func(event string)) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 4096), 1<<20)
	event, pending := "", false
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case line == "":
			if pending {
				if event == "" {
					event = "message"
				}
				dispatch(event)
			}
			event, pending = "", false
		case strings.HasPrefix(line, ":"):
			// A comment.
		default:
			field, value, _ := strings.Cut(line, ":")
			value = strings.TrimPrefix(value, " ")
			switch field {
			case "event":
				event, pending = value, true
			case "data":
				pending = true
			}
		}
	}
	return scanner.Err()
}
