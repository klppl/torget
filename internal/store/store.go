// Package store persists stories, sightings and per-source fetch state in
// SQLite (pure-Go modernc.org/sqlite, WAL mode).
//
// Connection pools: a DB holds two *sql.DB handles on the same file. The
// writer pool has exactly one connection, so writes are serialized in Go and
// never hit SQLITE_BUSY between our own goroutines (busy_timeout still covers
// external processes such as the sqlite3 shell). The reader pool has a few
// query_only connections; in WAL mode they read a consistent snapshot while a
// fetch transaction is writing, so page renders never wait on a fetch.
// A ":memory:" database cannot be shared between pools, so it uses the single
// writer connection for reads too.
package store

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" driver
)

// Options tune a DB.
type Options struct {
	Fuzzy       bool             // group items with similar titles (see SaveFetch)
	FuzzyWindow time.Duration    // only stories first seen this close to a fetch are fuzzy candidates; default 48h
	Now         func() time.Time // clock; default time.Now
}

// DB is the SQLite store. It implements fetch.Store and web.Store.
type DB struct {
	w    *sql.DB // single connection, all writes
	r    *sql.DB // read-only pool (== w for :memory:)
	opts Options
}

const (
	readerConns = 4
	busyTimeout = 5000 // ms
)

// Open opens (creating if needed) the database at path and applies pending
// migrations. path is a file name; ":memory:" gives a private in-memory DB.
func Open(path string, opts Options) (*DB, error) {
	if opts.FuzzyWindow <= 0 {
		opts.FuzzyWindow = 48 * time.Hour
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	memory := path == ":memory:"

	wq := []string{
		"_pragma=busy_timeout(" + strconv.Itoa(busyTimeout) + ")",
		"_pragma=foreign_keys(1)",
		"_txlock=immediate",
	}
	if !memory {
		wq = append(wq, "_pragma=journal_mode(WAL)", "_pragma=synchronous(NORMAL)")
	}
	w, err := sql.Open("sqlite", "file:"+path+"?"+strings.Join(wq, "&"))
	if err != nil {
		return nil, err
	}
	w.SetMaxOpenConns(1)
	w.SetMaxIdleConns(1)
	w.SetConnMaxLifetime(0)
	w.SetConnMaxIdleTime(0)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := migrate(ctx, w); err != nil {
		w.Close()
		return nil, fmt.Errorf("store: migrate %s: %w", path, err)
	}

	db := &DB{w: w, r: w, opts: opts}
	if !memory {
		rq := []string{
			"_pragma=busy_timeout(" + strconv.Itoa(busyTimeout) + ")",
			"_pragma=foreign_keys(1)",
			"_query_only=1",
		}
		r, err := sql.Open("sqlite", "file:"+path+"?"+strings.Join(rq, "&"))
		if err != nil {
			w.Close()
			return nil, err
		}
		r.SetMaxOpenConns(readerConns)
		r.SetMaxIdleConns(2)
		r.SetConnMaxIdleTime(5 * time.Minute)
		if err := r.PingContext(ctx); err != nil {
			r.Close()
			w.Close()
			return nil, fmt.Errorf("store: open reader %s: %w", path, err)
		}
		db.r = r
	}
	return db, nil
}

// Close closes both pools.
func (db *DB) Close() error {
	var err error
	if db.r != db.w {
		err = db.r.Close()
	}
	if werr := db.w.Close(); werr != nil {
		err = werr
	}
	return err
}

// Ping checks the database is reachable.
func (db *DB) Ping(ctx context.Context) error {
	var one int
	return db.r.QueryRowContext(ctx, "SELECT 1").Scan(&one)
}

//go:embed migrations/*.sql
var migrationFS embed.FS

type migration struct {
	version int
	name    string
	sql     string
}

func loadMigrations() ([]migration, error) {
	entries, err := fs.ReadDir(migrationFS, "migrations")
	if err != nil {
		return nil, err
	}
	var ms []migration
	for _, e := range entries {
		num, _, ok := strings.Cut(e.Name(), "_")
		v, err := strconv.Atoi(num)
		if !ok || err != nil || v <= 0 {
			return nil, fmt.Errorf("bad migration name %q (want NNNN_name.sql)", e.Name())
		}
		b, err := migrationFS.ReadFile("migrations/" + e.Name())
		if err != nil {
			return nil, err
		}
		ms = append(ms, migration{version: v, name: e.Name(), sql: string(b)})
	}
	sort.Slice(ms, func(i, j int) bool { return ms[i].version < ms[j].version })
	for i, m := range ms {
		if m.version != i+1 {
			return nil, fmt.Errorf("migration %s: expected version %d", m.name, i+1)
		}
	}
	return ms, nil
}

// migrate applies every migration newer than PRAGMA user_version, each in its
// own transaction together with the user_version bump. It returns how many
// were applied (0 for an up-to-date database).
func migrate(ctx context.Context, db *sql.DB) (int, error) {
	ms, err := loadMigrations()
	if err != nil {
		return 0, err
	}
	var cur int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&cur); err != nil {
		return 0, err
	}
	if cur > len(ms) {
		return 0, fmt.Errorf("database schema version %d is newer than this binary (%d)", cur, len(ms))
	}
	applied := 0
	for _, m := range ms[cur:] {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return applied, err
		}
		if _, err := tx.ExecContext(ctx, m.sql); err != nil {
			tx.Rollback()
			return applied, fmt.Errorf("%s: %w", m.name, err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", m.version)); err != nil {
			tx.Rollback()
			return applied, fmt.Errorf("%s: %w", m.name, err)
		}
		if err := tx.Commit(); err != nil {
			return applied, fmt.Errorf("%s: %w", m.name, err)
		}
		applied++
	}
	return applied, nil
}

func toUnix(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

func fromUnix(n int64) time.Time {
	if n == 0 {
		return time.Time{}
	}
	return time.Unix(n, 0)
}
