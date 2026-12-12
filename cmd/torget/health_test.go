package main

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestListenPort(t *testing.T) {
	for in, want := range map[string]string{
		"":             "8080",
		":8080":        "8080",
		":9000":        "9000",
		"0.0.0.0:7000": "7000",
		"[::]:6000":    "6000",
		"localhost:80": "80",
		"example:":     "8080",
		":http":        "80",
	} {
		got, err := listenPort(in)
		if err != nil || got != want {
			t.Errorf("listenPort(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"8080", ":0", ":nosuchservice", "[::1"} {
		if got, err := listenPort(in); err == nil {
			t.Errorf("listenPort(%q) = %q, want error", in, got)
		}
	}
}

func TestCheckHealth(t *testing.T) {
	var status atomic.Int32
	status.Store(http.StatusOK)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(int(status.Load()))
	}))
	c := &http.Client{Timeout: 3 * time.Second}
	if err := checkHealth(c, srv.URL+"/healthz"); err != nil {
		t.Fatalf("healthy server: %v", err)
	}
	status.Store(http.StatusServiceUnavailable)
	if err := checkHealth(c, srv.URL+"/healthz"); err == nil {
		t.Fatal("503 should be unhealthy")
	}
	url := srv.URL + "/healthz"
	srv.Close()
	if err := checkHealth(c, url); err == nil {
		t.Fatal("stopped server should be unhealthy")
	}
}
