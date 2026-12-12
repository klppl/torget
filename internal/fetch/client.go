// Package fetch polls the configured sources politely and stores what they
// return: one goroutine per source, a shared concurrency limit, exponential
// backoff on failure, and panic isolation so one broken adapter never stops
// the others.
package fetch

import (
	"net/http"
	"time"
)

// NewClient returns the HTTP client every adapter uses: it sets userAgent on
// each request that has none and bounds every request by timeout. The
// transport is a clone of http.DefaultTransport, so proxies from the
// environment and transparent gzip decoding keep working.
func NewClient(userAgent string, timeout time.Duration) *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxIdleConns = 16
	t.MaxIdleConnsPerHost = 2 // one or two requests per host at a time, at most
	t.IdleConnTimeout = 90 * time.Second
	t.TLSHandshakeTimeout = 10 * time.Second
	t.ResponseHeaderTimeout = timeout
	t.ExpectContinueTimeout = time.Second
	t.ForceAttemptHTTP2 = true
	return &http.Client{
		Transport: &uaTransport{ua: userAgent, next: t},
		Timeout:   timeout,
	}
}

type uaTransport struct {
	ua   string
	next http.RoundTripper
}

func (u *uaTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if u.ua != "" && r.Header.Get("User-Agent") == "" {
		r = r.Clone(r.Context()) // a RoundTripper must not modify the caller's request
		r.Header.Set("User-Agent", u.ua)
	}
	return u.next.RoundTrip(r)
}
