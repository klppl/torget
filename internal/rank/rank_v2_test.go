package rank

import (
	"math"
	"testing"
	"time"

	"github.com/klppl/torget/internal/model"
)

func gaining(src string, rank int, gain float64) model.Sighting {
	sg := sighting(src, rank, 30)
	sg.Gain = gain
	return sg
}

func titled(title string, s model.Story) model.Story {
	s.Title = title
	return s
}

func titles(list []model.Story) []string {
	var out []string
	for _, s := range list {
		out = append(out, s.Title)
	}
	return out
}

func wantOrder(t *testing.T, list []model.Story, want ...string) {
	t.Helper()
	got := titles(list)
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestWeights(t *testing.T) {
	w := Weights{"feber": 0.5, "zero": 0, "neg": -2}
	for src, want := range map[string]float64{"feber": 0.5, "zero": 1, "neg": 1, "missing": 1} {
		if got := w.Of(src); got != want {
			t.Errorf("Of(%q) = %v, want %v", src, got, want)
		}
	}
	if got := Weights(nil).Of("hn"); got != 1 {
		t.Errorf("nil weights: %v", got)
	}

	s := story(time.Hour, sighting("feber", 1, 30))
	if !(Score(s, now, w, nil) < Score(s, now, nil, nil)) || !(Top(s, w, nil) < Top(s, nil, nil)) {
		t.Error("weight 0.5 did not lower the score")
	}
	if Score(s, now, Weights{"hn": 0.1}, nil) != Score(s, now, nil, nil) {
		t.Error("another source's weight changed the score")
	}
	// A down-weighted Feber #1 sorts below a full-weight HN #1 of the same age.
	list := []model.Story{titled("feber", s), titled("hn", story(time.Hour, sighting("hn", 1, 30)))}
	Sort(list, now, w)
	wantOrder(t, list, "hn", "feber")

	// The multi-source boost counts a down-weighted source in full.
	one := Top(story(time.Hour, sighting("hn", 1, 30)), w, nil)
	two := Top(story(time.Hour, sighting("hn", 1, 30), sighting("feber", 1, 30)), w, nil)
	if want := (1 + 0.5) * (1 + Boost); math.Abs(two/one-want) > 1e-9 {
		t.Errorf("boost with weighted source: ratio %v, want %v", two/one, want)
	}
}

func TestTopIgnoresAge(t *testing.T) {
	a := Top(story(0, sighting("hn", 3, 30)), nil, nil)
	b := Top(story(72*time.Hour, sighting("hn", 3, 30)), nil, nil)
	if a != b || a == 0 {
		t.Fatalf("Top depends on age: %v vs %v", a, b)
	}
	// Score is Top with decay.
	s := story(5*time.Hour, sighting("hn", 3, 30), sighting("lobsters", 7, 25))
	if got, want := Score(s, now, nil, nil), Top(s, nil, nil)/math.Pow(5+AgeOffsetHours, Gravity); math.Abs(got-want) > 1e-12 {
		t.Errorf("Score %v != Top/decay %v", got, want)
	}
}

func TestTopMonotonicInPosition(t *testing.T) {
	prev := math.Inf(1)
	for r := 1; r <= 30; r++ {
		sc := Top(story(time.Hour, sighting("hn", r, 30)), nil, nil)
		if !(sc < prev) {
			t.Fatalf("rank %d: top %v not below %v", r, sc, prev)
		}
		prev = sc
	}
	if Top(model.Story{}, nil, nil) != 0 {
		t.Error("empty story should be 0")
	}
}

func TestSortTop(t *testing.T) {
	list := []model.Story{
		titled("old#1", story(72*time.Hour, sighting("hn", 1, 30))),
		titled("new#5", story(time.Hour, sighting("hn", 5, 30))),
		titled("tieOld", model.Story{PostedAt: now.Add(-5 * time.Hour)}),
		titled("tieNew", model.Story{PostedAt: now.Add(-1 * time.Hour)}),
		titled("two", story(48*time.Hour, sighting("hn", 2, 30), sighting("lobsters", 2, 30))),
	}
	SortTop(list, nil)
	wantOrder(t, list, "two", "old#1", "new#5", "tieNew", "tieOld")
}

func TestRisingWithinSource(t *testing.T) {
	prev := 0.0
	for _, g := range []float64{1, 5, 20, 100, 1000} {
		r := Rising(story(time.Hour, gaining("hn", 10, g)), now, nil)
		if !(r > prev) {
			t.Fatalf("gain %v: rising %v not above %v", g, r, prev)
		}
		prev = r
	}
	if r := Rising(story(time.Hour, gaining("hn", 1, 0)), now, nil); r != 0 {
		t.Errorf("zero gain: %v", r)
	}
	// Unknown sources fall back to DefaultSourceScale.
	if a, b := Rising(story(time.Hour, gaining("new", 1, DefaultSourceScale)), now, nil), Rising(story(time.Hour, gaining("hn", 1, 50)), now, nil); math.Abs(a-b) > 1e-12 {
		t.Errorf("default scale: %v vs %v", a, b)
	}
}

func TestRisingAgePenalty(t *testing.T) {
	fresh := Rising(story(time.Hour, gaining("hn", 5, 30)), now, nil)
	old := Rising(story(72*time.Hour, gaining("hn", 5, 30)), now, nil)
	if !(old < fresh) {
		t.Fatalf("old %v should be below fresh %v", old, fresh)
	}
	// Late bump: a 3-day-old story gaining twice as fast still loses to a
	// fresh one at the median.
	list := []model.Story{
		titled("oldBump", story(72*time.Hour, gaining("hn", 1, 40))),
		titled("fresh", story(time.Hour, gaining("hn", 3, 20))),
		titled("other", story(time.Hour, gaining("hn", 8, 20))),
	}
	SortRising(list, now, nil)
	if list[0].Title == "oldBump" {
		t.Fatalf("old story with a late bump tops the list: %v", titles(list))
	}
}

func TestSortRisingNormalizesAcrossSources(t *testing.T) {
	list := []model.Story{
		titled("hn10", story(time.Hour, gaining("hn", 9, 10))),
		titled("hn20", story(time.Hour, gaining("hn", 5, 20))),
		titled("hn40", story(time.Hour, gaining("hn", 2, 40))),
		titled("tn1", story(time.Hour, gaining("tildenews", 9, 1))),
		titled("tn2", story(time.Hour, gaining("tildenews", 5, 2))),
		titled("tn5", story(time.Hour, gaining("tildenews", 1, 5))),
	}
	SortRising(list, now, nil)
	got := titles(list)
	if got[0] != "tn5" {
		t.Fatalf("tilde.news story gaining 5/h at the top of its source should lead: %v", got)
	}
	pos := map[string]int{}
	for i, n := range got {
		pos[n] = i
	}
	if pos["tn5"] > pos["hn20"] || pos["hn40"] > pos["hn20"] || pos["hn20"] > pos["hn10"] {
		t.Fatalf("bad order %v", got)
	}
	// The median story of each source normalizes to the same value.
	if pos["hn20"] != pos["tn2"]-1 && pos["tn2"] != pos["hn20"]-1 {
		t.Fatalf("medians should be adjacent: %v", got)
	}
}

func TestSortRisingZeroGainLast(t *testing.T) {
	list := []model.Story{
		titled("still#1", story(time.Hour, gaining("hn", 1, 0))),
		titled("tieOld", model.Story{PostedAt: now.Add(-5 * time.Hour)}),
		titled("slow", story(10*time.Hour, gaining("hn", 25, 0.5))),
		titled("still#9", story(time.Hour, gaining("hn", 9, 0))),
		titled("tieNew", model.Story{PostedAt: now.Add(-1 * time.Hour)}),
		titled("feber", story(time.Hour, gaining("feber", 1, 0))),
	}
	SortRising(list, now, Weights{"feber": 0.5})
	// Zero-gain stories by Score: feber #1 at weight 0.5 (0.5) is below hn #9 (0.73).
	wantOrder(t, list, "slow", "still#1", "still#9", "feber", "tieNew", "tieOld")
}

func TestRisingOddInputs(t *testing.T) {
	odd := []model.Story{
		{},
		{Sightings: []model.Sighting{gaining("hn", 1, 10)}},
		story(-48*time.Hour, gaining("hn", 1, 10)),
		story(time.Hour, gaining("hn", 1, math.NaN())),
		story(time.Hour, gaining("hn", 1, math.Inf(1))),
		story(time.Hour, gaining("hn", 1, math.Inf(-1))),
		story(time.Hour, gaining("hn", 1, -5)),
		story(time.Hour, gaining("hn", 1, 1e308), gaining("lobsters", 1, 1e308)),
		story(time.Hour, gaining("tildes", 1, 1e308), gaining("tildes", 2, 5e-324)),
		story(100*365*24*time.Hour, gaining("hn", 1, 10)),
	}
	bad := func(v float64) bool { return math.IsNaN(v) || math.IsInf(v, 0) || v < 0 }
	for i, s := range odd {
		for name, v := range map[string]float64{
			"Rising": Rising(s, now, nil), "Top": Top(s, nil, nil),
			"weighted": Rising(s, now, Weights{"hn": math.Inf(1), "lobsters": math.NaN()}),
		} {
			if bad(v) {
				t.Errorf("case %d %s: %v", i, name, v)
			}
		}
	}
	if Rising(story(time.Hour, gaining("hn", 1, math.NaN())), now, nil) != 0 {
		t.Error("NaN gain should count as 0")
	}
	SortRising(odd, now, nil) // must not panic
	SortRising(nil, now, nil)
	SortTop(nil, nil)
}
