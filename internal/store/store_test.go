package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/klppl/torget/internal/fetch"
	"github.com/klppl/torget/internal/model"
	"github.com/klppl/torget/internal/source"
	"github.com/klppl/torget/internal/web"
)

var (
	_ fetch.Store = (*DB)(nil)
	_ web.Store   = (*DB)(nil)
)

var t0 = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func at(min int) time.Time { return t0.Add(time.Duration(min) * time.Minute) }

func openTest(t *testing.T, fuzzy bool) *DB {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "test.db"), Options{Fuzzy: fuzzy})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func item(src, id, title, url string, rank int) model.Item {
	return model.Item{
		Source: src, ExternalID: id, Title: title, URL: url,
		DiscussionURL: "https://" + src + ".example/item/" + id,
		Score:         10, Comments: 2, Rank: rank,
	}
}

func save(t *testing.T, db *DB, src string, when time.Time, items ...model.Item) {
	t.Helper()
	if err := db.SaveFetch(context.Background(), src, items, source.State{ETag: "e-" + src}, when); err != nil {
		t.Fatal(err)
	}
}

func stories(t *testing.T, db *DB, q model.StoryQuery) []model.Story {
	t.Helper()
	ss, err := db.Stories(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	return ss
}

func count(t *testing.T, db *DB, table string) int {
	t.Helper()
	var n int
	if err := db.r.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestMigrationsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "m.db")
	db, err := Open(path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	save(t, db, "hn", at(0), item("hn", "1", "Hello", "https://example.com/a", 1))
	db.Close()

	db, err = Open(path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	n, err := migrate(context.Background(), db.w)
	if err != nil || n != 0 {
		t.Fatalf("migrate on up-to-date db: applied %d, err %v", n, err)
	}
	ms, _ := loadMigrations()
	var v int
	db.r.QueryRow("PRAGMA user_version").Scan(&v)
	if v != len(ms) {
		t.Fatalf("user_version = %d, want %d", v, len(ms))
	}
	var mode string
	db.r.QueryRow("PRAGMA journal_mode").Scan(&mode)
	if mode != "wal" {
		t.Fatalf("journal_mode = %q", mode)
	}
	if got := len(stories(t, db, model.StoryQuery{})); got != 1 {
		t.Fatalf("data lost on reopen: %d stories", got)
	}
}

func TestMemoryDB(t *testing.T) {
	db, err := Open(":memory:", Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	save(t, db, "hn", at(0), item("hn", "1", "Hello", "https://example.com/a", 1))
	if got := len(stories(t, db, model.StoryQuery{})); got != 1 {
		t.Fatalf("got %d stories", got)
	}
	if err := db.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestSameURLTwoSources(t *testing.T) {
	db := openTest(t, false)
	save(t, db, "hn", at(0), item("hn", "1", "An article", "https://www.example.com/post#top", 1))
	save(t, db, "lobsters", at(1), item("lobsters", "abc", "An article", "http://example.com/post", 4))

	ss := stories(t, db, model.StoryQuery{})
	if len(ss) != 1 {
		t.Fatalf("got %d stories, want 1", len(ss))
	}
	s := ss[0]
	if len(s.Sightings) != 2 || s.Domain != "example.com" || s.SelfPost {
		t.Fatalf("story = %+v", s)
	}
	if s.Sightings[0].Source != "hn" || s.Sightings[1].Source != "lobsters" {
		t.Fatalf("sightings not ordered by first_seen: %+v", s.Sightings)
	}
	if s.Sightings[1].Rank != 4 || s.Sightings[1].ListSize != 1 {
		t.Fatalf("sighting = %+v", s.Sightings[1])
	}
}

func TestSelfPostsSeparate(t *testing.T) {
	for _, fuzzy := range []bool{false, true} {
		db := openTest(t, fuzzy)
		save(t, db, "hn", at(0), item("hn", "1", "Ask: what are you working on this month", "", 1))
		save(t, db, "lobsters", at(1), item("lobsters", "x", "Ask: what are you working on this month", "", 1))
		ss := stories(t, db, model.StoryQuery{})
		if len(ss) != 2 {
			t.Fatalf("fuzzy=%v: got %d stories, want 2", fuzzy, len(ss))
		}
		for _, s := range ss {
			if !s.SelfPost || s.Domain != "" || s.URL != s.Sightings[0].DiscussionURL {
				t.Fatalf("self-post story = %+v", s)
			}
		}
	}
}

func TestRefetchUpdatesAndKeepsGrouping(t *testing.T) {
	db := openTest(t, false)
	save(t, db, "hn", at(0), item("hn", "1", "Title", "https://example.com/a", 1))
	save(t, db, "lobsters", at(1), item("lobsters", "q", "Title", "https://example.com/a", 1))

	it := item("hn", "1", "Title", "https://example.com/moved", 3) // URL changed: stays put
	it.Score, it.Comments = 99, model.Unknown
	save(t, db, "hn", at(10), item("hn", "0", "Other", "https://other.com/", 1), it, item("hn", "2", "Third", "https://third.com/", 2))

	ss := stories(t, db, model.StoryQuery{Sources: []string{"lobsters"}})
	if len(ss) != 1 {
		t.Fatalf("got %d stories", len(ss))
	}
	all := stories(t, db, model.StoryQuery{})
	var found bool
	for _, s := range all {
		if s.ID != ss[0].ID {
			continue
		}
		found = true
		if len(s.Sightings) != 2 {
			t.Fatalf("grouping lost: %+v", s.Sightings)
		}
		h := s.Sightings[0]
		if h.Score != 99 || h.Comments != model.Unknown || h.Rank != 3 || h.ListSize != 3 ||
			!h.LastSeen.Equal(at(10)) || !h.FirstSeen.Equal(at(0)) {
			t.Fatalf("hn sighting = %+v", h)
		}
	}
	if !found || len(all) != 3 {
		t.Fatalf("stories = %d", len(all))
	}
}

func TestOnFrontPage(t *testing.T) {
	db := openTest(t, false)
	save(t, db, "hn", at(0), item("hn", "a", "A", "https://a.com/", 1), item("hn", "b", "B", "https://b.com/", 2))
	save(t, db, "hn", at(10), item("hn", "a", "A", "https://a.com/", 1))

	on := map[string]bool{}
	for _, s := range stories(t, db, model.StoryQuery{}) {
		on[s.Sightings[0].ExternalID] = s.Sightings[0].OnFrontPage
	}
	if !on["a"] || on["b"] {
		t.Fatalf("OnFrontPage = %v", on)
	}
}

func TestNotModified(t *testing.T) {
	db := openTest(t, false)
	ctx := context.Background()
	if st, err := db.State(ctx, "hn"); err != nil || st != (source.State{}) {
		t.Fatalf("State of unknown source = %+v, %v", st, err)
	}
	save(t, db, "hn", at(0), item("hn", "a", "A", "https://a.com/", 1))
	save(t, db, "lobsters", at(0), item("lobsters", "z", "Z", "https://z.com/", 1))
	if err := db.MarkNotModified(ctx, "hn", at(10)); err != nil {
		t.Fatal(err)
	}
	if st, _ := db.State(ctx, "hn"); st.ETag != "e-hn" {
		t.Fatalf("state lost on 304: %+v", st)
	}
	for _, s := range stories(t, db, model.StoryQuery{}) {
		g := s.Sightings[0]
		switch g.Source {
		case "hn":
			if !g.OnFrontPage || !g.LastSeen.Equal(at(10)) {
				t.Fatalf("hn after 304: %+v", g)
			}
		case "lobsters":
			if !g.OnFrontPage || !g.LastSeen.Equal(at(0)) {
				t.Fatalf("lobsters touched by hn 304: %+v", g)
			}
		}
	}
	// A 304 for a source never fetched just records success.
	if err := db.MarkNotModified(ctx, "new", at(10)); err != nil {
		t.Fatal(err)
	}
	save(t, db, "hn", at(20), item("hn", "b", "B", "https://b.com/", 1))
	for _, s := range stories(t, db, model.StoryQuery{Sources: []string{"hn"}}) {
		g := s.Sightings[0]
		if (g.ExternalID == "a") == g.OnFrontPage {
			t.Fatalf("after later fetch: %+v", g)
		}
	}
}

func TestSaveErrorCounters(t *testing.T) {
	db := openTest(t, false)
	ctx := context.Background()
	for i := 1; i <= 2; i++ {
		if err := db.SaveError(ctx, "hn", errors.New("boom"), at(i)); err != nil {
			t.Fatal(err)
		}
	}
	st, err := db.Statuses(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(st) != 1 || st[0].Failures != 2 || st[0].LastError != "boom" ||
		!st[0].LastErrorAt.Equal(at(2)) || !st[0].LastSuccess.IsZero() {
		t.Fatalf("statuses = %+v", st)
	}
	save(t, db, "hn", at(3), item("hn", "a", "A", "https://a.com/", 1))
	db.SaveError(ctx, "lobsters", errors.New("nope"), at(3))
	st, _ = db.Statuses(ctx)
	if len(st) != 2 || st[0].Source != "hn" || st[0].Failures != 0 || st[0].LastError != "" ||
		!st[0].LastSuccess.Equal(at(3)) || st[1].Failures != 1 {
		t.Fatalf("statuses = %+v", st)
	}
}

func TestPrune(t *testing.T) {
	db := openTest(t, false)
	ctx := context.Background()
	save(t, db, "hn", at(0), item("hn", "old", "Old", "https://old.com/", 1), item("hn", "mix", "Mix", "https://mix.com/", 2))
	save(t, db, "lobsters", at(100), item("lobsters", "new", "New", "https://new.com/", 1), item("lobsters", "mix", "Mix", "https://mix.com/", 2))

	n, err := db.Prune(ctx, at(50))
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("pruned %d stories, want 1", n)
	}
	ss := stories(t, db, model.StoryQuery{})
	if len(ss) != 2 {
		t.Fatalf("%d stories left", len(ss))
	}
	for _, s := range ss {
		if len(s.Sightings) != 1 || s.Sightings[0].Source != "lobsters" {
			t.Fatalf("story %q sightings %+v", s.Title, s.Sightings)
		}
	}
	// Deleting a story cascades to its sightings.
	if _, err := db.w.Exec("DELETE FROM stories"); err != nil {
		t.Fatal(err)
	}
	if c := count(t, db, "sightings"); c != 0 {
		t.Fatalf("%d orphan sightings", c)
	}
}

func TestStoriesQuery(t *testing.T) {
	db := openTest(t, false)
	old := item("hn", "1", "Old", "https://old.com/", 1)
	old.PostedAt = at(-600)
	save(t, db, "hn", at(0), old, item("hn", "2", "Shared", "https://shared.com/", 2))
	save(t, db, "lobsters", at(5), item("lobsters", "s", "Shared", "https://shared.com/", 1))
	save(t, db, "tildes", at(10), item("tildes", "t", "Tildes only", "https://t.com/", 1))

	all := stories(t, db, model.StoryQuery{})
	if len(all) != 3 || all[0].Title != "Tildes only" || all[2].Title != "Old" {
		t.Fatalf("order: %v", titles(all))
	}
	if !all[2].PostedAt.Equal(at(-600)) || !all[2].FirstSeen.Equal(at(0)) {
		t.Fatalf("old posted/first = %v / %v", all[2].PostedAt, all[2].FirstSeen)
	}
	if got := stories(t, db, model.StoryQuery{Since: at(-1)}); len(got) != 2 {
		t.Fatalf("since: %v", titles(got))
	}
	if got := stories(t, db, model.StoryQuery{Limit: 1}); len(got) != 1 || got[0].Title != "Tildes only" {
		t.Fatalf("limit: %v", titles(got))
	}
	got := stories(t, db, model.StoryQuery{Sources: []string{"lobsters", "tildes"}})
	if len(got) != 2 {
		t.Fatalf("sources: %v", titles(got))
	}
	for _, s := range got {
		if len(s.Sightings) != 1 || s.Sightings[0].Source == "hn" {
			t.Fatalf("sightings not filtered by source: %+v", s.Sightings)
		}
	}
	if got := stories(t, db, model.StoryQuery{Sources: []string{"nope"}}); len(got) != 0 {
		t.Fatalf("unknown source: %v", titles(got))
	}
}

func TestPostedAtEarliest(t *testing.T) {
	db := openTest(t, false)
	a := item("hn", "1", "T", "https://x.com/", 1)
	a.PostedAt = at(-30)
	b := item("lobsters", "2", "T", "https://x.com/", 1)
	b.PostedAt = at(-90)
	save(t, db, "hn", at(0), a)
	save(t, db, "lobsters", at(1), b)
	s := stories(t, db, model.StoryQuery{})[0]
	if !s.PostedAt.Equal(at(-90)) {
		t.Fatalf("PostedAt = %v", s.PostedAt)
	}
}

func TestDuplicateExternalIDsInBatch(t *testing.T) {
	db := openTest(t, false)
	save(t, db, "hn", at(0),
		item("hn", "a", "A", "https://a.com/", 1),
		item("hn", "a", "A again", "https://a.com/", 2),
		item("hn", "b", "B", "https://b.com/", 3))
	if c := count(t, db, "sightings"); c != 2 {
		t.Fatalf("%d sightings", c)
	}
	for _, s := range stories(t, db, model.StoryQuery{}) {
		g := s.Sightings[0]
		if g.ListSize != 2 || (g.ExternalID == "a" && g.Rank != 1) {
			t.Fatalf("sighting %+v", g)
		}
	}
}

func TestFuzzySameDomain(t *testing.T) {
	for _, fuzzy := range []bool{false, true} {
		db := openTest(t, fuzzy)
		save(t, db, "hn", at(0), item("hn", "1", "Go 1.27 released with faster generics and a new garbage collector", "https://go.dev/blog/go1.27", 1))
		save(t, db, "lobsters", at(5), item("lobsters", "x", "Go 1.27 released with faster generics and a new garbage collector", "https://go.dev/doc/go1.27", 1))
		// Same title on another domain never groups without TitleOnly.
		save(t, db, "tildes", at(6), item("tildes", "t", "Go 1.27 released with faster generics and a new garbage collector", "https://mirror.example/go1.27", 1))
		want := 3
		if fuzzy {
			want = 2
		}
		if got := len(stories(t, db, model.StoryQuery{})); got != want {
			t.Fatalf("fuzzy=%v: %d stories, want %d", fuzzy, got, want)
		}
	}
}

func TestFuzzyWindow(t *testing.T) {
	db := openTest(t, true)
	title := "Go 1.27 released with faster generics and a new garbage collector"
	save(t, db, "hn", at(0), item("hn", "1", title, "https://go.dev/blog/go1.27", 1))
	save(t, db, "lobsters", at(49*60), item("lobsters", "x", title, "https://go.dev/doc/go1.27", 1))
	if got := len(stories(t, db, model.StoryQuery{})); got != 2 {
		t.Fatalf("matched outside window: %d stories", got)
	}
}

func TestFuzzyTitleOnlyJoinsCrossDomain(t *testing.T) {
	db := openTest(t, true)
	save(t, db, "hn", at(0), item("hn", "1", "The surprising economics of tiny satellite launches", "https://space.example/econ", 1))
	d := item("digg", "d1", "The surprising economics of tiny satellite launches", "https://digg.com/story/d1", 1)
	d.TitleOnly = true
	save(t, db, "digg", at(5), d)

	ss := stories(t, db, model.StoryQuery{})
	if len(ss) != 1 || len(ss[0].Sightings) != 2 || ss[0].Domain != "space.example" {
		t.Fatalf("stories = %+v", ss)
	}
}

func TestFuzzyTitleUpgrade(t *testing.T) {
	db := openTest(t, true)
	d := item("digg", "d1", "the surprising economics of tiny satellite launches", "https://digg.com/story/d1", 1)
	d.TitleOnly = true
	save(t, db, "digg", at(0), d)
	save(t, db, "hn", at(5), item("hn", "1", "The Surprising Economics of Tiny Satellite Launches", "https://space.example/econ", 1))
	// The upgraded story now owns the real key, so an exact URL match joins it.
	save(t, db, "lobsters", at(6), item("lobsters", "l", "Unrelated wording", "https://www.space.example/econ", 1))

	ss := stories(t, db, model.StoryQuery{})
	if len(ss) != 1 {
		t.Fatalf("got %d stories: %v", len(ss), titles(ss))
	}
	s := ss[0]
	if s.Title != "The Surprising Economics of Tiny Satellite Launches" || s.Domain != "space.example" ||
		s.URL != "https://space.example/econ" || s.SelfPost || len(s.Sightings) != 3 {
		t.Fatalf("story not upgraded: %+v", s)
	}
}

func titles(ss []model.Story) []string {
	var out []string
	for _, s := range ss {
		out = append(out, s.Title)
	}
	return out
}
