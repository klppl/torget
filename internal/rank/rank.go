// Package rank computes the cross-source score of a story.
//
// FOUNDATION STUB: the web/rank worker replaces this body with the real,
// well-commented formula and tests. Keep the signature.
package rank

import (
	"time"

	"github.com/klppl/torget/internal/model"
)

// Score returns the hotness of s at time now. Higher is better.
func Score(s model.Story, now time.Time) float64 {
	return float64(len(s.Sightings))
}
