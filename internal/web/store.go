package web

import (
	"context"

	"github.com/klppl/torget/internal/model"
)

// Store is what the web layer reads. *store.DB implements it.
type Store interface {
	// Stories returns candidate stories with their sightings filled in,
	// newest PostedAt first. Ranking is done by the caller (package rank).
	Stories(ctx context.Context, q model.StoryQuery) ([]model.Story, error)
	// Story returns one story with all its sightings, and the recorded
	// history per sighting (keyed by Sighting.ID, oldest first).
	// model.ErrNotFound if there is no such id.
	Story(ctx context.Context, id int64) (model.Story, map[int64][]model.Point, error)
	// Search returns stories matching q, best match first, sightings filled.
	Search(ctx context.Context, q model.SearchQuery) ([]model.Story, error)
	// Statuses reports per-source fetch health, for /healthz.
	Statuses(ctx context.Context) ([]model.SourceStatus, error)
	// Ping checks the database is reachable.
	Ping(ctx context.Context) error
}
