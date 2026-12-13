package rank

import (
	"testing"
	"time"

	"github.com/klppl/torget/internal/model"
)

func voted(src string, rank, size, score int) model.Sighting {
	sg := sighting(src, rank, size)
	sg.Score = score
	return sg
}

func TestPercentile(t *testing.T) {
	v := Votes{"hn": {2, 2, 2, 2, 5, 10, 50, 100, 300, 900}, "tiny": {1, 2, 3}}
	low, _ := v.percentile("hn", 2)
	mid, _ := v.percentile("hn", 50)
	high, ok := v.percentile("hn", 900)
	if !ok || !(0 < low && low < mid && mid < high && high < 1) {
		t.Fatalf("want 0 < low < mid < high < 1, got %v %v %v (ok %v)", low, mid, high, ok)
	}
	// Ties share a value: four 2-point posts are all below the median.
	if low >= 0.5 {
		t.Errorf("tied bottom scores got %v, want < 0.5", low)
	}
	// A score between samples places between its neighbours.
	if p, _ := v.percentile("hn", 200); !(p > mid && p < high) {
		t.Errorf("unlisted 200: %v not between %v and %v", p, mid, high)
	}
	for name, c := range map[string]struct {
		src   string
		score int
	}{"unknown score": {"hn", model.Unknown}, "few samples": {"tiny", 3}, "no source": {"feber", 4}} {
		if _, ok := v.percentile(c.src, c.score); ok {
			t.Errorf("%s: want fallback", name)
		}
	}
	if _, ok := Votes(nil).percentile("hn", 5); ok {
		t.Error("nil Votes: want fallback")
	}
	// Only the submitter's vote: 0 whatever the source, even with no samples.
	for _, src := range []string{"hn", "tiny", "feber"} {
		if p, ok := v.percentile(src, 1); !ok || p != 0 {
			t.Errorf("%s 1 point: got %v %v, want 0 true", src, p, ok)
		}
	}
}

func TestMoreVotesScoresHigher(t *testing.T) {
	var list []model.Story
	for i := range 20 {
		list = append(list, story(time.Hour, voted("hn", i+1, 30, i*10)))
	}
	v := VotesOf(list)
	few := Score(story(time.Hour, voted("hn", 5, 30, 10)), now, nil, v)
	many := Score(story(time.Hour, voted("hn", 5, 30, 180)), now, nil, v)
	if !(few < many) {
		t.Fatalf("same position: 10 points %v should score below 180 points %v", few, many)
	}
}

// The case that prompted vote percentiles: a small site's chronological
// front page put a 1-point, 19-minute-old post at #1, and it outranked a
// 14-hour-old story with 330 points on HN that was also on Lobsters and
// tilde.news.
func TestWellVotedCrossPostBeatsFreshOneVote(t *testing.T) {
	var list []model.Story
	for i := range 30 {
		list = append(list,
			story(time.Duration(i)*time.Hour/2, voted("hn", i+1, 30, 10+i*15)),
			story(time.Duration(i)*time.Hour/2, voted("tildenews", i+1, 30, 1+i%6)),
			story(time.Duration(i)*time.Hour/2, voted("lobsters", i+1, 30, 1+i%20)),
		)
	}
	fresh := story(19*time.Minute, voted("tildenews", 1, 30, 1))
	fresh.Title = "fresh"
	cross := story(14*time.Hour, voted("hn", 25, 30, 330), voted("lobsters", 28, 30, 2), voted("tildenews", 6, 30, 15))
	cross.Title = "cross"
	list = append(list, fresh, cross)
	Sort(list, now, nil)
	pos := map[string]int{}
	for i, s := range list {
		pos[s.Title] = i
	}
	if !(pos["cross"] < pos["fresh"]) {
		v := VotesOf(list)
		t.Fatalf("cross-post at %d (%v), fresh 1-vote at %d (%v)", pos["cross"],
			Score(cross, now, nil, v), pos["fresh"], Score(fresh, now, nil, v))
	}
}
