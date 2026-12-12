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
	top := Top(s, w)
	if top == 0 {
		return 0
	}
	return top / math.Pow(ageHours(s, now)+AgeOffsetHours, Gravity)
}

// ageHours is the age of s at now in hours, never negative: future
// timestamps (clock skew) count as age 0, not as a bonus.
func ageHours(s model.Story, now time.Time) float64 {
	age := now.Sub(storyTime(s)).Hours()
	if age < 0 || math.IsNaN(age) {
		return 0
	}
	return age
}

// boost is the multi-source factor 1 + Boost*(n-1) for the number of
// distinct sources in s. It counts sources, not sightings, and ignores
// weights: a down-weighted source still confirms the story is interesting.
func boost(s model.Story) float64 {
	sources := make(map[string]struct{}, len(s.Sightings))
	for _, sg := range s.Sightings {
		sources[sg.Source] = struct{}{}
	}
	if len(sources) == 0 {
		return 1
	}
	return 1 + Boost*float64(len(sources)-1)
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
	sortBy(stories, func(s model.Story) [2]float64 { return [2]float64{Score(s, now, w), 0} })
}

// sortBy sorts stories stably by key, highest first, comparing the key's
// elements in order; full ties go to the newer story. Keys are computed once
// per story.
func sortBy(stories []model.Story, key func(model.Story) [2]float64) {
	type keyed struct {
		s model.Story
		k [2]float64
	}
	tmp := make([]keyed, len(stories))
	for i, s := range stories {
		tmp[i] = keyed{s, key(s)}
	}
	slices.SortStableFunc(tmp, func(a, b keyed) int {
		for i := range a.k {
			switch {
			case a.k[i] > b.k[i]:
				return -1
			case a.k[i] < b.k[i]:
				return 1
			}
		}
		return storyTime(b.s).Compare(storyTime(a.s))
	})
	for i := range tmp {
		stories[i] = tmp[i].s
	}
}
