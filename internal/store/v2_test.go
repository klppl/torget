package store

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/klppl/torget/internal/model"
)

func scored(src, id, title, url string, rank, score, comments int) model.Item {
	it := item(src, id, title, url, rank)
	it.Score, it.Comments = score, comments
	return it
}

func points(t *testing.T, db *DB, src, extID string) []model.Point {
	t.Helper()
	var sid, storyID int64
	if err := db.r.QueryRow(`SELECT id, story_id FROM sightings WHERE source = ? AND external_id = ?`,
		src, extID).Scan(&sid, &storyID); err != nil {
		t.Fatal(err)
	}
	_, hist, err := db.Story(context.Background(), storyID)
	if err != nil {
		t.Fatal(err)
	}
	return hist[sid]
}

func search(t *testing.T, db *DB, text string, sources ...string) []model.Story {
	t.Helper()
	ss, err := db.Search(context.Background(), model.SearchQuery{Text: text, Sources: sources})
	if err != nil {
		t.Fatalf("Search(%q): %v", text, err)
	}
	return ss
}

func TestMigration0002OnPopulatedDB(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	raw, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	m1, err := migrationFS.ReadFile("migrations/0001_init.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{string(m1), `PRAGMA user_version = 1`,
		`INSERT INTO stories (id, key, url, title, domain, posted_at, first_seen, last_seen)
			VALUES (1, 'https://ex.se/a', 'https://ex.se/a', 'Räksmörgås i rymden', 'ex.se', 100, 100, 200)`,
		`INSERT INTO sightings (story_id, source, external_id, score, comments, rank, first_seen, last_seen)
			VALUES (1, 'hn', '1', 42, 7, 3, 100, 200)`,
	} {
		if _, err := raw.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	raw.Close()

	db, err := Open(path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var v int
	if err := db.r.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil || v != 2 {
		t.Fatalf("user_version = %d, %v", v, err)
	}
	ps := points(t, db, "hn", "1")
	if len(ps) != 1 || ps[0].At.Unix() != 200 || ps[0].Score != 42 || ps[0].Comments != 7 || ps[0].Rank != 3 {
		t.Fatalf("backfilled history = %+v", ps)
	}
	if ss := search(t, db, "raksmorgas"); len(ss) != 1 || ss[0].ID != 1 {
		t.Fatalf("search after backfill = %v", titles(ss))
	}
}

func TestHistoryOnlyOnChange(t *testing.T) {
	db := openTest(t, false)
	ctx := context.Background()
	a := func(score, comments, rank int) model.Item {
		return scored("hn", "1", "A story", "https://example.com/a", rank, score, comments)
	}
	save(t, db, "hn", at(0), a(10, 1, 1))
	save(t, db, "hn", at(5), a(10, 1, 1)) // no change
	save(t, db, "hn", at(10), a(12, 1, 1))
	save(t, db, "hn", at(15), a(12, 2, 1))
	save(t, db, "hn", at(20), a(12, 2, 4))
	save(t, db, "hn", at(25), a(12, 2, 4)) // no change
	if err := db.MarkNotModified(ctx, "hn", at(30)); err != nil {
		t.Fatal(err)
	}
	ps := points(t, db, "hn", "1")
	want := []int{0, 10, 15, 20}
	if len(ps) != len(want) {
		t.Fatalf("got %d points, want %d: %+v", len(ps), len(want), ps)
	}
	for i, m := range want {
		if !ps[i].At.Equal(at(m)) {
			t.Errorf("point %d at %v, want %v", i, ps[i].At, at(m))
		}
	}
	if p := ps[3]; p.Score != 12 || p.Comments != 2 || p.Rank != 4 {
		t.Errorf("last point = %+v", p)
	}
}

func TestPruneTrimsHistory(t *testing.T) {
	db := openTest(t, false)
	for i, m := range []int{0, 60, 120, 180} {
		save(t, db, "hn", at(m), scored("hn", "1", "Kept", "https://example.com/a", 1, 10+i, 0))
	}
	// Unchanged since minute 180, still seen at 600.
	save(t, db, "hn", at(600), scored("hn", "1", "Kept", "https://example.com/a", 1, 13, 0))
	save(t, db, "hn", at(0), scored("hn", "2", "Gone", "https://example.com/b", 2, 5, 0))
	save(t, db, "hn", at(600), scored("hn", "1", "Kept", "https://example.com/a", 1, 13, 0))

	if _, err := db.Prune(context.Background(), at(130)); err != nil {
		t.Fatal(err)
	}
	ps := points(t, db, "hn", "1")
	if len(ps) != 1 || !ps[0].At.Equal(at(180)) {
		t.Fatalf("after prune at 130: %+v", ps)
	}
	if n := count(t, db, "sighting_history"); n != 1 {
		t.Fatalf("history rows = %d, want 1 (deleted sighting's points cascade)", n)
	}
	// Older than every point: the latest point of a live sighting stays.
	if _, err := db.Prune(context.Background(), at(500)); err != nil {
		t.Fatal(err)
	}
	if ps := points(t, db, "hn", "1"); len(ps) != 1 {
		t.Fatalf("latest point pruned: %+v", ps)
	}
}

func sightingGain(t *testing.T, db *DB, src string) float64 {
	t.Helper()
	for _, s := range stories(t, db, model.StoryQuery{}) {
		for _, g := range s.Sightings {
			if g.Source == src {
				if g.ID == 0 {
					t.Fatal("Sighting.ID not filled")
				}
				return g.Gain
			}
		}
	}
	t.Fatalf("no sighting from %s", src)
	return 0
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestGain(t *testing.T) {
	t.Run("growing", func(t *testing.T) {
		db := openTest(t, false)
		// Points every 30 min, +10 each. Latest at 240; window start 120.
		for i := 0; i <= 8; i++ {
			save(t, db, "hn", at(i*30), scored("hn", "1", "A", "https://example.com/a", 1, 10*i, 0))
		}
		// From 120 (score 40) to 240 (score 80): 40 points in 2h.
		if g := sightingGain(t, db, "hn"); !near(g, 20) {
			t.Fatalf("gain = %v, want 20", g)
		}
	})
	t.Run("young", func(t *testing.T) {
		db := openTest(t, false)
		save(t, db, "hn", at(0), scored("hn", "1", "A", "https://example.com/a", 1, 5, 0))
		save(t, db, "hn", at(30), scored("hn", "1", "A", "https://example.com/a", 1, 15, 0))
		save(t, db, "hn", at(60), scored("hn", "1", "A", "https://example.com/a", 1, 35, 0))
		if g := sightingGain(t, db, "hn"); !near(g, 30) {
			t.Fatalf("gain = %v, want 30", g)
		}
	})
	t.Run("floor", func(t *testing.T) {
		db := openTest(t, false)
		save(t, db, "hn", at(0), scored("hn", "1", "A", "https://example.com/a", 1, 5, 0))
		save(t, db, "hn", at(1), scored("hn", "1", "A", "https://example.com/a", 1, 10, 0))
		if g := sightingGain(t, db, "hn"); !near(g, 20) {
			t.Fatalf("gain = %v, want 20 (5 points / 0.25h)", g)
		}
	})
	t.Run("unknown", func(t *testing.T) {
		db := openTest(t, false)
		save(t, db, "feber", at(0), scored("feber", "1", "A", "https://example.com/a", 1, model.Unknown, model.Unknown))
		save(t, db, "feber", at(30), scored("feber", "1", "A", "https://example.com/a", 3, model.Unknown, model.Unknown))
		if g := sightingGain(t, db, "feber"); g != 0 {
			t.Fatalf("gain = %v, want 0", g)
		}
	})
	t.Run("single point", func(t *testing.T) {
		db := openTest(t, false)
		save(t, db, "hn", at(0), scored("hn", "1", "A", "https://example.com/a", 1, 50, 0))
		save(t, db, "hn", at(30), scored("hn", "1", "A", "https://example.com/a", 1, 50, 0))
		if g := sightingGain(t, db, "hn"); g != 0 {
			t.Fatalf("gain = %v, want 0", g)
		}
	})
}

func TestGainQueryUsesPK(t *testing.T) {
	db := openTest(t, false)
	rows, err := db.r.Query(`EXPLAIN QUERY PLAN `+gainQuery, "[1,2]", 7200)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var id, parent, notused int
		var detail string
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, detail)
		if strings.Contains(detail, "sighting_history") && !strings.Contains(detail, "PRIMARY KEY") {
			t.Errorf("history access without PK: %q", detail)
		}
	}
	if t.Failed() {
		t.Log(strings.Join(plan, "\n"))
	}
}

func TestStoryLookup(t *testing.T) {
	db := openTest(t, false)
	ctx := context.Background()
	save(t, db, "hn", at(0), scored("hn", "1", "Shared", "https://example.com/a", 1, 10, 0))
	save(t, db, "lobsters", at(5), scored("lobsters", "x", "Shared", "https://example.com/a", 2, 3, 0))
	save(t, db, "hn", at(10), scored("hn", "1", "Shared", "https://example.com/a", 1, 20, 1))
	save(t, db, "hn", at(20), scored("hn", "1", "Shared", "https://example.com/a", 1, 30, 1))

	ss := stories(t, db, model.StoryQuery{})
	if len(ss) != 1 {
		t.Fatalf("stories = %v", titles(ss))
	}
	st, hist, err := db.Story(ctx, ss[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if st.Title != "Shared" || len(st.Sightings) != 2 {
		t.Fatalf("story = %+v", st)
	}
	var hn model.Sighting
	for _, g := range st.Sightings {
		if g.Source == "hn" {
			hn = g
		}
		if !g.OnFrontPage {
			t.Errorf("%s not on front page", g.Source)
		}
	}
	ps := hist[hn.ID]
	if len(ps) != 3 || ps[0].Score != 10 || ps[1].Score != 20 || ps[2].Score != 30 ||
		!ps[0].At.Before(ps[1].At) || !ps[1].At.Before(ps[2].At) {
		t.Fatalf("hn history = %+v", ps)
	}
	if hn.Gain == 0 {
		t.Error("Story did not fill Gain")
	}

	_, _, err = db.Story(ctx, 9999)
	if !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("missing story err = %v", err)
	}
}

func TestSearch(t *testing.T) {
	db := openTest(t, false)
	save(t, db, "hn", at(0),
		item("hn", "1", "Rust compiler internals", "https://blog.rust-lang.org/a", 1),
		item("hn", "2", "Räksmörgås recipes", "https://mat.se/r", 2),
		item("hn", "3", "Go generics deep dive", "https://go.dev/blog/g", 3))
	save(t, db, "lobsters", at(1),
		item("lobsters", "a", "Raksmorgas without diacritics", "https://other.se/x", 1),
		item("lobsters", "b", "Compilers are fun", "https://example.org/c", 2))

	has := func(ss []model.Story, title string) bool {
		for _, s := range ss {
			if s.Title == title {
				return true
			}
		}
		return false
	}

	if ss := search(t, db, "rust"); len(ss) != 1 || ss[0].Title != "Rust compiler internals" ||
		len(ss[0].Sightings) != 1 || ss[0].Sightings[0].ID == 0 {
		t.Fatalf("rust: %+v", ss)
	}
	// Prefix on the last word: "compil" matches compiler and compilers.
	if ss := search(t, db, "compil"); len(ss) != 2 {
		t.Fatalf("compil: %v", titles(ss))
	}
	// Only the last word is a prefix; all words must match.
	if ss := search(t, db, "rust compil"); len(ss) != 1 {
		t.Fatalf("rust compil: %v", titles(ss))
	}
	if ss := search(t, db, "ru compiler"); len(ss) != 0 {
		t.Fatalf("ru compiler: %v", titles(ss))
	}
	for _, q := range []string{"raksmorgas", "räksmörgås", "RÄKSMÖRGÅS", "räksm"} {
		ss := search(t, db, q)
		if !has(ss, "Räksmörgås recipes") || !has(ss, "Raksmorgas without diacritics") {
			t.Errorf("%q: %v", q, titles(ss))
		}
	}
	if ss := search(t, db, "go.dev"); len(ss) != 1 || ss[0].Domain != "go.dev" {
		t.Fatalf("domain go.dev: %v", titles(ss))
	}
	if ss := search(t, db, "mat.se"); len(ss) != 1 || ss[0].Title != "Räksmörgås recipes" {
		t.Fatalf("domain mat.se: %v", titles(ss))
	}
	if ss := search(t, db, "raksmorgas", "lobsters"); len(ss) != 1 ||
		ss[0].Title != "Raksmorgas without diacritics" || ss[0].Sightings[0].Source != "lobsters" {
		t.Fatalf("source filter: %v", titles(ss))
	}

	for _, q := range []string{`"`, `*`, `NEAR(`, `-`, `:`, `"unbalanced`, `rust"`, `title:rust`,
		`-rust`, `rust OR go`, `NOT`, `AND`, `^rust`, `(rust`, `rust*`, `{title}: x`, `"" "`, "\x00"} {
		if _, err := db.Search(context.Background(), model.SearchQuery{Text: q}); err != nil {
			t.Errorf("hostile %q: %v", q, err)
		}
	}
	// Syntax characters are separators, not operators.
	if ss := search(t, db, `-rust:`); len(ss) != 1 {
		t.Errorf("-rust: should find rust: %v", titles(ss))
	}
	if ss := search(t, db, `title:rust`); len(ss) != 0 {
		t.Errorf("title:rust is the words title AND rust, no column filter: %v", titles(ss))
	}
	for _, q := range []string{"", "   ", `"*-:()`} {
		if ss := search(t, db, q); len(ss) != 0 {
			t.Errorf("empty %q: %v", q, titles(ss))
		}
	}
}

func TestSearchOrderAndLimit(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "s.db"), Options{Now: func() time.Time { return at(60 * 24 * 10) }})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// Same relevance; newer must come first.
	save(t, db, "hn", at(0), item("hn", "old", "Kernel news old", "https://example.com/old", 1))
	save(t, db, "hn", at(60*24*5), item("hn", "new", "Kernel news new", "https://example.com/new", 1))
	ss := search(t, db, "kernel")
	if len(ss) != 2 || ss[0].Title != "Kernel news new" {
		t.Fatalf("order: %v", titles(ss))
	}
	ss, err = db.Search(context.Background(), model.SearchQuery{Text: "kernel", Limit: 1})
	if err != nil || len(ss) != 1 {
		t.Fatalf("limit: %v %v", titles(ss), err)
	}
}

func TestFTSFollowsTitleUpgradeAndPrune(t *testing.T) {
	db := openTest(t, true)
	ti := item("digg", "d1", "Quantum widgets announced today", "", 1)
	ti.TitleOnly = true
	save(t, db, "digg", at(0), ti)
	save(t, db, "hn", at(1), item("hn", "1", "Quantum widgets announced today!", "https://quantum.example/w", 1))
	if ss := search(t, db, "quantum.example"); len(ss) != 1 {
		t.Fatalf("after upgrade: %v", titles(ss))
	}
	if _, err := db.Prune(context.Background(), at(10)); err != nil {
		t.Fatal(err)
	}
	if ss := search(t, db, "quantum"); len(ss) != 0 {
		t.Fatalf("after prune: %v", titles(ss))
	}
	var n int
	if err := db.r.QueryRow(`SELECT count(*) FROM stories_fts WHERE stories_fts MATCH 'quantum'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("fts rows after prune = %d, %v", n, err)
	}
}
