package rank

// CONTRACT STUBS (v2). The rank worker implements these properly.

import (
	"time"

	"github.com/klppl/torget/internal/model"
)

// Weights scales each source's contribution by config name; a missing
// source (or a weight <= 0) counts as 1.
type Weights map[string]float64

// Of returns the weight of src.
func (w Weights) Of(src string) float64 {
	if v, ok := w[src]; ok && v > 0 {
		return v
	}
	return 1
}

// Top is Score without time decay: for "top of the last N" views.
func Top(s model.Story, w Weights) float64 { return float64(len(s.Sightings)) }

// Rising scores momentum: how fast a story is gaining, from Sighting.Gain.
func Rising(s model.Story, now time.Time, w Weights) float64 { return 0 }

// SortTop orders by Top, highest first.
func SortTop(stories []model.Story, w Weights) {}

// SortRising orders by Rising, highest first.
func SortRising(stories []model.Story, now time.Time, w Weights) {}
