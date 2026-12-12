package fetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/klppl/torget/internal/model"
	"github.com/klppl/torget/internal/source"
)

type fakeStore struct {
	mu          sync.Mutex
	saved       map[string]int // SaveFetch calls per source
	notModified map[string]int
	errors      map[string]int
	pruned      int
}

func newFakeStore() *fakeStore {
	return &fakeStore{saved: map[string]int{}, notModified: map[string]int{}, errors: map[string]int{}}
}

func (f *fakeStore) State(context.Context, string) (source.State, error) {
	return source.State{ETag: "x"}, nil
}

func (f *fakeStore) SaveFetch(_ context.Context, src string, _ []model.Item, _ source.State, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saved[src]++
	return nil
}

func (f *fakeStore) MarkNotModified(_ context.Context, src string, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.notModified[src]++
	return nil
}

func (f *fakeStore) SaveError(_ context.Context, src string, _ error, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.errors[src]++
	return nil
}

func (f *fakeStore) Prune(context.Context, time.Time) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pruned++
	return 0, nil
}

func (f *fakeStore) get(m map[string]int, src string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return m[src]
}

type fakeSource struct {
	name     string
	fetch    func(context.Context) ([]model.Item, error)
	inFlight *atomic.Int32
	maxSeen  *atomic.Int32
}

func (s *fakeSource) Name() string { return s.name }

func (s *fakeSource) Fetch(ctx context.Context, _ *http.Client, st source.State) ([]model.Item, source.State, error) {
	if s.inFlight != nil {
		n := s.inFlight.Add(1)
		defer s.inFlight.Add(-1)
		for {
			m := s.maxSeen.Load()
			if n <= m || s.maxSeen.CompareAndSwap(m, n) {
				break
			}
		}
		select {
		case <-time.After(2 * time.Millisecond):
		case <-ctx.Done():
		}
	}
	items, err := s.fetch(ctx)
	return items, st, err
}

func quietLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestSchedulerIsolatesFailures(t *testing.T) {
	st := newFakeStore()
	var updates atomic.Int32
	s := New(st, http.DefaultClient, Options{
		MaxConcurrency: 2, Logger: quietLogger(),
		OnUpdate: func() { updates.Add(1) },
	})
	ok := func(context.Context) ([]model.Item, error) {
		return []model.Item{{Source: "ok", ExternalID: "1"}}, nil
	}
	s.Add(&fakeSource{name: "ok", fetch: ok}, time.Millisecond)
	s.Add(&fakeSource{name: "bad", fetch: func(context.Context) ([]model.Item, error) {
		return nil, errors.New("boom")
	}}, time.Millisecond)
	s.Add(&fakeSource{name: "panicky", fetch: func(context.Context) ([]model.Item, error) {
		panic("adapter bug")
	}}, time.Millisecond)
	s.Add(&fakeSource{name: "same", fetch: func(context.Context) ([]model.Item, error) {
		return nil, source.ErrNotModified
	}}, time.Millisecond)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- s.Run(ctx) }()

	waitFor(t, "repeated fetches of every source", func() bool {
		return st.get(st.saved, "ok") >= 3 && st.get(st.errors, "bad") >= 1 &&
			st.get(st.errors, "panicky") >= 1 && st.get(st.notModified, "same") >= 2
	})
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
	if st.get(st.saved, "bad")+st.get(st.saved, "panicky") != 0 {
		t.Fatal("failing sources were saved")
	}
	if st.get(st.errors, "ok") != 0 {
		t.Fatal("ok source recorded an error")
	}
	if u := updates.Load(); u < 3 {
		t.Fatalf("OnUpdate fired %d times", u)
	}
}

func TestSchedulerConcurrencyLimit(t *testing.T) {
	st := newFakeStore()
	var inFlight, maxSeen atomic.Int32
	s := New(st, http.DefaultClient, Options{MaxConcurrency: 2, Logger: quietLogger()})
	for _, n := range []string{"a", "b", "c", "d", "e", "f"} {
		s.Add(&fakeSource{name: n, inFlight: &inFlight, maxSeen: &maxSeen,
			fetch: func(context.Context) ([]model.Item, error) { return nil, nil }}, time.Millisecond)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- s.Run(ctx) }()
	waitFor(t, "fetches", func() bool {
		for _, n := range []string{"a", "b", "c", "d", "e", "f"} {
			if st.get(st.saved, n) < 3 {
				return false
			}
		}
		return true
	})
	cancel()
	<-done
	if m := maxSeen.Load(); m > 2 || m < 1 {
		t.Fatalf("max in-flight = %d, limit 2", m)
	}
}

func TestSchedulerShutdownDuringFetch(t *testing.T) {
	st := newFakeStore()
	started := make(chan struct{}, 1)
	s := New(st, http.DefaultClient, Options{Logger: quietLogger(), Jitter: time.Millisecond})
	s.Add(&fakeSource{name: "slow", fetch: func(ctx context.Context) ([]model.Item, error) {
		select {
		case started <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}}, time.Hour)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- s.Run(ctx) }()
	<-started
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run did not return promptly")
	}
	if st.get(st.errors, "slow") != 0 {
		t.Fatal("shutdown recorded as a source error")
	}
}

func TestBackoff(t *testing.T) {
	const iv = 10 * time.Minute
	lo := func() float64 { return 0 }
	hi := func() float64 { return 0.999999 }
	tests := []struct {
		interval time.Duration
		failures int
		rnd      func() float64
		want     time.Duration
	}{
		{iv, 0, lo, iv},
		{iv, 0, hi, iv},
		{iv, 1, func() float64 { return 0.5 }, 20 * time.Minute},
		{iv, 3, func() float64 { return 0.5 }, 80 * time.Minute},
		{iv, 1, lo, 18 * time.Minute},
		{iv, 10, func() float64 { return 0.5 }, 6 * time.Hour},
		{iv, 1000, func() float64 { return 0.5 }, 6 * time.Hour},
		{8 * time.Hour, 2, func() float64 { return 0.5 }, 8 * time.Hour},
	}
	for _, tt := range tests {
		if got := backoff(tt.interval, tt.failures, tt.rnd); got != tt.want {
			t.Errorf("backoff(%v, %d) = %v, want %v", tt.interval, tt.failures, got, tt.want)
		}
	}
	if got := backoff(iv, 1, hi); got <= 21*time.Minute || got >= 22*time.Minute {
		t.Errorf("backoff +10%% = %v", got)
	}
	for i := 0; i < 1000; i++ {
		d := nextDelay(iv, 2)
		if d < 36*time.Minute || d >= 44*time.Minute {
			t.Fatalf("nextDelay(10m, 2) = %v out of ±10%% of 40m", d)
		}
	}
}

type retryErr struct{ d time.Duration }

func (e retryErr) Error() string             { return "429" }
func (e retryErr) RetryAfter() time.Duration { return e.d }

func TestRetryAfterHonoured(t *testing.T) {
	st := newFakeStore()
	var calls atomic.Int32
	s := New(st, http.DefaultClient, Options{Logger: quietLogger()})
	s.Add(&fakeSource{name: "limited", fetch: func(context.Context) ([]model.Item, error) {
		calls.Add(1)
		return nil, retryErr{time.Hour}
	}}, time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- s.Run(ctx) }()
	waitFor(t, "first fetch", func() bool { return st.get(st.errors, "limited") == 1 })
	time.Sleep(50 * time.Millisecond)
	cancel()
	<-done
	if c := calls.Load(); c != 1 {
		t.Fatalf("fetched %d times despite Retry-After", c)
	}
}

// TestRetryAfterFromHTTPError drives a real 429 through source.Get, wrapped
// the way adapters wrap it, and checks the scheduler backs off.
func TestRetryAfterFromHTTPError(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Retry-After", "3600")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()

	var gotErr atomic.Value
	st := newFakeStore()
	s := New(st, srv.Client(), Options{Logger: quietLogger()})
	s.Add(&fakeSource{name: "limited", fetch: func(ctx context.Context) ([]model.Item, error) {
		_, _, err := source.Get(ctx, srv.Client(), srv.URL+"/hot.json", source.State{}, nil)
		err = fmt.Errorf("limited: %w", err)
		gotErr.Store(err)
		return nil, err
	}}, time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- s.Run(ctx) }()
	waitFor(t, "first fetch", func() bool { return st.get(st.errors, "limited") == 1 })
	time.Sleep(50 * time.Millisecond)
	cancel()
	<-done

	var ra RetryAfterError
	if err, _ := gotErr.Load().(error); !errors.As(err, &ra) || ra.RetryAfter() != time.Hour {
		t.Fatalf("error %v does not carry Retry-After 1h", err)
	}
	if h := hits.Load(); h != 1 {
		t.Fatalf("server hit %d times despite Retry-After", h)
	}
}

func TestRunPruner(t *testing.T) {
	st := newFakeStore()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { RunPruner(ctx, st, time.Hour, time.Millisecond, quietLogger()); close(done) }()
	waitFor(t, "prunes", func() bool {
		st.mu.Lock()
		defer st.mu.Unlock()
		return st.pruned >= 3
	})
	cancel()
	<-done
}

func TestNewClientUserAgent(t *testing.T) {
	var got []string
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = append(got, r.Header.Get("User-Agent"))
		mu.Unlock()
	}))
	defer srv.Close()

	c := NewClient("Torget/test (+https://example.com)", 5*time.Second)
	if c.Timeout != 5*time.Second {
		t.Fatalf("timeout = %v", c.Timeout)
	}
	req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if req.Header.Get("User-Agent") != "" {
		t.Fatal("caller's request was modified")
	}
	req2, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
	req2.Header.Set("User-Agent", "custom")
	resp, err = c.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 2 || got[0] != "Torget/test (+https://example.com)" || got[1] != "custom" {
		t.Fatalf("User-Agent = %q", got)
	}
}
