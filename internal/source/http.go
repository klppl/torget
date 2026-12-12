package source

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// MaxBody caps how much of a response we read (the LessWrong RSS is ~720 KB).
const MaxBody = 4 << 20

// MaxRetryAfter caps a server's Retry-After, matching the scheduler's
// longest backoff.
const MaxRetryAfter = 6 * time.Hour

// HTTPError is returned by Do for a non-2xx, non-304 response. For 429 and
// 503 it carries the server's Retry-After; its method set matches
// fetch.RetryAfterError, so the scheduler waits at least that long.
type HTTPError struct {
	Method string
	URL    string
	Status int
	Retry  time.Duration // parsed Retry-After, clamped to [0, MaxRetryAfter]; 0 = none
}

func (e *HTTPError) Error() string {
	msg := fmt.Sprintf("%s %s: %d %s", e.Method, e.URL, e.Status, http.StatusText(e.Status))
	if e.Retry > 0 {
		msg += fmt.Sprintf(" (retry after %s)", e.Retry)
	}
	return msg
}

// RetryAfter is how long the server asked us to wait; 0 when it did not.
func (e *HTTPError) RetryAfter() time.Duration { return e.Retry }

// parseRetryAfter reads a Retry-After value as delay-seconds or an HTTP-date
// relative to now, clamped to [0, MaxRetryAfter]. Unparseable means 0.
func parseRetryAfter(v string, now time.Time) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	var d time.Duration
	if n, err := strconv.ParseInt(v, 10, 64); err == nil {
		if n > int64(MaxRetryAfter/time.Second) {
			return MaxRetryAfter
		}
		d = time.Duration(n) * time.Second
	} else if t, err := http.ParseTime(v); err == nil {
		d = t.Sub(now)
	} else {
		return 0
	}
	return min(max(d, 0), MaxRetryAfter)
}

// Get performs a conditional GET. On 304 it returns ErrNotModified and the
// unchanged state. Extra headers (e.g. Accept) may be passed in hdr.
func Get(ctx context.Context, c *http.Client, url string, st State, hdr http.Header) ([]byte, State, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, st, err
	}
	for k, vs := range hdr {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	if st.ETag != "" {
		req.Header.Set("If-None-Match", st.ETag)
	}
	if st.LastModified != "" {
		req.Header.Set("If-Modified-Since", st.LastModified)
	}
	return Do(c, req, st)
}

// Do sends req and reads the body, mapping 304 to ErrNotModified and any
// other non-2xx status to an *HTTPError (with Retry-After for 429 and 503).
// It records ETag/Last-Modified in the returned state.
func Do(c *http.Client, req *http.Request, st State) ([]byte, State, error) {
	resp, err := c.Do(req)
	if err != nil {
		return nil, st, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified {
		return nil, st, ErrNotModified
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		he := &HTTPError{Method: req.Method, URL: req.URL.String(), Status: resp.StatusCode}
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable {
			he.Retry = parseRetryAfter(resp.Header.Get("Retry-After"), time.Now())
		}
		return nil, st, he
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxBody+1))
	if err != nil {
		return nil, st, err
	}
	if len(body) > MaxBody {
		return nil, st, fmt.Errorf("%s: body larger than %d bytes", req.URL, MaxBody)
	}
	return body, State{ETag: resp.Header.Get("ETag"), LastModified: resp.Header.Get("Last-Modified")}, nil
}
