package web

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/klppl/torget/internal/model"
)

var testNow = time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)

type fakeStore struct {
	mu       sync.Mutex
	stories  []model.Story
	statuses []model.SourceStatus
	err      error
	pingErr  error
	lastQ    model.StoryQuery
	calls    int

	history     map[int64][]model.Point // returned by Story
	lastSearch  model.SearchQuery
	searchCalls int
	storyCalls  int
}

func (f *fakeStore) Stories(_ context.Context, q model.StoryQuery) ([]model.Story, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastQ, f.calls = q, f.calls+1
	if f.err != nil {
		return nil, f.err
	}
	var out []model.Story
	for _, s := range f.stories {
		if len(q.Sources) > 0 && !slices.ContainsFunc(s.Sightings, func(sg model.Sighting) bool {
			return slices.Contains(q.Sources, sg.Source)
		}) {
			continue
		}
		// Deep-copy sightings so the server cannot alias our data.
		s.Sightings = slices.Clone(s.Sightings)
		out = append(out, s)
	}
	return out, nil
}

func (f *fakeStore) Story(_ context.Context, id int64) (model.Story, map[int64][]model.Point, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.storyCalls++
	if f.err != nil {
		return model.Story{}, nil, f.err
	}
	for _, st := range f.stories {
		if st.ID == id {
			st.Sightings = slices.Clone(st.Sightings)
			return st, f.history, nil
		}
	}
	return model.Story{}, nil, model.ErrNotFound
}

func (f *fakeStore) Search(_ context.Context, q model.SearchQuery) ([]model.Story, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastSearch, f.searchCalls = q, f.searchCalls+1
	if f.err != nil {
		return nil, f.err
	}
	var out []model.Story
	for _, s := range f.stories {
		if !strings.Contains(strings.ToLower(s.Title), strings.ToLower(q.Text)) {
			continue
		}
		if len(q.Sources) > 0 && !slices.ContainsFunc(s.Sightings, func(sg model.Sighting) bool {
			return slices.Contains(q.Sources, sg.Source)
		}) {
			continue
		}
		s.Sightings = slices.Clone(s.Sightings)
		out = append(out, s)
	}
	return out, nil
}

func (f *fakeStore) Statuses(context.Context) ([]model.SourceStatus, error) { return f.statuses, nil }
func (f *fakeStore) Ping(context.Context) error                             { return f.pingErr }

func sg(src string, rank, score, comments int, disc string) model.Sighting {
	return model.Sighting{
		Source: src, ExternalID: disc, DiscussionURL: disc, Score: score, Comments: comments,
		Rank: rank, ListSize: 30, OnFrontPage: true,
		FirstSeen: testNow.Add(-2 * time.Hour), LastSeen: testNow.Add(-10 * time.Minute),
	}
}

func testStories() []model.Story {
	return []model.Story{
		{
			ID: 1, Key: "https://example.com/rust", URL: "https://example.com/rust", Title: "Rust 2.0 released",
			Domain: "example.com", PostedAt: testNow.Add(-3 * time.Hour), FirstSeen: testNow.Add(-3 * time.Hour),
			Sightings: []model.Sighting{
				sg("hn", 1, 512, 230, "https://news.ycombinator.com/item?id=1"),
				sg("lobsters", 2, 40, 12, "https://lobste.rs/s/abc"),
			},
		},
		{
			ID: 2, Key: "https://feber.se/x/1", URL: "https://feber.se/x/1", Title: "Svensk nyhet",
			Domain: "feber.se", PostedAt: testNow.Add(-30 * time.Minute), FirstSeen: testNow.Add(-30 * time.Minute),
			Sightings: []model.Sighting{sg("feber", 5, model.Unknown, model.Unknown, "https://feber.se/x/1")},
		},
		{
			ID: 3, Key: "https://tildes.net/~tech/abc", URL: "", Title: "Ask Tildes: favourite editor?",
			SelfPost: true, PostedAt: testNow.Add(-26 * time.Hour), FirstSeen: testNow.Add(-26 * time.Hour),
			Sightings: []model.Sighting{sg("tildes", 3, 20, 44, "https://tildes.net/~tech/abc")},
		},
	}
}

var testSources = []SourceInfo{
	{Name: "hn", Label: "Hacker News", Short: "HN"},
	{Name: "lobsters", Label: "Lobsters", Short: "L"},
	{Name: "tildes", Label: "Tildes", Short: "T"},
	{Name: "feber", Label: "Feber", Short: "F"},
}

func newTest(t *testing.T, st *fakeStore) *Server {
	t.Helper()
	s, err := New(st, Options{
		Sources: testSources,
		Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now:     func() time.Time { return testNow },
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func get(t *testing.T, s *Server, target string, mod ...func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("GET", target, nil)
	for _, m := range mod {
		m(req)
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

func withCookie(c *http.Cookie) func(*http.Request) {
	return func(r *http.Request) { r.AddCookie(c) }
}

func cookieFrom(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == hideCookie {
			return c
		}
	}
	return nil
}

func mustContain(t *testing.T, body string, subs ...string) {
	t.Helper()
	for _, s := range subs {
		if !strings.Contains(body, s) {
			t.Errorf("body missing %q", s)
		}
	}
}

func TestHotPage(t *testing.T) {
	st := &fakeStore{stories: testStories()}
	rec := get(t, newTest(t, st), "/")
	if rec.Code != 200 {
		t.Fatalf("status %d", rec.Code)
	}
	body := rec.Body.String()
	mustContain(t, body,
		`<html lang="en" class="density-compact cols-1 layout-rows theme-auto font-sans badges-full numbers-off show-all">`,
		`<a class="t" href="https://example.com/rust" rel="noopener">Rust 2.0 released</a>`,
		`<span class="d">example.com</span>`,
		`href="https://news.ycombinator.com/item?id=1"`,
		`>HN <span>512p · 230c</span></a>`,
		`>L <span>40p · 12c</span></a>`,
		`class="b src-hn"`,
		`<li class="multi">`,
		`×2`,
		`<time datetime="2026-12-12T09:00:00Z" title="2026-12-12 09:00 UTC">3h</time>`,
		`>1d</time>`,
	)
	// Unknown numbers are omitted: Feber shows only its label.
	mustContain(t, body, `title="Feber #5">F</a>`)
	// Self-post: title links to the discussion, no domain.
	mustContain(t, body, `<a class="t" href="https://tildes.net/~tech/abc" rel="noopener">Ask Tildes: favourite editor?</a></span>
<span class="m">`)
	// Hot order: the two-source story first.
	if strings.Index(body, "Rust 2.0") > strings.Index(body, "Svensk nyhet") {
		t.Error("multi-source story should rank first")
	}
	h := rec.Header()
	if h.Get("Content-Security-Policy") != "default-src 'self'; style-src 'self'; img-src 'self' data:" ||
		h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Referrer-Policy") != "no-referrer" ||
		h.Get("Cache-Control") != "no-cache" || h.Get("ETag") == "" {
		t.Errorf("headers: %v", h)
	}
	if got := st.lastQ; !got.Since.Equal(testNow.Add(-48*time.Hour)) || len(got.Sources) != 4 {
		t.Errorf("query: %+v", got)
	}
}

func TestNewOrder(t *testing.T) {
	rec := get(t, newTest(t, &fakeStore{stories: testStories()}), "/new")
	body := rec.Body.String()
	a, b, c := strings.Index(body, "Svensk nyhet"), strings.Index(body, "Rust 2.0"), strings.Index(body, "Ask Tildes")
	if !(a >= 0 && a < b && b < c) {
		t.Fatalf("new order wrong: %d %d %d", a, b, c)
	}
	mustContain(t, body, `<a href="/new" aria-current="page">New</a>`, `action="/new"`)
}

func TestFilterQueryCookie(t *testing.T) {
	st := &fakeStore{stories: testStories()}
	s := newTest(t, st)

	rec := get(t, s, "/?hide=&hide=feber,bogus")
	body := rec.Body.String()
	if strings.Contains(body, "Svensk nyhet") {
		t.Error("feber story still shown")
	}
	if slices.Contains(st.lastQ.Sources, "feber") || len(st.lastQ.Sources) != 3 {
		t.Errorf("store sources: %v", st.lastQ.Sources)
	}
	mustContain(t, body, `value="feber" checked`, `href="/feed.xml?hide=feber"`)
	c := cookieFrom(t, rec)
	if c == nil || c.Value != "feber" || c.Path != "/" || c.SameSite != http.SameSiteLaxMode || c.MaxAge < 300*24*3600 {
		t.Fatalf("cookie: %+v", c)
	}

	// Cookie applies without the query parameter, and is not re-set.
	rec = get(t, s, "/new", withCookie(&http.Cookie{Name: hideCookie, Value: "feber,lobsters"}))
	body = rec.Body.String()
	if strings.Contains(body, "Svensk nyhet") || strings.Contains(body, "lobste.rs") {
		t.Error("cookie filter not applied")
	}
	if !strings.Contains(body, "Rust 2.0") {
		t.Error("story with a remaining visible source was dropped")
	}
	if cookieFrom(t, rec) != nil {
		t.Error("cookie re-set without query")
	}

	// ?hide= clears, overriding the cookie.
	rec = get(t, s, "/?hide=", withCookie(&http.Cookie{Name: hideCookie, Value: "feber"}))
	mustContain(t, rec.Body.String(), "Svensk nyhet")
	if c := cookieFrom(t, rec); c == nil || c.MaxAge >= 0 {
		t.Errorf("cookie not cleared: %+v", c)
	}

	// Hiding everything does not ask the store for "all sources".
	calls := st.calls
	rec = get(t, s, "/?hide=hn,lobsters,tildes,feber")
	mustContain(t, rec.Body.String(), "All sources are hidden")
	if st.calls != calls {
		t.Error("store queried with every source hidden")
	}
}

func TestCookieRoundTrip(t *testing.T) {
	s := newTest(t, &fakeStore{stories: testStories()})
	c := cookieFrom(t, get(t, s, "/?hide=lobsters,feber"))
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Cookie", c.String()[:strings.Index(c.String(), ";")])
	hidden, _ := s.hiddenSet(req)
	if !slices.Equal(hidden, []string{"feber", "lobsters"}) {
		t.Fatalf("round trip: %v (cookie %q)", hidden, c.String())
	}
}

func TestCacheETagInvalidate(t *testing.T) {
	st := &fakeStore{stories: testStories()}
	s := newTest(t, st)
	r1 := get(t, s, "/")
	r2 := get(t, s, "/")
	if r1.Body.String() != r2.Body.String() || st.calls != 1 {
		t.Fatalf("not cached: calls=%d", st.calls)
	}
	etag := r1.Header().Get("ETag")
	r3 := get(t, s, "/", func(r *http.Request) { r.Header.Set("If-None-Match", etag) })
	if r3.Code != http.StatusNotModified || r3.Body.Len() != 0 {
		t.Fatalf("want 304, got %d", r3.Code)
	}

	st.mu.Lock()
	st.stories[1].Title = "Changed title"
	st.mu.Unlock()
	if strings.Contains(get(t, s, "/").Body.String(), "Changed title") {
		t.Fatal("served fresh data before Invalidate")
	}
	s.Invalidate()
	r4 := get(t, s, "/", func(r *http.Request) { r.Header.Set("If-None-Match", etag) })
	if r4.Code != 200 || !strings.Contains(r4.Body.String(), "Changed title") || r4.Header().Get("ETag") == etag {
		t.Fatalf("after Invalidate: %d etag %s", r4.Code, r4.Header().Get("ETag"))
	}
}

func TestCacheBounded(t *testing.T) {
	c := newPageCache()
	for i := range cacheMax * 3 {
		c.put(string(rune('a'+i)), &cacheEntry{}, c.generation(), testNow)
		if len(c.entries) > cacheMax {
			t.Fatalf("cache grew to %d", len(c.entries))
		}
	}
	gen := c.generation()
	c.invalidate()
	c.put("x", &cacheEntry{}, gen, testNow)
	if _, ok := c.get("x", testNow); ok {
		t.Error("stale render stored after invalidate")
	}
}

func TestEmptyAndError(t *testing.T) {
	rec := get(t, newTest(t, &fakeStore{}), "/")
	mustContain(t, rec.Body.String(), "Nothing fetched yet.")

	rec = get(t, newTest(t, &fakeStore{err: errors.New("disk on fire")}), "/")
	if rec.Code != 500 || strings.Contains(rec.Body.String(), "disk on fire") {
		t.Fatalf("error path: %d %q", rec.Code, rec.Body.String())
	}
}

func TestEscaping(t *testing.T) {
	st := &fakeStore{stories: []model.Story{{
		Key: "https://evil.example/", URL: "javascript:alert(1)", Title: `<script>alert("x")</script>`,
		Domain: "evil.example", PostedAt: testNow,
		Sightings: []model.Sighting{sg("hn", 1, 1, 1, "https://news.ycombinator.com/item?id=9")},
	}}}
	body := get(t, newTest(t, st), "/").Body.String()
	if strings.Contains(body, "<script>") || strings.Contains(body, "javascript:") {
		t.Fatal("unescaped hostile content")
	}
	mustContain(t, body, "&lt;script&gt;")
}

func TestFeed(t *testing.T) {
	s := newTest(t, &fakeStore{stories: testStories()})
	rec := get(t, s, "/feed.xml?hide=tildes")
	if ct := rec.Header().Get("Content-Type"); ct != "application/atom+xml; charset=utf-8" {
		t.Fatalf("content type %q", ct)
	}
	if cookieFrom(t, rec) != nil {
		t.Error("feed set the filter cookie")
	}
	var f struct {
		XMLName xml.Name
		Entries []struct {
			Title   string `xml:"title"`
			ID      string `xml:"id"`
			Updated string `xml:"updated"`
			Link    struct {
				Href string `xml:"href,attr"`
			} `xml:"link"`
			Content string `xml:"content"`
		} `xml:"entry"`
	}
	if err := xml.Unmarshal(rec.Body.Bytes(), &f); err != nil {
		t.Fatal(err)
	}
	if f.XMLName.Space != atomNS || f.XMLName.Local != "feed" {
		t.Fatalf("root %v", f.XMLName)
	}
	if len(f.Entries) != 2 {
		t.Fatalf("entries: %d", len(f.Entries))
	}
	e := f.Entries[0]
	if e.ID != "https://example.com/rust" || e.Link.Href != "https://example.com/rust" ||
		e.Updated != "2026-12-12T11:50:00Z" || !strings.Contains(e.Content, `<a href="https://lobste.rs/s/abc">Lobsters</a>: 40 points, 12 comments`) {
		t.Fatalf("entry: %+v", e)
	}
}

func TestHealthz(t *testing.T) {
	st := &fakeStore{statuses: []model.SourceStatus{
		{Source: "hn", LastSuccess: testNow, Failures: 0},
		{Source: "feber", Failures: 3, LastError: "timeout"},
	}}
	s := newTest(t, st)
	rec := get(t, s, "/healthz")
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status %d", rec.Code)
	}
	var rep map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	srcs := rep["sources"].([]any)
	if rep["status"] != "ok" || rep["db"] != "ok" || len(srcs) != 2 {
		t.Fatalf("report %v", rep)
	}
	feber := srcs[1].(map[string]any)
	if feber["last_success"] != nil || feber["failures"] != 3.0 || feber["last_error"] != "timeout" {
		t.Fatalf("feber %v", feber)
	}

	st.pingErr = errors.New("db gone")
	rec = get(t, s, "/healthz")
	if rec.Code != 503 || !strings.Contains(rec.Body.String(), `"status":"error"`) {
		t.Fatalf("ping failure: %d %s", rec.Code, rec.Body.String())
	}
}

func TestStatic(t *testing.T) {
	s := newTest(t, &fakeStore{})
	body := get(t, s, "/").Body.String()
	css := s.staticURL("style.css")
	mustContain(t, body, `href="`+css+`"`)
	rec := get(t, s, css)
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/css") ||
		!strings.Contains(rec.Header().Get("Cache-Control"), "max-age=31536000") {
		t.Fatalf("css: %d %v", rec.Code, rec.Header())
	}
	if rec := get(t, s, s.staticURL("favicon.svg")); rec.Code != 200 || rec.Header().Get("Content-Type") != "image/svg+xml" {
		t.Fatalf("favicon: %d", rec.Code)
	}
	if rec := get(t, s, "/static/old/style.css"); rec.Code != 404 {
		t.Fatalf("stale version: %d", rec.Code)
	}
	if rec := get(t, s, "/nope"); rec.Code != 404 {
		t.Fatalf("unknown path: %d", rec.Code)
	}
}

func TestCSSClass(t *testing.T) {
	for in, want := range map[string]string{"hn": "src-hn", "Tilde News": "src-tilde-news", `x"><`: "src-x---"} {
		if got := cssClass(in); got != want {
			t.Errorf("cssClass(%q) = %q, want %q", in, got, want)
		}
	}
}

func BenchmarkHotUncached(b *testing.B) {
	var stories []model.Story
	for i := range 200 {
		st := testStories()[i%3]
		st.ID = int64(i)
		stories = append(stories, st)
	}
	s, _ := New(&fakeStore{stories: stories}, Options{Sources: testSources, Now: func() time.Time { return testNow }})
	h := s.Handler()
	b.ReportAllocs()
	for b.Loop() {
		s.Invalidate()
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
	}
}
