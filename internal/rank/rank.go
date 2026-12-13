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
	// sighting values are multiplied by 1 + Boost*(nSources-1). Two sources
	// give ×2, three ×3. Being picked up independently by several
	// communities is the strongest signal this aggregator has.
	Boost = 1.0
	// VoteShare is how much of a sighting's value comes from its votes
	// (as a percentile within its own source, see Votes) rather than from
	// its list position. The rest is position.
	VoteShare = 0.6
	// NeutralVotes stands in for the vote percentile when a sighting has no
	// usable vote count (Feber, unknown scores, a source with too few
	// samples). Average, not absent: otherwise a #1 on a chronological or
	// tiny site would count in full and outrank well-voted stories.
	NeutralVotes = 0.5
	// Gravity is the exponent of the time decay. HN itself uses 1.8 on a
	// single site; across sites and with a 24h-7d window a gentler curve
	// keeps a well-voted story from last night above a 1-vote post from
	// five minutes ago.
	Gravity = 1.2
	// AgeOffsetHours is added to the age before decay so a brand-new story
	// does not get a wildly inflated score just for being new. A large
	// offset matters here because new stories have not had time to collect
	// votes, and their position on a small site's front page is mostly
	// freshness. Tuned on live data together with Gravity.
	AgeOffsetHours = 6.0
)

// Score returns the hotness of s at time now. Higher is better. It never
// returns NaN or Inf; a story with no sightings scores 0.
//
// The score is
//
//	boost(nSources) * Σ weight(source) * frontPage(sighting) * value(sighting)
//	-------------------------------------------------------------------------
//	              (ageHours + AgeOffsetHours) ^ Gravity
//
// where value blends two per-source signals, both in (0, 1]:
//
//	value = (1-VoteShare)*position + VoteShare*votePercentile
//
// Raw points are not comparable across sources (a top HN story has
// thousands, a top tilde.news story a dozen), so votes enter as a
// percentile within the story's own source: 330 points on HN and 15 on
// tilde.news can both be top-decile, while a 1-point post scores near zero
// even when a small site's chronological front page lists it first. The
// position still counts because it is what each site considers hot now.
//
// v holds each source's vote distribution (see VotesOf); with nil every
// sighting gets NeutralVotes.
func Score(s model.Story, now time.Time, w Weights, v Votes) float64 {
	top := Top(s, w, v)
	if top == 0 {
		return 0
	}
	return top / math.Pow(ageHours(s, now)+AgeOffsetHours, Gravity)
}

// value is one sighting's contribution before weight and front-page factor.
func value(sg model.Sighting, v Votes) float64 {
	pos := position(sg.Rank, sg.ListSize)
	pct, ok := v.percentile(sg.Source, sg.Score)
	if !ok {
		pct = NeutralVotes
	}
	return (1-VoteShare)*pos + VoteShare*pct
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

// Sort orders stories by Score, highest first, taking each source's vote
// distribution from the list itself. It is stable, and ties go to the newer
// story.
func Sort(stories []model.Story, now time.Time, w Weights) {
	v := VotesOf(stories)
	sortBy(stories, func(s model.Story) [2]float64 { return [2]float64{Score(s, now, w, v), 0} })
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
