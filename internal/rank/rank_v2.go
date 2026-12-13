package rank

import (
	"math"
	"slices"
	"time"

	"github.com/klppl/torget/internal/model"
)

// Weights scales each source's contribution by config name (the per-source
// `weight` key). A missing source, or a weight <= 0, counts as 1.
//
// Use it to tame sources whose list position does not mean "popular". Feber
// is an editorial, chronological feed: its #1 is just the newest post, so a
// weight of about 0.5 keeps it from outranking real front-page #1s on HN or
// Lobsters. Weights scale a sighting's contribution only; the multi-source
// boost still counts every distinct source in full.
type Weights map[string]float64

// Of returns the weight of src.
func (w Weights) Of(src string) float64 {
	if v, ok := w[src]; ok && v > 0 && !math.IsInf(v, 1) {
		return v
	}
	return 1
}

// Top is Score without time decay:
//
//	boost(nSources) * Σ weight(source) * frontPage(sighting) * value(sighting)
//
// It is for "top of the last 24h / 7d" views, where the caller has already
// limited the candidates to that window, so age should not matter inside it.
// A story with no sightings scores 0.
func Top(s model.Story, w Weights, v Votes) float64 {
	var sum float64
	for _, sg := range s.Sightings {
		f := 1.0
		if !sg.OnFrontPage {
			f = OffFrontPageWeight
		}
		sum += w.Of(sg.Source) * f * value(sg, v)
	}
	if sum == 0 {
		return 0
	}
	return sum * boost(s)
}

// SortTop orders stories by Top, highest first. It is stable, and ties go
// to the newer story.
func SortTop(stories []model.Story, w Weights) {
	v := VotesOf(stories)
	sortBy(stories, func(s model.Story) [2]float64 { return [2]float64{Top(s, w, v), 0} })
}

// Rising: momentum.
//
// Each sighting carries Gain, the points per hour it gained over roughly the
// last model.GainWindow. Raw gains are not comparable across sources: an HN
// story gains hundreds of points an hour, a hot tilde.news story a few. So
// each gain is first normalized against its own source:
//
//   - In a list (SortRising), against the other candidates from the same
//     source: norm = log2(1 + gain/median), where median is the median
//     positive gain of that source in the list. A source's typical story
//     scores 1, twice the median ~1.58, ten times ~3.46; the log keeps one
//     runaway HN story from dwarfing everything else.
//   - Alone (Rising), against a fixed scale: norm = log1p(gain) /
//     log1p(SourceScale[src]). Same shape, rougher reference point.
//
// The story's rising score is then
//
//	boost(nSources) * Σ weight(source) * norm(sighting)
//	---------------------------------------------------
//	         (ageHours + AgeOffsetHours) ^ RisingAgeExp
//
// The age penalty is mild (a square root, against Gravity 1.5 in Score):
// momentum is what matters, but a three-day-old story with a late bump
// should not top the list. Negative, NaN or infinite gains count as 0, and
// a story with no gain at all scores 0; SortRising puts those last, ordered
// by Score.

// maxGainRatio caps gain/median in SortRising so a near-zero median
// cannot overflow the score.
const maxGainRatio = 1e6

// RisingAgeExp is the exponent of Rising's age penalty.
const RisingAgeExp = 0.5

// DefaultSourceScale is the SourceScale of a source not in the table.
const DefaultSourceScale = 50.0

// SourceScale is a typical points-per-hour gain of a story on each source's
// front page, by default config name. It is only used by Rising on a single
// story; SortRising measures each source against the list instead. A gain
// equal to the scale normalizes to 1.
var SourceScale = map[string]float64{
	"hn":        50,
	"lobsters":  5,
	"tildenews": 2,
	"tildes":    5,
	"lesswrong": 5,
}

// Rising returns the momentum of s at now, normalizing each gain with
// SourceScale. Use SortRising to rank a list: it normalizes against the
// list itself, which is more accurate.
func Rising(s model.Story, now time.Time, w Weights) float64 {
	return rising(s, now, w, func(sg model.Sighting) float64 {
		scale, ok := SourceScale[sg.Source]
		if !ok || !(scale > 0) {
			scale = DefaultSourceScale
		}
		return math.Log1p(cleanGain(sg.Gain)) / math.Log1p(scale)
	})
}

// SortRising orders stories by momentum, highest first, normalizing each
// source's gains against that source's median positive gain in stories.
// Stories with no gain go last, ordered by Score. Ties go to the newer story.
func SortRising(stories []model.Story, now time.Time, w Weights) {
	med := medianGains(stories)
	v := VotesOf(stories)
	norm := func(sg model.Sighting) float64 {
		g := cleanGain(sg.Gain)
		if g == 0 {
			return 0
		}
		return math.Log2(1 + min(g/med[sg.Source], maxGainRatio))
	}
	sortBy(stories, func(s model.Story) [2]float64 {
		return [2]float64{rising(s, now, w, norm), Score(s, now, w, v)}
	})
}

// rising is the shared formula, given a per-sighting normalization.
func rising(s model.Story, now time.Time, w Weights, norm func(model.Sighting) float64) float64 {
	var sum float64
	for _, sg := range s.Sightings {
		sum += w.Of(sg.Source) * norm(sg)
	}
	if !(sum > 0) || math.IsInf(sum, 0) {
		return 0
	}
	return sum * boost(s) / math.Pow(ageHours(s, now)+AgeOffsetHours, RisingAgeExp)
}

// cleanGain returns g, or 0 if it is negative, NaN or infinite.
func cleanGain(g float64) float64 {
	if !(g > 0) || math.IsInf(g, 1) {
		return 0
	}
	return g
}

// medianGains returns, per source, the median positive gain among the
// sightings in stories. Sources with no positive gain are absent.
func medianGains(stories []model.Story) map[string]float64 {
	gains := map[string][]float64{}
	for _, s := range stories {
		for _, sg := range s.Sightings {
			if g := cleanGain(sg.Gain); g > 0 {
				gains[sg.Source] = append(gains[sg.Source], g)
			}
		}
	}
	med := make(map[string]float64, len(gains))
	for src, g := range gains {
		slices.Sort(g)
		m := g[len(g)/2]
		if len(g)%2 == 0 {
			m = (g[len(g)/2-1] + m) / 2
		}
		med[src] = m
	}
	return med
}
