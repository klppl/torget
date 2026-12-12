package store

// CONTRACT STUBS (v2). The store worker replaces this file with real
// implementations in other files and deletes it.

import (
	"context"

	"github.com/klppl/torget/internal/model"
)

// Story returns one story with its sightings and per-sighting history.
func (db *DB) Story(ctx context.Context, id int64) (model.Story, map[int64][]model.Point, error) {
	return model.Story{}, nil, model.ErrNotFound
}

// Search runs a full-text search over titles and domains.
func (db *DB) Search(ctx context.Context, q model.SearchQuery) ([]model.Story, error) {
	return nil, nil
}
