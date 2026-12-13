package rank

import (
	"slices"

	"github.com/klppl/torget/internal/model"
)

// MinVoteSamples is the fewest known scores a source needs in the list
// before its votes count. With fewer, a percentile is noise, so its
// sightings fall back to position only.
const MinVoteSamples = 5

// NoVotes is the score at or below which a sighting has no votes beyond
// its submitter's own (HN, Lobsters and tilde.news start every post at 1).
// It gets percentile 0 regardless of the source's distribution, so a tiny
// site's brand-new 1-point post cannot coast on a neutral guess.
const NoVotes = 1

// Votes holds each source's known scores, sorted ascending, keyed by
// source name. It turns a raw score into a percentile within that source.
// The zero value (nil) has no distributions, so every lookup falls back.
type Votes map[string][]int

// VotesOf collects the vote distribution of every source in stories: one
// entry per sighting with a known score. The candidates of a view (one
// time window) are the reference population, so "top-decile on HN" means
// top-decile among the HN stories currently in play.
func VotesOf(stories []model.Story) Votes {
	v := Votes{}
	for _, s := range stories {
		for _, sg := range s.Sightings {
			if sg.Score >= 0 {
				v[sg.Source] = append(v[sg.Source], sg.Score)
			}
		}
	}
	for src, xs := range v {
		slices.Sort(xs)
		v[src] = xs
	}
	return v
}

// percentile returns the mid-rank percentile of score among src's scores,
// in (0, 1): the share of scores below it plus half the share equal to it.
// Ties share a value, so a source full of 1-point posts does not rank any
// of them high. ok is false when score is unknown or src has fewer than
// MinVoteSamples scores. A known score of NoVotes or less is always 0.
func (v Votes) percentile(src string, score int) (pct float64, ok bool) {
	if score >= 0 && score <= NoVotes {
		return 0, true
	}
	xs := v[src]
	if score < 0 || len(xs) < MinVoteSamples {
		return 0, false
	}
	below, _ := slices.BinarySearch(xs, score)
	end, _ := slices.BinarySearch(xs, score+1)
	equal := end - below
	n := len(xs)
	// A score not in the list (lookup from outside it) still places
	// sensibly: equal is 0 and it sits between its neighbours.
	return (float64(below) + 0.5*float64(equal) + 0.5) / float64(n+1), true
}
