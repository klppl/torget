// Command torget is a self-hosted news aggregator that deduplicates front-page
// items across several sites and serves them as one list.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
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
	cfgPath := flag.String("config", config.DefaultPath, "path to TOML config file; missing default file means built-in defaults")
	debug := flag.Bool("debug", false, "debug logging")
	health := flag.Bool("healthcheck", false, "check /healthz of the server on the configured port and exit 0 (healthy) or 1")
	flag.Parse()

	explicit := false
	flag.Visit(func(f *flag.Flag) { explicit = explicit || f.Name == "config" })
	path, legacy := config.ResolvePath(*cfgPath, explicit)

	if *health {
		if err := healthcheck(path, explicit); err != nil {
			fmt.Fprintln(os.Stderr, "unhealthy:", err)
			os.Exit(1)
		}
		return
	}
	if err := run(path, explicit, legacy, *debug); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

// healthcheck loads the config the server would load (without opening the
// database) and GETs /healthz on the loopback address of its listen port.
func healthcheck(path string, explicit bool) error {
	cfg, err := config.Load(path, explicit)
	if err != nil {
		return err
	}
	port, err := listenPort(cfg.Listen)
	if err != nil {
		return err
	}
	return checkHealth(&http.Client{Timeout: 3 * time.Second}, "http://"+net.JoinHostPort("127.0.0.1", port)+"/healthz")
}

func run(cfgPath string, explicit, legacy, debug bool) error {

	level := slog.LevelInfo
	if debug {
		level = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(log)

	if legacy {
		log.Warn("deprecated config file name: rename it to "+config.DefaultPath, "file", cfgPath)
	}
	cfg, err := config.Load(cfgPath, explicit)
	if err != nil {
		return err
	}
	if cfg.ResolveDB() {
		log.Warn("deprecated database file name: rename it (with its -wal/-shm files) to "+config.DefaultDB, "db", cfg.DB)
	}

	db, err := store.Open(cfg.DB, store.Options{Fuzzy: cfg.Fuzzy})
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer db.Close()

	var infos []web.SourceInfo
	for _, s := range cfg.Sources {
		infos = append(infos, web.SourceInfo{Name: s.Name, Label: s.Label, Short: s.Short, Weight: s.Weight})
	}
	srv, err := web.New(db, web.Options{Sources: infos, Logger: log, BaseURL: cfg.BaseURL})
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
