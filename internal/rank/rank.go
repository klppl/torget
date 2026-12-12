// Package rank computes the cross-source score of a story.
//
// The whole formula lives in Score. The constants below are the knobs; change
// them and run the tests, which check monotonic properties rather than exact
// values.
package rank

import (
	"math"
	"slices"
	"time"

	"github.com/klppl/torget/internal/model"
)

const (
	// OffFrontPageWeight scales a sighting that is no longer on its source's
	// front page. It was there recently, so it still counts, but less.
	OffFrontPageWeight = 0.5

	// Boost rewards a story seen on several distinct sources: the summed
	// position score is multiplied by 1 + Boost*(nSources-1). Two sources
	// give ×1.5, three ×2.0.
	Boost = 0.5

	// Gravity is the exponent of the time decay, as in the classic HN
	// formula. Higher values push old stories down faster.
	Gravity = 1.5

	// AgeOffsetHours is added to the age before decay so a brand-new story
	// does not get an infinite or wildly inflated score.
	AgeOffsetHours = 2.0
)

// Score returns the hotness of s at time now. Higher is better. It never
// returns NaN or Inf; a story with no sightings scores 0.
//
// The score is
//
//	boost(nSources) * Σ weight(sighting) * position(sighting)
//	-------------------------------------------------------
//	          (ageHours + AgeOffsetHours) ^ Gravity
//
// It is deliberately based on list positions only, not on points or comment
// counts. Those numbers are not comparable across sources (a top HN story has
// thousands of points, a top tilde.news story three) and some sources have
// none at all (Feber, Digg). Each site's own ranking already folds its
// engagement into the position, so the position is the one signal that means
// the same thing everywhere.
func Score(s model.Story, now time.Time, w Weights) float64 {
	var sum float64
	sources := make(map[string]struct{}, len(s.Sightings))
	for _, sg := range s.Sightings {
		wt := 1.0
		if !sg.OnFrontPage {
			wt = OffFrontPageWeight
		}
		sum += wt * w.Of(sg.Source) * position(sg.Rank, sg.ListSize)
		sources[sg.Source] = struct{}{}
	}
	if sum == 0 {
		return 0
	}

	boost := 1 + Boost*float64(len(sources)-1)

	age := now.Sub(storyTime(s)).Hours()
	if age < 0 || math.IsNaN(age) { // future timestamps, clock skew
		age = 0
	}
	return sum * boost / math.Pow(age+AgeOffsetHours, Gravity)
}

// position maps a 1-based rank in a list of listSize items to (0, 1]:
// #1 → 1.0, last → 1/listSize. Missing or inconsistent values are clamped
// instead of rejected: an unknown rank counts as last place.
func position(rank, listSize int) float64 {
	if listSize < 1 {
		listSize = max(rank, 1)
	}
	if rank < 1 {
		rank = listSize
	}
	if rank > listSize {
		listSize = rank
	}
	return 1 - float64(rank-1)/float64(listSize)
}

// storyTime is the time a story's age is measured from: PostedAt, falling
// back to FirstSeen. Zero if neither is known.
func storyTime(s model.Story) time.Time {
	if !s.PostedAt.IsZero() {
		return s.PostedAt
	}
	return s.FirstSeen
}

// Sort orders stories by Score, highest first. It is stable, and ties go to
// the newer story.
func Sort(stories []model.Story, now time.Time, w Weights) {
	type scored struct {
		s     model.Story
		score float64
	}
	tmp := make([]scored, len(stories))
	for i, s := range stories {
		tmp[i] = scored{s, Score(s, now, w)}
	}
	slices.SortStableFunc(tmp, func(a, b scored) int {
		switch {
		case a.score > b.score:
			return -1
		case a.score < b.score:
			return 1
		}
		return storyTime(b.s).Compare(storyTime(a.s))
	})
	for i := range tmp {
		stories[i] = tmp[i].s
	}
}
