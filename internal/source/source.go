// Package source defines the adapter contract and a registry of adapter
// kinds. Each site lives in its own file and registers itself in init().
package source

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"time"

	"github.com/klppl/torget/internal/model"
)

// State is carried between fetches of one source (conditional GET).
type State struct {
	ETag         string
	LastModified string
}

// ErrNotModified is returned by Fetch when the server answered 304.
// The scheduler then keeps the previous items as current.
var ErrNotModified = errors.New("source: not modified")

// Source is one configured site.
type Source interface {
	// Name is the config name, used as model.Item.Source.
	Name() string
	// Fetch returns the current front-page items, ranked 1..N in list order.
	// The client already sets User-Agent and a timeout.
	Fetch(ctx context.Context, c *http.Client, st State) ([]model.Item, State, error)
}

// Config is the per-source part of the config file, as adapters see it.
type Config struct {
	Name     string        // unique, e.g. "tildenews"
	Kind     string        // adapter kind, e.g. "lobsters"
	URL      string        // base URL or endpoint; "" = the kind's default
	Interval time.Duration // poll interval
	Enabled  bool
	Limit    int // max items to keep per fetch; 0 = adapter default
}

// Factory builds a Source from its config.
type Factory func(cfg Config) (Source, error)

var registry = map[string]Factory{}

// Register makes an adapter kind available. Call it from init().
func Register(kind string, f Factory) {
	if _, dup := registry[kind]; dup {
		panic("source: duplicate kind " + kind)
	}
	registry[kind] = f
}

// New builds the Source for cfg.Kind.
func New(cfg Config) (Source, error) {
	f, ok := registry[cfg.Kind]
	if !ok {
		return nil, fmt.Errorf("source %q: unknown kind %q (have %v)", cfg.Name, cfg.Kind, Kinds())
	}
	return f(cfg)
}

// Kinds lists registered adapter kinds.
func Kinds() []string {
	ks := make([]string, 0, len(registry))
	for k := range registry {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}
