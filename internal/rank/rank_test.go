package rank

import (
	"math"
	"testing"
	"time"

	"github.com/klppl/torget/internal/model"
)

var now = time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)

func sighting(src string, rank, size int) model.Sighting {
	return model.Sighting{Source: src, Rank: rank, ListSize: size, OnFrontPage: true,
		Score: model.Unknown, Comments: model.Unknown}
}

func story(age time.Duration, sg ...model.Sighting) model.Story {
	return model.Story{PostedAt: now.Add(-age), FirstSeen: now.Add(-age), Sightings: sg}
}

func TestHigherRankScoresHigher(t *testing.T) {
	prev := math.Inf(1)
	for r := 1; r <= 30; r++ {
		sc := Score(story(time.Hour, sighting("hn", r, 30)), now, nil, nil)
		if !(sc < prev) {
			t.Fatalf("rank %d: score %v not below rank %d score %v", r, sc, r-1, prev)
		}
		prev = sc
	}
}

func TestMoreSourcesScoresHigher(t *testing.T) {
	one := Score(story(time.Hour, sighting("hn", 5, 30)), now, nil, nil)
	two := Score(story(time.Hour, sighting("hn", 5, 30), sighting("lobsters", 5, 30)), now, nil, nil)
	three := Score(story(time.Hour, sighting("hn", 5, 30), sighting("lobsters", 5, 30), sighting("tildes", 5, 30)), now, nil, nil)
	if !(one < two && two < three) {
		t.Fatalf("want one < two < three, got %v %v %v", one, two, three)
	}
	// Boost applies to distinct sources only.
	dup := Score(story(time.Hour, sighting("hn", 5, 30), sighting("hn", 5, 30)), now, nil, nil)
	if !(dup < two) {
		t.Fatalf("same source twice (%v) should score below two sources (%v)", dup, two)
	}
}

func TestOlderScoresLower(t *testing.T) {
	prev := math.Inf(1)
	for _, age := range []time.Duration{0, time.Minute, time.Hour, 6 * time.Hour, 24 * time.Hour, 72 * time.Hour} {
		sc := Score(story(age, sighting("hn", 1, 30)), now, nil, nil)
		if !(sc < prev) {
			t.Fatalf("age %s: score %v not below %v", age, sc, prev)
		}
		prev = sc
	}
}

func TestOffFrontPageScoresLower(t *testing.T) {
	on := sighting("hn", 3, 30)
	off := on
	off.OnFrontPage = false
	if a, b := Score(story(time.Hour, on), now, nil, nil), Score(story(time.Hour, off), now, nil, nil); !(b < a) {
		t.Fatalf("off front page %v should be below on %v", b, a)
	}
}

func TestOddInputs(t *testing.T) {
	cases := map[string]model.Story{
		"empty":          {},
		"zero times":     {Sightings: []model.Sighting{sighting("hn", 1, 30)}},
		"future":         story(-48*time.Hour, sighting("hn", 1, 30)),
		"zero rank":      story(time.Hour, sighting("hn", 0, 30)),
		"zero list":      story(time.Hour, sighting("hn", 3, 0)),
		"negative":       story(time.Hour, sighting("hn", -4, -1)),
		"rank past list": story(time.Hour, sighting("hn", 50, 30)),
		"huge age":       story(100*365*24*time.Hour, sighting("hn", 1, 30)),
	}
	for name, s := range cases {
		sc := Score(s, now, nil, nil)
		if math.IsNaN(sc) || math.IsInf(sc, 0) || sc < 0 {
			t.Errorf("%s: bad score %v", name, sc)
		}
	}
	if sc := Score(model.Story{}, now, nil, nil); sc != 0 {
		t.Errorf("no sightings: got %v, want 0", sc)
	}
	// A future timestamp counts as age 0, not as a bonus.
	if f, z := Score(story(-48*time.Hour, sighting("hn", 1, 30)), now, nil, nil), Score(story(0, sighting("hn", 1, 30)), now, nil, nil); f != z {
		t.Errorf("future %v != now %v", f, z)
	}
}

func TestFallsBackToFirstSeen(t *testing.T) {
	old := model.Story{FirstSeen: now.Add(-48 * time.Hour), Sightings: []model.Sighting{sighting("hn", 1, 30)}}
	fresh := model.Story{FirstSeen: now.Add(-time.Hour), Sightings: []model.Sighting{sighting("hn", 1, 30)}}
	if !(Score(old, now, nil, nil) < Score(fresh, now, nil, nil)) {
		t.Fatal("FirstSeen fallback not used for age")
	}
}

func TestSort(t *testing.T) {
	a := story(time.Hour, sighting("hn", 1, 30))
	a.Title = "a"
	b := story(time.Hour, sighting("hn", 10, 30))
	b.Title = "b"
	c := story(time.Hour, sighting("hn", 1, 30), sighting("lobsters", 1, 25))
	c.Title = "c"
	// Stories with no sightings all score 0: a real tie, broken by newest first.
	tieOld := model.Story{Title: "tieOld", PostedAt: now.Add(-5 * time.Hour)}
	tieNew := model.Story{Title: "tieNew", PostedAt: now.Add(-1 * time.Hour)}

	list := []model.Story{tieOld, b, a, tieNew, c}
	Sort(list, now, nil)
	var got []string
	for _, s := range list {
		got = append(got, s.Title)
	}
	want := []string{"c", "a", "b", "tieNew", "tieOld"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}
