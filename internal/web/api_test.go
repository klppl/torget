package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/klppl/torget/internal/model"
)

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("content type %q", ct)
	}
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("%v in %s", err, rec.Body)
	}
	return v
}

func apiIDs(l apiStoryList) []int64 {
	ids := []int64{}
	for _, st := range l.Stories {
		ids = append(ids, st.ID)
	}
	return ids
}

func TestAPISources(t *testing.T) {
	rec := get(t, newTest(t, &fakeStore{}), "/api/v1/sources")
	want := `{"sources":[{"name":"hn","label":"Hacker News","short":"HN"},` +
		`{"name":"lobsters","label":"Lobsters","short":"L"},{"name":"tildes","label":"Tildes","short":"T"}]}`
	if rec.Code != 200 || rec.Body.String() != want {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}

func TestAPIStoryJSON(t *testing.T) {
	st := testStories()[0]
	st.PostedAt = st.PostedAt.Add(123 * time.Millisecond)
	st.Sightings = st.Sightings[:1]
	st.Sightings[0].Comments = model.Unknown
	st.Sightings[0].Gain = 12.5
	rec := get(t, newTest(t, &fakeStore{stories: []model.Story{st}}), "/api/v1/stories")
	want := `{"stories":[{"id":1,"title":"Rust 2.0 released","url":"https://example.com/rust","domain":"example.com",` +
		`"self_post":false,"posted_at":"2026-12-12T09:00:00Z","first_seen":"2026-12-12T09:00:00Z","sightings":[` +
		`{"source":"hn","url":"https://news.ycombinator.com/item?id=1","points":512,"comments":null,"rank":1,` +
		`"list_size":30,"on_front_page":true,"gain_per_hour":12.5,` +
		`"first_seen":"2026-12-12T10:00:00Z","last_seen":"2026-12-12T11:50:00Z"}]}]}`
	if got := rec.Body.String(); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestAPIStories(t *testing.T) {
	const day = 24 * time.Hour
	cases := []struct {
		query   string
		window  time.Duration
		sources []string
		ids     []int64 // sorted
	}{
		{"", 2 * day, []string{"hn", "lobsters", "tildes"}, []int64{1, 3}},
		{"?view=rising", 2 * day, []string{"hn", "lobsters", "tildes"}, []int64{1, 3}},
		{"?view=top", day, []string{"hn", "lobsters", "tildes"}, []int64{1, 3}},
		{"?view=new&t=7d", 7 * day, []string{"hn", "lobsters", "tildes"}, []int64{1, 3}},
		{"?hide=tildes,bogus", 2 * day, []string{"hn", "lobsters"}, []int64{1}},
		{"?hide=", 2 * day, []string{"hn", "lobsters", "tildes"}, []int64{1, 3}},
		{"?show=multi", 2 * day, []string{"hn", "lobsters", "tildes"}, []int64{1}},
		{"?show=links", 2 * day, []string{"hn", "lobsters", "tildes"}, []int64{1}},
	}
	for _, c := range cases {
		t.Run(c.query, func(t *testing.T) {
			st := &fakeStore{stories: testStories()}
			rec := get(t, newTest(t, st), "/api/v1/stories"+c.query)
			if rec.Code != 200 {
				t.Fatalf("status %d", rec.Code)
			}
			ids := apiIDs(decode[apiStoryList](t, rec))
			slices.Sort(ids)
			if !slices.Equal(ids, c.ids) {
				t.Errorf("ids %v, want %v", ids, c.ids)
			}
			if got := testNow.Sub(st.lastQ.Since); got != c.window {
				t.Errorf("window %s, want %s", got, c.window)
			}
			if !slices.Equal(st.lastQ.Sources, c.sources) {
				t.Errorf("sources %v, want %v", st.lastQ.Sources, c.sources)
			}
		})
	}
}

func TestAPIOrderMatchesWeb(t *testing.T) {
	s := newTest(t, &fakeStore{stories: testStories()})
	for _, view := range []string{viewHot, viewRising, viewNew, viewTop} {
		// Reverse id order, which no real sorter gives for these stories.
		s.sorters[view] = func(st []model.Story, _ time.Time) {
			slices.SortFunc(st, func(a, b model.Story) int { return int(b.ID - a.ID) })
		}
		rec := get(t, s, "/api/v1/stories?view="+view)
		if ids := apiIDs(decode[apiStoryList](t, rec)); !slices.Equal(ids, []int64{3, 1}) {
			t.Errorf("%s: %v", view, ids)
		}
	}
}

// A story also seen on Feber must not count as cross-posted or show it.
func TestAPIFeberDoesNotCount(t *testing.T) {
	st := testStories()[2]
	st.Sightings = append(st.Sightings, sg("feber", 1, model.Unknown, model.Unknown, "https://feber.se/x/9"))
	s := newTest(t, &fakeStore{stories: []model.Story{st}})
	if l := decode[apiStoryList](t, get(t, s, "/api/v1/stories?show=multi")); len(l.Stories) != 0 {
		t.Errorf("counted as cross-posted: %+v", l)
	}
	for _, p := range []string{"/api/v1/stories", "/api/v1/stories/3", "/api/v1/search?q=ask"} {
		body := get(t, s, p).Body.String()
		mustContain(t, body, "Ask Tildes")
		if strings.Contains(body, "feber") {
			t.Errorf("%s: %s", p, body)
		}
	}
}

func TestAPIIgnoresCookies(t *testing.T) {
	st := &fakeStore{stories: testStories()}
	rec := get(t, newTest(t, st), "/api/v1/stories?hide=hn",
		withCookie(&http.Cookie{Name: hideCookie, Value: "tildes"}),
		withCookie(&http.Cookie{Name: prefsCookie, Value: "show=multi"}))
	if !slices.Equal(st.lastQ.Sources, []string{"lobsters", "tildes"}) {
		t.Errorf("sources %v", st.lastQ.Sources)
	}
	if len(rec.Result().Cookies()) != 0 {
		t.Errorf("set cookies %v", rec.Result().Cookies())
	}

	get(t, newTest(t, st), "/api/v1/stories", withCookie(&http.Cookie{Name: hideCookie, Value: "tildes"}))
	if !slices.Contains(st.lastQ.Sources, "tildes") {
		t.Errorf("hide cookie applied: %v", st.lastQ.Sources)
	}
}

func TestAPISearch(t *testing.T) {
	st := &fakeStore{stories: testStories()}
	s := newTest(t, st)
	if got := get(t, s, "/api/v1/search?q=+").Body.String(); got != `{"stories":[]}` || st.searchCalls != 0 {
		t.Errorf("empty query: %s, %d store calls", got, st.searchCalls)
	}
	l := decode[apiStoryList](t, get(t, s, "/api/v1/search?q=++rust+++2.0"))
	if st.lastSearch.Text != "rust 2.0" || !slices.Equal(apiIDs(l), []int64{1}) {
		t.Errorf("query %q, ids %v", st.lastSearch.Text, apiIDs(l))
	}
	if l := decode[apiStoryList](t, get(t, s, "/api/v1/search?q=svensk")); len(l.Stories) != 0 {
		t.Errorf("feber story found: %+v", l)
	}
}

func TestAPIStoryDetail(t *testing.T) {
	stories := testStories()
	stories[0].Sightings[0].ID, stories[0].Sightings[1].ID = 10, 11
	// The store's order differs from the configured one.
	slices.Reverse(stories[0].Sightings)
	var long []model.Point
	for i := range 500 {
		long = append(long, model.Point{At: testNow.Add(time.Duration(i-499) * time.Minute), Score: i, Comments: model.Unknown, Rank: 1})
	}
	st := &fakeStore{stories: stories, history: map[int64][]model.Point{
		10: long,
		11: {{At: testNow, Score: 40, Comments: 12, Rank: 2}},
	}}
	d := decode[apiStoryDetail](t, get(t, newTest(t, st), "/api/v1/stories/1"))
	if d.ID != 1 || d.Key != "https://example.com/rust" || len(d.Sightings) != 2 {
		t.Fatalf("%+v", d)
	}
	hn, lob := d.Sightings[0], d.Sightings[1]
	if hn.Source != "hn" || len(hn.History) != sparkMax || *hn.History[0].Points != 0 ||
		*hn.History[sparkMax-1].Points != 499 || hn.History[0].Comments != nil {
		t.Errorf("hn: %s, %d points", hn.Source, len(hn.History))
	}
	if lob.Source != "lobsters" || len(lob.History) != 1 || *lob.History[0].Comments != 12 || !lob.History[0].At.Equal(testNow) {
		t.Errorf("lobsters: %+v", lob)
	}
}

func TestAPIErrors(t *testing.T) {
	s := newTest(t, &fakeStore{stories: testStories()})
	cases := []struct {
		path string
		code int
	}{
		{"/api/v1/stories?view=feed", 400},
		{"/api/v1/stories?t=1y", 400},
		{"/api/v1/stories?show=x", 400},
		{"/api/v1/search?q=rust&show=x", 400},
		{"/api/v1/stories/abc", 404},
		{"/api/v1/stories/0", 404},
		{"/api/v1/stories/99", 404},
		{"/api/v1/stories/2", 404}, // only on Feber
	}
	for _, c := range cases {
		rec := get(t, s, c.path)
		if e := decode[apiError](t, rec); rec.Code != c.code || e.Error == "" {
			t.Errorf("%s: %d %q", c.path, rec.Code, e.Error)
		}
	}

	rec := get(t, newTest(t, &fakeStore{err: errors.New("secret detail")}), "/api/v1/stories")
	if e := decode[apiError](t, rec); rec.Code != 500 || strings.Contains(e.Error, "secret") {
		t.Errorf("store error: %d %q", rec.Code, e.Error)
	}
}

func TestAPICacheAndETag(t *testing.T) {
	st := &fakeStore{stories: testStories()}
	s := newTest(t, st)
	etag := get(t, s, "/api/v1/stories").Header().Get("ETag")
	rec := get(t, s, "/api/v1/stories", func(r *http.Request) { r.Header.Set("If-None-Match", etag) })
	if etag == "" || rec.Code != http.StatusNotModified || st.calls != 1 {
		t.Errorf("etag %q, status %d, %d store calls", etag, rec.Code, st.calls)
	}
	s.Invalidate()
	get(t, s, "/api/v1/stories")
	if st.calls != 2 {
		t.Errorf("%d store calls after Invalidate", st.calls)
	}
}
