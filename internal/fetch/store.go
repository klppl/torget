package fetch

import (
	"context"
	"time"

	"github.com/klppl/torget/internal/model"
	"github.com/klppl/torget/internal/source"
)

// Store is what the scheduler needs from storage. *store.DB implements it.
type Store interface {
	// State returns the saved conditional-GET state for a source.
	State(ctx context.Context, src string) (source.State, error)
	// SaveFetch records a successful fetch: upserts items (grouping them into
	// stories), saves the new state, and marks src's last success at `at`.
	SaveFetch(ctx context.Context, src string, items []model.Item, st source.State, at time.Time) error
	// MarkNotModified records a 304: last success = at, current items stay current.
	MarkNotModified(ctx context.Context, src string, at time.Time) error
	// SaveError records a failed fetch (increments consecutive failures).
	SaveError(ctx context.Context, src string, err error, at time.Time) error
	// Prune deletes sightings/stories older than before; returns stories removed.
	Prune(ctx context.Context, before time.Time) (int, error)
}
