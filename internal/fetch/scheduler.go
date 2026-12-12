package fetch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"runtime/debug"
	"sync"
	"time"

	"github.com/klppl/torget/internal/source"
)

// DefaultJitter is the recommended Options.Jitter: spread first fetches over
// half a minute so a restart does not hit every site at once.
const DefaultJitter = 30 * time.Second

// maxBackoff caps the delay after repeated failures.
const maxBackoff = 6 * time.Hour

// Options configure a Scheduler.
type Options struct {
	MaxConcurrency int           // simultaneous fetches across all sources; <= 0 means 3
	Logger         *slog.Logger  // nil means slog.Default()
	OnUpdate       func()        // called after each successful save (e.g. to drop a page cache)
	Jitter         time.Duration // first fetch of each source waits a random [0, Jitter); 0 = start at once. Use DefaultJitter in production.
	FetchTimeout   time.Duration // bound on one fetch (State + Fetch); <= 0 means client.Timeout + 10s, or 60s
}

// RetryAfterError may be implemented by an adapter error that carries a
// server's Retry-After (HTTP 429/503). The scheduler then waits at least that
// long before the next attempt (still capped at 6h).
type RetryAfterError interface {
	error
	RetryAfter() time.Duration
}

type entry struct {
	src      source.Source
	interval time.Duration
}

// Scheduler polls sources on their intervals.
type Scheduler struct {
	store   Store
	client  *http.Client
	opts    Options
	log     *slog.Logger
	sem     chan struct{}
	mu      sync.Mutex
	entries []entry
	running bool
}

// New builds a Scheduler. Add sources, then call Run.
func New(store Store, client *http.Client, opts Options) *Scheduler {
	if opts.MaxConcurrency <= 0 {
		opts.MaxConcurrency = 3
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Jitter < 0 {
		opts.Jitter = 0
	}
	if opts.FetchTimeout <= 0 {
		opts.FetchTimeout = 60 * time.Second
		if client != nil && client.Timeout > 0 {
			opts.FetchTimeout = client.Timeout + 10*time.Second
		}
	}
	return &Scheduler{
		store:  store,
		client: client,
		opts:   opts,
		log:    opts.Logger,
		sem:    make(chan struct{}, opts.MaxConcurrency),
	}
}

// Add registers src to be fetched every interval (any positive duration).
// It must be called before Run.
func (s *Scheduler) Add(src source.Source, interval time.Duration) {
	if interval <= 0 {
		panic(fmt.Sprintf("fetch: source %q: interval must be positive", src.Name()))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		panic("fetch: Add after Run")
	}
	s.entries = append(s.entries, entry{src: src, interval: interval})
}

// Run fetches every source until ctx is done, then waits for all fetch
// goroutines to exit and returns nil.
func (s *Scheduler) Run(ctx context.Context) error {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return errors.New("fetch: scheduler already running")
	}
	s.running = true
	entries := append([]entry(nil), s.entries...)
	s.mu.Unlock()

	var wg sync.WaitGroup
	for _, e := range entries {
		wg.Go(func() { s.loop(ctx, e) })
	}
	wg.Wait()
	return nil
}

func (s *Scheduler) loop(ctx context.Context, e entry) {
	name := e.src.Name()
	var delay time.Duration
	if s.opts.Jitter > 0 {
		delay = rand.N(s.opts.Jitter)
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	failures := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}

		start := time.Now()
		r := s.runOnce(ctx, e.src)
		if ctx.Err() != nil {
			return // shutting down; whatever happened is not the source's fault
		}
		if r.err != nil {
			failures++
		} else {
			failures = 0
		}
		next := nextDelay(e.interval, failures)
		var ra RetryAfterError
		if errors.As(r.err, &ra) && ra.RetryAfter() > next {
			next = min(ra.RetryAfter(), maxBackoff)
		}

		attrs := []any{"source", name, "status", r.status, "items", r.items,
			"duration", time.Since(start).Round(time.Millisecond), "next", next.Round(time.Second)}
		if r.err != nil {
			attrs = append(attrs, "failures", failures, "err", r.err)
			s.log.Warn("fetch failed", attrs...)
		} else {
			s.log.Info("fetch", attrs...)
		}
		timer.Reset(next)
	}
}

type result struct {
	status string // ok, not_modified, error, panic
	items  int
	err    error
}

// runOnce performs one fetch-and-save of src. It never panics.
func (s *Scheduler) runOnce(ctx context.Context, src source.Source) (r result) {
	select {
	case s.sem <- struct{}{}:
	case <-ctx.Done():
		return result{status: "cancelled", err: ctx.Err()}
	}
	defer func() { <-s.sem }()

	name := src.Name()
	defer func() {
		if p := recover(); p != nil {
			s.log.Error("fetch panic", "source", name, "panic", p, "stack", string(debug.Stack()))
			r = result{status: "panic", err: fmt.Errorf("panic: %v", p)}
			s.saveError(ctx, name, r.err)
		}
	}()

	fctx, cancel := context.WithTimeout(ctx, s.opts.FetchTimeout)
	defer cancel()
	st, err := s.store.State(fctx, name)
	if err != nil {
		return result{status: "error", err: fmt.Errorf("load state: %w", err)}
	}
	items, nst, err := src.Fetch(fctx, s.client, st)
	now := time.Now()
	switch {
	case errors.Is(err, source.ErrNotModified):
		if err := s.store.MarkNotModified(ctx, name, now); err != nil {
			return result{status: "error", err: fmt.Errorf("save: %w", err)}
		}
		s.updated()
		return result{status: "not_modified"}
	case err != nil:
		if ctx.Err() == nil {
			s.saveError(ctx, name, err)
		}
		return result{status: "error", err: err}
	}
	if err := s.store.SaveFetch(ctx, name, items, nst, now); err != nil {
		return result{status: "error", items: len(items), err: fmt.Errorf("save: %w", err)}
	}
	s.updated()
	return result{status: "ok", items: len(items)}
}

func (s *Scheduler) saveError(ctx context.Context, name string, ferr error) {
	defer func() {
		if p := recover(); p != nil {
			s.log.Error("save fetch error: panic", "source", name, "panic", p)
		}
	}()
	if err := s.store.SaveError(ctx, name, ferr, time.Now()); err != nil {
		s.log.Error("save fetch error", "source", name, "err", err)
	}
}

func (s *Scheduler) updated() {
	if s.opts.OnUpdate != nil {
		s.opts.OnUpdate()
	}
}

// nextDelay is the wait before the next fetch: interval after a success,
// else interval * 2^failures capped at 6h (or interval, if larger), with
// ±10% jitter.
func nextDelay(interval time.Duration, failures int) time.Duration {
	return backoff(interval, failures, rand.Float64)
}

// backoff is nextDelay with an injectable random source in [0, 1).
func backoff(interval time.Duration, failures int, rnd func() float64) time.Duration {
	if failures <= 0 {
		return interval
	}
	limit := max(maxBackoff, interval)
	d := interval
	for i := 0; i < failures && d < limit; i++ {
		d *= 2
	}
	d = min(d, limit)
	f := 0.9 + 0.2*rnd() // [0.9, 1.1)
	return time.Duration(float64(d) * f)
}

// RunPruner deletes data older than retention now and then every `every`,
// until ctx is done.
func RunPruner(ctx context.Context, store Store, retention, every time.Duration, logger *slog.Logger) {
	if logger == nil {
		logger = slog.Default()
	}
	prune := func() {
		start := time.Now()
		n, err := store.Prune(ctx, start.Add(-retention))
		if err != nil {
			if ctx.Err() == nil {
				logger.Error("prune", "err", err)
			}
			return
		}
		logger.Info("prune", "stories", n, "duration", time.Since(start).Round(time.Millisecond))
	}
	prune()
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			prune()
		}
	}
}
