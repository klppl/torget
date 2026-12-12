package source

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		in   string
		want time.Duration
	}{
		{"", 0},
		{"120", 2 * time.Minute},
		{" 0 ", 0},
		{"-5", 0},
		{"99999999", MaxRetryAfter},
		{"99999999999999999999", 0}, // overflows int64: unparseable
		{now.Add(90 * time.Second).Format(http.TimeFormat), 90 * time.Second},
		{now.Add(-time.Hour).Format(http.TimeFormat), 0},
		{now.Add(48 * time.Hour).Format(http.TimeFormat), MaxRetryAfter},
		{"soon", 0},
	} {
		if got := parseRetryAfter(tc.in, now); got != tc.want {
			t.Errorf("parseRetryAfter(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestGetHTTPError(t *testing.T) {
	for _, tc := range []struct {
		status int
		header string
		want   time.Duration
	}{
		{http.StatusTooManyRequests, "60", time.Minute},
		{http.StatusServiceUnavailable, "30", 30 * time.Second},
		{http.StatusTooManyRequests, "", 0},
		{http.StatusInternalServerError, "60", 0}, // only 429/503 honour it
		{http.StatusNotFound, "", 0},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if tc.header != "" {
				w.Header().Set("Retry-After", tc.header)
			}
			w.WriteHeader(tc.status)
		}))
		_, _, err := Get(context.Background(), srv.Client(), srv.URL+"/x", State{}, nil)
		srv.Close()
		wrapped := fmt.Errorf("site: %w", err)
		var he *HTTPError
		if !errors.As(wrapped, &he) {
			t.Fatalf("%d: want *HTTPError, got %T %v", tc.status, err, err)
		}
		if he.Status != tc.status || he.Method != http.MethodGet || !strings.HasSuffix(he.URL, "/x") {
			t.Errorf("%d: fields %+v", tc.status, he)
		}
		if he.RetryAfter() != tc.want {
			t.Errorf("%d: RetryAfter %v, want %v", tc.status, he.RetryAfter(), tc.want)
		}
		if !strings.Contains(err.Error(), fmt.Sprint(tc.status)) || !strings.Contains(err.Error(), "/x") {
			t.Errorf("%d: uninformative error %q", tc.status, err)
		}
	}
}
