// Command salla is a self-hosted news aggregator that deduplicates front-page
// items across several sites and serves them as one list.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/klppl/torget/internal/config"
	"github.com/klppl/torget/internal/fetch"
	"github.com/klppl/torget/internal/source"
	"github.com/klppl/torget/internal/store"
	"github.com/klppl/torget/internal/web"
)

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfgPath := flag.String("config", "salla.toml", "path to TOML config file; missing default file means built-in defaults")
	debug := flag.Bool("debug", false, "debug logging")
	flag.Parse()

	level := slog.LevelInfo
	if *debug {
		level = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(log)

	explicit := false
	flag.Visit(func(f *flag.Flag) { explicit = explicit || f.Name == "config" })
	cfg, err := config.Load(*cfgPath, explicit)
	if err != nil {
		return err
	}

	db, err := store.Open(cfg.DB, store.Options{Fuzzy: cfg.Fuzzy})
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer db.Close()

	var infos []web.SourceInfo
	for _, s := range cfg.Sources {
		infos = append(infos, web.SourceInfo{Name: s.Name, Label: s.Label, Short: s.Short})
	}
	srv, err := web.New(db, web.Options{Sources: infos, Logger: log})
	if err != nil {
		return err
	}

	client := fetch.NewClient(cfg.UserAgent, cfg.FetchTimeout)
	sched := fetch.New(db, client, fetch.Options{
		MaxConcurrency: cfg.MaxConcurrency,
		Logger:         log,
		OnUpdate:       srv.Invalidate,
		Jitter:         fetch.DefaultJitter,
	})
	enabled := 0
	for _, sc := range cfg.SourceConfigs() {
		if !sc.Enabled {
			log.Info("source disabled", "source", sc.Name)
			continue
		}
		src, err := source.New(sc)
		if err != nil {
			return err
		}
		sched.Add(src, sc.Interval)
		enabled++
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var wg sync.WaitGroup
	wg.Go(func() {
		if err := sched.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
			log.Error("scheduler", "err", err)
		}
	})
	wg.Go(func() {
		fetch.RunPruner(ctx, db, time.Duration(cfg.RetentionDays)*24*time.Hour, cfg.PruneInterval, log)
	})

	hs := &http.Server{
		Addr:              cfg.Listen,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	errc := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", cfg.Listen, "sources", enabled, "db", cfg.DB, "fuzzy", cfg.Fuzzy)
		errc <- hs.ListenAndServe()
	}()

	select {
	case err := <-errc:
		stop()
		wg.Wait()
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := hs.Shutdown(sctx); err != nil {
		log.Error("http shutdown", "err", err)
	}
	wg.Wait()
	return nil
}
