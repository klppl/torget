package source

import (
	"context"
	"fmt"
	"io"
	"net/http"
)

// MaxBody caps how much of a response we read (the LessWrong RSS is ~720 KB,
// the Digg news sitemap ~460 KB).
const MaxBody = 4 << 20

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
// other non-2xx status to an error. It records ETag/Last-Modified in the
// returned state.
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
		return nil, st, fmt.Errorf("%s %s: %s", req.Method, req.URL, resp.Status)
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
