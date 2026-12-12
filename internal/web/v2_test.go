package web

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/klppl/torget/internal/canon"
	"github.com/klppl/torget/internal/model"
)

// clock is a settable time source for tests that move time.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = t
}

func newTestOpts(t *testing.T, st *fakeStore, opts Options) *Server {
	t.Helper()
	opts.Sources = testSources
	opts.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	if opts.Now == nil {
		opts.Now = func() time.Time { return testNow }
	}
	s, err := New(st, opts)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func visitCookieFrom(rec interface{ Result() *http.Response }) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == visitCookie {
			return c
		}
	}
	return nil
}

func TestRoutesRender(t *testing.T) {
	s := newTest(t, &fakeStore{stories: testStories()})
	for path, want := range map[string]string{
		"/":           `<a href="/" aria-current="page">Hot</a>`,
		"/rising":     `<a href="/rising" aria-current="page">Rising</a>`,
		"/new":        `<a href="/new" aria-current="page">New</a>`,
		"/top":        `<a href="/top" aria-current="page">Top</a>`,
		"/search":     `<input type="search" name="q" value=""`,
		"/search?q=x": `value="x"`,
		"/s/1":        `<h2><a class="t" href="https://example.com/rust" rel="noopener">Rust 2.0 released</a></h2>`,
	} {
		rec := get(t, s, path)
		if rec.Code != 200 {
			t.Errorf("%s: status %d", path, rec.Code)
			continue
		}
		body := rec.Body.String()
		mustContain(t, body, want, `<form class="search" method="get" action="/search" role="search">`)
		if rec.Header().Get("Content-Security-Policy") != csp || rec.Header().Get("Cache-Control") != "no-cache" {
			t.Errorf("%s: headers %v", path, rec.Header())
		}
		if strings.Contains(body, "<script") || strings.Contains(body, " style=") {
			t.Errorf("%s: script or inline style in page", path)
		}
	}
}

func TestWindowParam(t *testing.T) {
	cases := []struct {
		path string
		want time.Duration
		chip string // active chip label
	}{
		{"/", 48 * time.Hour, "48h"},
		{"/?t=24h", 24 * time.Hour, "24h"},
		{"/?t=7d", 7 * 24 * time.Hour, "7d"},
		{"/?t=bogus", 48 * time.Hour, "48h"},
		{"/?t=", 48 * time.Hour, "48h"},
		{"/rising?t=1y", 48 * time.Hour, "48h"},
		{"/new?t=24h", 24 * time.Hour, "24h"},
		{"/top", 24 * time.Hour, "24h"},
		{"/top?t=48h", 48 * time.Hour, "48h"},
		{"/top?t=nope", 24 * time.Hour, "24h"},
		{"/feed.xml?t=7d", 7 * 24 * time.Hour, ""},
		{"/feed.xml?t=zzz", 48 * time.Hour, ""},
	}
	for _, c := range cases {
		st := &fakeStore{stories: testStories()}
		body := get(t, newTest(t, st), c.path).Body.String()
		if got := testNow.Sub(st.lastQ.Since); got != c.want {
			t.Errorf("%s: window %s, want %s", c.path, got, c.want)
		}
		if c.chip != "" && !strings.Contains(body, `aria-current="true">`+c.chip+`</a>`) {
			t.Errorf("%s: chip %s not active", c.path, c.chip)
		}
	}
	// Chips link to the same view, the default without ?t=.
	body := get(t, newTest(t, &fakeStore{}), "/top?t=7d").Body.String()
	mustContain(t, body, `<a href="/top">24h</a>`, `<a href="/top?t=48h">48h</a>`, `<a href="/top?t=7d" aria-current="true">7d</a>`,
		`<input type="hidden" name="t" value="7d">`)
}

func TestSortersApplied(t *testing.T) {
	stories := testStories()
	stories[0].Sightings[0].Gain = 1
	stories[1].Sightings[0].Gain = 30
	stories[2].Sightings[0].Gain = 5
	byGain := func(st []model.Story, _ time.Time) {
		slices.SortStableFunc(st, func(a, b model.Story) int {
			ga, gb := a.Sightings[0].Gain, b.Sightings[0].Gain
			switch {
			case ga > gb:
				return -1
			case ga < gb:
				return 1
			}
			return 0
		})
	}
	for _, view := range []string{viewRising, viewTop} {
		s := newTest(t, &fakeStore{stories: testStories()})
		var called []string
		for v, f := range s.sorters {
			s.sorters[v] = func(st []model.Story, now time.Time) { called = append(called, v); f(st, now) }
		}
		s.sorters[view] = func(st []model.Story, now time.Time) { called = append(called, view); byGain(st, now) }
		s.store.(*fakeStore).stories = stories
		body := get(t, s, viewPaths[view]).Body.String()
		if !slices.Equal(called, []string{view}) {
			t.Errorf("%s: sorters called %v", view, called)
		}
		a, b, c := strings.Index(body, "Svensk nyhet"), strings.Index(body, "Ask Tildes"), strings.Index(body, "Rust 2.0")
		if !(a >= 0 && a < b && b < c) {
			t.Errorf("%s: order not applied: %d %d %d", view, a, b, c)
		}
	}
}

func TestViewLimits(t *testing.T) {
	var stories []model.Story
	for i := range 150 {
		st := testStories()[1]
		st.ID = int64(i + 1)
		stories = append(stories, st)
	}
	s := newTest(t, &fakeStore{stories: stories})
	for path, want := range map[string]int{"/": hotLimit, "/rising": risingLimit, "/top": topLimit, "/new": newLimit} {
		if got := strings.Count(get(t, s, path).Body.String(), `<a class="t"`); got != want {
			t.Errorf("%s: %d rows, want %d", path, got, want)
		}
	}
}

func TestStoryPage(t *testing.T) {
	stories := testStories()
	stories[0].Sightings[0].ID = 11
	stories[0].Sightings[0].Gain = 12.5
	stories[0].Sightings[1].ID = 12
	st := &fakeStore{stories: stories, history: map[int64][]model.Point{
		11: {
			{At: testNow.Add(-2 * time.Hour), Score: 10, Rank: 9},
			{At: testNow.Add(-time.Hour), Score: 200, Rank: 3},
			{At: testNow, Score: 512, Rank: 1},
		},
		12: {{At: testNow, Score: 40, Rank: 2}},
	}}
	s := newTest(t, st)
	rec := get(t, s, "/s/1")
	if rec.Code != 200 {
		t.Fatalf("status %d", rec.Code)
	}
	body := rec.Body.String()
	mustContain(t, body,
		`<title>Torget · Rust 2.0 released</title>`,
		`<span class="d">example.com</span>`,
		`<p class="key" title="Story key (used to merge sightings)">https://example.com/rust</p>`,
		`<section class="sg src-hn">`,
		`<a href="https://news.ycombinator.com/item?id=1" rel="noopener">Hacker News</a>`,
		`<section class="sg src-lobsters">`,
		`<dt>Rank</dt><dd>#1 of 30</dd>`,
		`<dt>Points</dt><dd>512</dd>`,
		`<dt>Gain</dt><dd>&#43;12.5/h</dd>`,
		`on front page`,
		`<a href="/">← Back</a>`,
		`first seen <time datetime="2026-12-12T09:00:00Z"`,
	)
	if n := strings.Count(body, "<polyline"); n != 2 { // HN score and rank; Lobsters has one point only
		t.Fatalf("%d sparklines", n)
	}
	i := strings.Index(body, `<polyline points="`) + len(`<polyline points="`)
	pts := strings.Fields(body[i : i+strings.Index(body[i:], `"`)])
	if len(pts) != 3 {
		t.Fatalf("polyline points %v", pts)
	}
	// Lobsters has no Gain: the line is omitted.
	lob := body[strings.Index(body, `<section class="sg src-lobsters">`):]
	if strings.Contains(lob, "Gain") || strings.Contains(lob, "<polyline") {
		t.Error("lobsters section shows gain or a one-point sparkline")
	}

	// Cached, and invalidated with everything else.
	get(t, s, "/s/1")
	if st.storyCalls != 1 {
		t.Errorf("story not cached: %d calls", st.storyCalls)
	}
	s.Invalidate()
	get(t, s, "/s/1")
	if st.storyCalls != 2 {
		t.Errorf("story not invalidated: %d calls", st.storyCalls)
	}

	// Self-post.
	mustContain(t, get(t, s, "/s/3").Body.String(), "self-post", `href="https://tildes.net/~tech/abc"`)

	for _, p := range []string{"/s/999", "/s/abc", "/s/0", "/s/-1", "/s/1.5", "/s/99999999999999999999"} {
		rec := get(t, s, p)
		if rec.Code != 404 || !strings.Contains(rec.Body.String(), "No such story") {
			t.Errorf("%s: %d", p, rec.Code)
		}
	}

	rec = get(t, newTest(t, &fakeStore{err: errors.New("disk on fire")}), "/s/1")
	if rec.Code != 500 || strings.Contains(rec.Body.String(), "disk on fire") {
		t.Errorf("store error: %d", rec.Code)
	}
}

func TestRowLinksToStory(t *testing.T) {
	body := get(t, newTest(t, &fakeStore{stories: testStories()}), "/").Body.String()
	mustContain(t, body,
		`<a class="age" href="/s/1" title="Details"><time datetime="2026-12-12T09:00:00Z" title="2026-12-12 09:00 UTC">3h</time></a>`,
		`href="/s/2"`, `href="/s/3"`)
}

func TestSparkline(t *testing.T) {
	score := func(p model.Point) (float64, bool) { return float64(p.Score), p.Score >= 0 }
	if got := sparkline(nil, score); got != "" {
		t.Errorf("empty: %q", got)
	}
	one := []model.Point{{At: testNow, Score: 3}, {At: testNow, Score: model.Unknown}}
	if got := sparkline(one, score); got != "" {
		t.Errorf("one valid point: %q", got)
	}
	flat := []model.Point{{At: testNow, Score: 5}, {At: testNow.Add(time.Hour), Score: 5}}
	if got := sparkline(flat, score); got != "1.5,12.0 118.5,12.0" {
		t.Errorf("flat: %q", got)
	}
	up := []model.Point{{At: testNow, Score: 0}, {At: testNow.Add(time.Hour), Score: 10}}
	if got := sparkline(up, score); got != "1.5,22.5 118.5,1.5" {
		t.Errorf("rising: %q", got)
	}
	var many []model.Point
	for i := range 1000 {
		many = append(many, model.Point{At: testNow.Add(time.Duration(i) * time.Minute), Score: i})
	}
	got := strings.Fields(sparkline(many, score))
	if len(got) != sparkMax || got[0] != "1.5,22.5" || got[len(got)-1] != "118.5,1.5" {
		t.Errorf("thinned: %d points, %s … %s", len(got), got[0], got[len(got)-1])
	}
}

func TestVisitMark(t *testing.T) {
	clk := &clock{t: testNow.Add(-2 * time.Hour)}
	st := &fakeStore{stories: testStories()}
	s := newTestOpts(t, st, Options{Now: clk.now})

	// First visit: no mark, nothing highlighted, last set.
	rec := get(t, s, "/")
	c := visitCookieFrom(rec)
	t0 := clk.now().Unix()
	if c == nil || c.Value != fmt.Sprintf("0.%d", t0) || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode ||
		c.Path != "/" || c.MaxAge < 300*24*3600 || c.Secure {
		t.Fatalf("first cookie: %+v", c)
	}
	if b := rec.Body.String(); strings.Contains(b, `class="new"`) || strings.Contains(b, "new since") {
		t.Error("first visit highlights stories")
	}

	// Within 30 minutes: same session, still no mark.
	clk.set(clk.now().Add(10 * time.Minute))
	t1 := clk.now().Unix()
	rec = get(t, s, "/new", withCookie(c))
	if c = visitCookieFrom(rec); c == nil || c.Value != fmt.Sprintf("0.%d", t1) {
		t.Fatalf("second cookie: %+v", c)
	}

	// After a 30+ minute gap the mark moves to the previous last.
	clk.set(testNow)
	rec = get(t, s, "/", withCookie(c), func(r *http.Request) { r.Header.Set("X-Forwarded-Proto", "https") })
	c = visitCookieFrom(rec)
	if c == nil || c.Value != fmt.Sprintf("%d.%d", t1, testNow.Unix()) || !c.Secure {
		t.Fatalf("third cookie: %+v", c)
	}
	body := rec.Body.String()
	// Feber story first seen 30m ago, after the 10:10 mark; the others before.
	mustContain(t, body,
		`<li class="new"><div class="c"><span class="h"><a class="t" href="https://feber.se/x/1" rel="noopener">Svensk nyhet</a> <span class="nw" title="New since your last visit"></span>`,
		`1 new since <time datetime="2026-12-12T10:10:00Z">10:10 UTC</time>`,
		`<a href="/visit/reset?r=%2F">Mark all read</a>`,
		`<li class="multi">`,
	)
	if strings.Count(body, `class="nw"`) != 1 {
		t.Error("wrong number of new markers")
	}

	// Within the session the mark stays.
	clk.set(testNow.Add(5 * time.Minute))
	c2 := visitCookieFrom(get(t, s, "/", withCookie(c)))
	if c2 == nil || !strings.HasPrefix(c2.Value, fmt.Sprintf("%d.", t1)) {
		t.Fatalf("mark not kept: %+v", c2)
	}

	// Story pages and the feed do not touch the cookie.
	if visitCookieFrom(get(t, s, "/s/1", withCookie(c))) != nil || visitCookieFrom(get(t, s, "/feed.xml", withCookie(c))) != nil {
		t.Error("non-list page set the visit cookie")
	}

	// Garbage cookies count as a first visit.
	for _, v := range []string{"", "x", "1.2.3", "-5.10", "a.b", "5."} {
		rec := get(t, s, "/", withCookie(&http.Cookie{Name: visitCookie, Value: v}))
		if c := visitCookieFrom(rec); c == nil || !strings.HasPrefix(c.Value, "0.") {
			t.Errorf("cookie %q: %+v", v, c)
		}
	}
}

func TestVisitMarkOldDay(t *testing.T) {
	old := testNow.Add(-30 * time.Hour).Unix()
	st := &fakeStore{stories: testStories()}
	s := newTest(t, st)
	body := get(t, s, "/", withCookie(&http.Cookie{Name: visitCookie, Value: fmt.Sprintf("%d.%d", old, old)})).Body.String()
	mustContain(t, body, "3 new since", "Dec 11 06:00 UTC")
}

func TestVisitReset(t *testing.T) {
	s := newTest(t, &fakeStore{stories: testStories()})
	rec := get(t, s, "/visit/reset?r="+url.QueryEscape("/top?t=7d"))
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/top?t=7d" {
		t.Fatalf("redirect: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	now := testNow.Unix()
	if c := visitCookieFrom(rec); c == nil || c.Value != fmt.Sprintf("%d.%d", now, now) || !c.HttpOnly {
		t.Fatalf("cookie: %+v", c)
	}
	for _, r := range []string{"", "//evil.example/", "https://evil.example/", `/\evil.example`, "javascript:alert(1)", "evil", "/%0d%0aSet-Cookie:x", "///x"} {
		loc := get(t, s, "/visit/reset?r="+url.QueryEscape(r)).Header().Get("Location")
		if !strings.HasPrefix(loc, "/") || strings.HasPrefix(loc, "//") || strings.ContainsAny(loc, "\r\n\\") {
			t.Errorf("r=%q: unsafe redirect %q", r, loc)
		}
	}
}

func TestLocalPath(t *testing.T) {
	for in, want := range map[string]string{
		"/":                        "/",
		"/new":                     "/new",
		"/search?q=a+b":            "/search?q=a+b",
		"/s/12":                    "/s/12",
		"":                         "/",
		"//evil.example":           "/",
		"https://evil.example/x":   "/",
		`/\evil`:                   "/",
		"javascript:alert(1)":      "/",
		"/x\nLocation: //evil":     "/",
		"/top?t=7d#frag":           "/top?t=7d",
		"/a/../..//evil.example/x": "/a/../..//evil.example/x",
	} {
		if got := localPath(in).String(); got != want {
			t.Errorf("localPath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDisplayBackKeepsQuery(t *testing.T) {
	s := newTest(t, &fakeStore{stories: testStories()})
	rec := get(t, s, "/display?k=cols&v=2&r="+url.QueryEscape("/top?t=7d"))
	if loc := rec.Header().Get("Location"); loc != "/top?menu=1&t=7d" {
		t.Errorf("redirect %q", loc)
	}
	body := get(t, s, "/search?q=rust").Body.String()
	mustContain(t, body, `href="/display?k=cols&amp;r=%2Fsearch%3Fq%3Drust&amp;v=2"`)
}

func TestSearch(t *testing.T) {
	st := &fakeStore{stories: testStories()}
	s := newTest(t, st)

	// Empty query: form and a hint, no store call.
	for _, p := range []string{"/search", "/search?q=", "/search?q=+%09+"} {
		body := get(t, s, p).Body.String()
		mustContain(t, body, "Search story titles and domains.")
	}
	if st.searchCalls != 0 {
		t.Errorf("empty query hit the store %d times", st.searchCalls)
	}

	rec := get(t, s, "/search?q=++rust+++2.0+")
	body := rec.Body.String()
	if st.lastSearch.Text != "rust 2.0" || len(st.lastSearch.Sources) != 4 {
		t.Errorf("query: %+v", st.lastSearch)
	}
	mustContain(t, body,
		`<title>Torget · Search</title>`,
		`1 result for “rust 2.0”`,
		`value="rust 2.0"`,
		`>HN <span>512p · 230c</span></a>`,
		`href="/s/1"`,
		`<input type="hidden" name="q" value="rust 2.0">`,
	)
	if rec.Header().Get("Cache-Control") != "no-cache" {
		t.Error("cache-control")
	}

	// Sources filter reaches the store and the badges.
	body = get(t, s, "/search?q=e&hide=feber,lobsters").Body.String()
	if slices.Contains(st.lastSearch.Sources, "feber") || len(st.lastSearch.Sources) != 2 {
		t.Errorf("sources: %v", st.lastSearch.Sources)
	}
	if strings.Contains(body, "Svensk") || strings.Contains(body, "lobste.rs") {
		t.Error("hidden source in results")
	}
	mustContain(t, body, "2 results for")

	// No results.
	mustContain(t, get(t, s, "/search?q=zzzz").Body.String(), "0 results for “zzzz”", "Nothing matches.")

	// 200-character cap, in characters not bytes.
	get(t, s, "/search?q="+strings.Repeat("ä", 300))
	if n := len([]rune(st.lastSearch.Text)); n != searchMax {
		t.Errorf("query length %d", n)
	}

	// Hostile input is escaped everywhere it is echoed.
	body = get(t, s, "/search?q="+url.QueryEscape(`"><script>alert(1)</script>`)).Body.String()
	if strings.Contains(body, "<script>") || strings.Contains(body, `"><script`) {
		t.Error("query reflected unescaped")
	}
	mustContain(t, body, "&lt;script&gt;")

	// Store errors are 500 without details.
	rec = get(t, newTest(t, &fakeStore{err: errors.New("fts broke")}), "/search?q=x")
	if rec.Code != 500 || strings.Contains(rec.Body.String(), "fts broke") {
		t.Errorf("error: %d", rec.Code)
	}

	// Display prefs apply.
	body = get(t, s, "/search?q=e", withCookie(&http.Cookie{Name: prefsCookie, Value: "show=multi&cols=3"})).Body.String()
	mustContain(t, body, "cols-3", "Rust 2.0")
	if strings.Contains(body, "Ask Tildes") {
		t.Error("show=multi not applied to search")
	}
}

func TestLinksOnly(t *testing.T) {
	c := &http.Cookie{Name: prefsCookie, Value: "show=links"}
	body := get(t, newTest(t, &fakeStore{stories: testStories()}), "/", withCookie(c)).Body.String()
	mustContain(t, body, "Rust 2.0", "Svensk nyhet", "show-links", `title="hide self-posts and discussion-only items">Links only</a>`)
	if strings.Contains(body, "Ask Tildes") {
		t.Error("self-post shown with links only")
	}
	body = get(t, newTest(t, &fakeStore{stories: testStories()[2:]}), "/", withCookie(c)).Body.String()
	mustContain(t, body, "No link stories right now.")
}

func TestBaseURL(t *testing.T) {
	s := newTestOpts(t, &fakeStore{stories: testStories()}, Options{BaseURL: "https://torget.example/"})
	var f struct {
		ID    string `xml:"id"`
		Links []struct {
			Href string `xml:"href,attr"`
			Rel  string `xml:"rel,attr"`
		} `xml:"link"`
		Entries []struct {
			Links []struct {
				Href string `xml:"href,attr"`
				Rel  string `xml:"rel,attr"`
			} `xml:"link"`
		} `xml:"entry"`
	}
	if err := xml.Unmarshal(get(t, s, "/feed.xml?hide=tildes&t=7d").Body.Bytes(), &f); err != nil {
		t.Fatal(err)
	}
	self := "https://torget.example/feed.xml?hide=tildes&t=7d"
	if f.ID != self || f.Links[0].Href != self || f.Links[0].Rel != "self" ||
		f.Links[1].Href != "https://torget.example/" || f.Links[1].Rel != "alternate" {
		t.Fatalf("feed: %+v", f)
	}
	e := f.Entries[0].Links
	if len(e) != 2 || e[0].Href != "https://example.com/rust" || e[1].Rel != "related" || e[1].Href != "https://torget.example/s/1" {
		t.Fatalf("entry links: %+v", e)
	}

	mustContain(t, get(t, s, "/top?t=7d").Body.String(), `<link rel="canonical" href="https://torget.example/top?t=7d">`)
	mustContain(t, get(t, s, "/").Body.String(), `<link rel="canonical" href="https://torget.example/">`)
	mustContain(t, get(t, s, "/s/2").Body.String(), `<link rel="canonical" href="https://torget.example/s/2">`)

	// Without base_url: relative links, no canonical, no related link.
	s = newTest(t, &fakeStore{stories: testStories()})
	feed := get(t, s, "/feed.xml").Body.String()
	mustContain(t, feed, `<id>tag:salla,2026:feed</id>`, `<link href="/feed.xml" rel="self"`, `<link href="/" rel="alternate"`)
	if strings.Contains(feed, `rel="related"`) || strings.Contains(get(t, s, "/").Body.String(), "canonical") {
		t.Error("absolute bits without base_url")
	}
}

func TestDisplayDomainApplied(t *testing.T) {
	const puny = "xn--bcher-kva.example"
	stories := testStories()
	stories[1].Domain = puny
	stories[1].ID = 2
	s := newTest(t, &fakeStore{stories: stories})
	want := `<span class="d">` + canon.DisplayDomain(puny) + `</span>`
	mustContain(t, get(t, s, "/").Body.String(), want)
	mustContain(t, get(t, s, "/s/2").Body.String(), want)
}

func TestCacheKeysDoNotLeak(t *testing.T) {
	st := &fakeStore{stories: testStories()}
	s := newTest(t, st)

	a := get(t, s, "/?t=24h").Body.String()
	b := get(t, s, "/").Body.String()
	if a == b || !strings.Contains(a, `aria-current="true">24h<`) || !strings.Contains(b, `aria-current="true">48h<`) {
		t.Error("window shares a cache entry")
	}
	if c := get(t, s, "/new").Body.String(); c == b {
		t.Error("view shares a cache entry")
	}
	if !strings.Contains(get(t, s, "/search?q=rust").Body.String(), "1 result for “rust”") ||
		!strings.Contains(get(t, s, "/search?q=svensk").Body.String(), "1 result for “svensk”") {
		t.Error("query shares a cache entry")
	}
	mark := testNow.Add(-time.Hour).Unix()
	withMark := get(t, s, "/", withCookie(&http.Cookie{Name: visitCookie, Value: fmt.Sprintf("%d.%d", mark, testNow.Unix())})).Body.String()
	plain := get(t, s, "/").Body.String()
	if !strings.Contains(withMark, "1 new since") || strings.Contains(plain, "new since") {
		t.Error("visit mark shares a cache entry")
	}
	// Same key: served from cache.
	calls := st.calls
	get(t, s, "/?t=24h")
	if st.calls != calls {
		t.Error("identical request not cached")
	}
}

func TestSearchText(t *testing.T) {
	for in, want := range map[string]string{
		"  a  b ":                       "a b",
		"\xff\xfeok":                    "ok",
		strings.Repeat("x", 250):        strings.Repeat("x", 200),
		strings.Repeat("x", 199) + " y": strings.Repeat("x", 199),
	} {
		if got := searchText(in); got != want {
			t.Errorf("searchText(%q) = %q", in, got)
		}
	}
}
