// Package web serves Torget's server-rendered pages, the Atom feed, the JSON
// API and the health endpoint. Pages are plain HTML with no JavaScript; rendered bytes
// are cached in memory until the scheduler calls Invalidate.
package web

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/klppl/torget/internal/model"
	"github.com/klppl/torget/internal/rank"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

const (
	defaultWindow = 48 * time.Hour
	defaultTitle  = "Torget"

	hotLimit    = 60
	risingLimit = 60
	topLimit    = 60
	newLimit    = 100
	feedLimit   = 50

	viewHot      = "hot"
	viewRising   = "rising"
	viewNew      = "new"
	viewTop      = "top"
	viewFeed     = "feed"
	viewSearch   = "search"
	viewStory    = "story"
	viewNotFound = "notfound"

	csp = "default-src 'self'; style-src 'self'; img-src 'self' data:"
)

// viewPaths maps each list view to its route.
var viewPaths = map[string]string{
	viewHot:    "/",
	viewRising: "/rising",
	viewNew:    "/new",
	viewTop:    "/top",
	viewSearch: "/search",
}

// SourceInfo describes one configured source for display.
type SourceInfo struct {
	Name   string  // config name, e.g. "hn"
	Label  string  // human name, e.g. "Hacker News"
	Short  string  // badge text, e.g. "HN"
	Weight float64 // rank weight; 0 = 1
}

// Options configures a Server. Zero values get sensible defaults.
type Options struct {
	Sources []SourceInfo
	Logger  *slog.Logger
	Now     func() time.Time
	Window  time.Duration // default time window of the hot, rising and new views and the feed; default 48h
	Title   string        // default "Torget"
	BaseURL string        // public absolute URL, e.g. "https://torget.example"; used for absolute links in the Atom feed
}

// Server renders the UI. Create it with New.
type Server struct {
	store   Store
	opts    Options
	log     *slog.Logger
	now     func() time.Time
	sources []SourceInfo
	byName  map[string]SourceInfo
	tmpl    *template.Template
	static  map[string]staticFile
	ver     string // content hash of the static files, part of their URL
	cache   *pageCache
	weights rank.Weights // per-source rank weights from SourceInfo.Weight
	base    string       // Options.BaseURL without a trailing slash
	// sorters order the candidates of each ranked view in place. Tests swap
	// them to check that a view applies its ordering.
	sorters map[string]func([]model.Story, time.Time)
	mux     *http.ServeMux
}

type staticFile struct {
	body  []byte
	ctype string
}

// New builds a Server reading from store.
func New(store Store, opts Options) (*Server, error) {
	if store == nil {
		return nil, errors.New("web: nil store")
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Window <= 0 {
		opts.Window = defaultWindow
	}
	if opts.Title == "" {
		opts.Title = defaultTitle
	}
	s := &Server{
		store:  store,
		opts:   opts,
		log:    opts.Logger,
		now:    opts.Now,
		byName: make(map[string]SourceInfo, len(opts.Sources)),
		cache:  newPageCache(),
		base:   strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/"),
	}
	for _, si := range opts.Sources {
		if si.Name == "" {
			return nil, errors.New("web: source with empty name")
		}
		if _, dup := s.byName[si.Name]; dup {
			return nil, fmt.Errorf("web: duplicate source %q", si.Name)
		}
		if si.Label == "" {
			si.Label = si.Name
		}
		if si.Short == "" {
			si.Short = si.Label
		}
		s.byName[si.Name] = si
		if si.Weight > 0 {
			if s.weights == nil {
				s.weights = rank.Weights{}
			}
			s.weights[si.Name] = si.Weight
		}
		s.sources = append(s.sources, si)
	}

	s.sorters = map[string]func([]model.Story, time.Time){
		viewHot:    func(st []model.Story, now time.Time) { rank.Sort(st, now, s.weights) },
		viewRising: func(st []model.Story, now time.Time) { rank.SortRising(st, now, s.weights) },
		viewTop:    func(st []model.Story, _ time.Time) { rank.SortTop(st, s.weights) },
		viewNew: func(st []model.Story, _ time.Time) {
			slices.SortStableFunc(st, func(a, b model.Story) int { return storyTime(b).Compare(storyTime(a)) })
		},
	}

	if err := s.loadStatic(); err != nil {
		return nil, err
	}
	tmpl, err := template.ParseFS(templateFS, "templates/*.html")
	if err != nil {
		return nil, fmt.Errorf("web: templates: %w", err)
	}
	s.tmpl = tmpl

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.page(viewHot))
	mux.HandleFunc("GET /rising", s.page(viewRising))
	mux.HandleFunc("GET /new", s.page(viewNew))
	mux.HandleFunc("GET /top", s.page(viewTop))
	mux.HandleFunc("GET /search", s.page(viewSearch))
	mux.HandleFunc("GET /feed.xml", s.page(viewFeed))
	mux.HandleFunc("GET /s/{id}", s.storyPage)
	mux.HandleFunc("GET /api/v1/sources", s.apiSources)
	mux.HandleFunc("GET /api/v1/stories", s.apiStories)
	mux.HandleFunc("GET /api/v1/stories/{id}", s.apiStory)
	mux.HandleFunc("GET /api/v1/search", s.apiSearch)
	mux.HandleFunc("GET "+visitResetPath, s.resetVisit)
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("GET "+prefsPath, s.setDisplay)
	mux.HandleFunc("GET /static/{ver}/{file}", s.serveStatic)
	s.mux = mux
	return s, nil
}

// Handler returns the HTTP handler for all routes.
func (s *Server) Handler() http.Handler { return s.mux }

// Invalidate drops every cached page. Call it after new data is stored.
func (s *Server) Invalidate() { s.cache.invalidate() }

func (s *Server) loadStatic() error {
	s.static = map[string]staticFile{}
	h := sha256.New()
	err := fs.WalkDir(staticFS, "static", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := staticFS.ReadFile(path)
		if err != nil {
			return err
		}
		name := strings.TrimPrefix(path, "static/")
		ctype := "application/octet-stream"
		switch {
		case strings.HasSuffix(name, ".css"):
			ctype = "text/css; charset=utf-8"
		case strings.HasSuffix(name, ".svg"):
			ctype = "image/svg+xml"
		}
		s.static[name] = staticFile{body: b, ctype: ctype}
		h.Write([]byte(name))
		h.Write(b)
		return nil
	})
	if err != nil {
		return fmt.Errorf("web: static: %w", err)
	}
	s.ver = hex.EncodeToString(h.Sum(nil))[:10]
	return nil
}

func (s *Server) staticURL(name string) string { return "/static/" + s.ver + "/" + name }

func (s *Server) serveStatic(w http.ResponseWriter, r *http.Request) {
	f, ok := s.static[r.PathValue("file")]
	if !ok || r.PathValue("ver") != s.ver {
		// A stale version must not be cached for a year under its URL.
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", f.ctype)
	h.Set("Cache-Control", "public, max-age=31536000, immutable")
	h.Set("X-Content-Type-Options", "nosniff")
	w.Write(f.body)
}

// request is everything about one request that changes the rendered page.
type request struct {
	view   string
	hidden []string
	prefs  prefs
	menu   bool
	win    window
	mark   time.Time // new-since-last-visit mark, minute precision; zero = none
	query  string    // normalized search text
	id     int64     // story page
}

// page returns the handler for one cached list view (or the feed).
func (s *Server) page(view string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		hidden, fromQuery := s.hiddenSet(r)
		if fromQuery && view != viewFeed {
			s.setHideCookie(w, r, hidden)
		}
		rq := request{view: view, hidden: hidden}
		key := view + "|" + strings.Join(hidden, ",")
		if view == viewSearch {
			rq.query = searchText(r.URL.Query().Get("q"))
			key += "|q=" + strconv.Quote(rq.query)
		} else {
			rq.win = s.window(r, view)
			key += "|t=" + rq.win.d.String()
		}
		if view != viewFeed {
			rq.prefs = readPrefs(r)
			rq.menu = r.URL.Query().Get("menu") == "1"
			rq.mark = s.visit(w, r)
			key += "|" + rq.prefs.encode() + "|" + fmt.Sprint(rq.menu)
			if !rq.mark.IsZero() {
				key += "|m=" + strconv.FormatInt(rq.mark.Unix(), 10)
			}
		}
		s.serve(w, r, key, func() (*cacheEntry, error) { return s.render(r, rq) })
	}
}

// serve answers from the page cache, rendering and storing on a miss.
// A render error of model.ErrNotFound becomes the 404 page.
func (s *Server) serve(w http.ResponseWriter, r *http.Request, key string, render func() (*cacheEntry, error)) {
	e, err := s.cached(key, render)
	if errors.Is(err, model.ErrNotFound) {
		s.notFound(w, r)
		return
	}
	if err != nil {
		s.log.Error("web: render", "key", key, "err", err)
		http.Error(w, "Could not load stories. Try again shortly.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Vary", "Cookie")
	writeEntry(w, r, e)
}

// cached returns the entry for key, rendering and storing it on a miss.
func (s *Server) cached(key string, render func() (*cacheEntry, error)) (*cacheEntry, error) {
	gen := s.cache.generation()
	if e, ok := s.cache.get(key, s.now()); ok {
		return e, nil
	}
	e, err := render()
	if err != nil {
		return nil, err
	}
	s.cache.put(key, e, gen, s.now())
	return e, nil
}

// writeEntry sends e, or 304 when the client already has it.
func writeEntry(w http.ResponseWriter, r *http.Request, e *cacheEntry) {
	h := w.Header()
	h.Set("Content-Type", e.ctype)
	h.Set("Cache-Control", "no-cache")
	h.Set("ETag", e.etag)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	if strings.HasPrefix(e.ctype, "text/html") {
		h.Set("Content-Security-Policy", csp)
	}
	if etagMatch(r.Header.Get("If-None-Match"), e.etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Write(e.body)
}

// render builds the bytes for one list view, search or the feed.
func (s *Server) render(r *http.Request, rq request) (*cacheEntry, error) {
	now := s.now()
	stories, allHidden, err := s.list(r, rq, now)
	if err != nil {
		return nil, err
	}
	if rq.view == viewFeed {
		var buf bytes.Buffer
		if err := s.writeFeed(&buf, stories, rq, now); err != nil {
			return nil, err
		}
		return entry(buf.Bytes(), "application/atom+xml; charset=utf-8"), nil
	}
	return s.html(s.pageData(rq, stories, allHidden, now))
}

// list selects the stories of one list view, search or the feed: filtered,
// ordered and cut to the view's limit.
func (s *Server) list(r *http.Request, rq request, now time.Time) (stories []model.Story, allHidden bool, err error) {
	if rq.view == viewSearch {
		stories, allHidden, err = s.searchResults(r, rq)
	} else {
		stories, allHidden, err = s.candidates(r, now.Add(-rq.win.d), rq.hidden)
	}
	if err != nil {
		return nil, false, err
	}

	switch rq.prefs["show"] {
	case "multi":
		stories = slices.DeleteFunc(stories, func(st model.Story) bool { return distinctSources(st) < 2 })
	case "links":
		stories = slices.DeleteFunc(stories, func(st model.Story) bool { return st.SelfPost })
	}
	order := rq.view
	if order == viewFeed {
		order = viewHot
	}
	if sorter := s.sorters[order]; sorter != nil {
		sorter(stories, now)
	}
	limit := len(stories)
	switch rq.view {
	case viewHot:
		limit = hotLimit
	case viewRising:
		limit = risingLimit
	case viewTop:
		limit = topLimit
	case viewNew:
		limit = newLimit
	case viewFeed:
		limit = feedLimit
	}
	return stories[:min(len(stories), limit)], allHidden, nil
}

// html executes the page template.
func (s *Server) html(d pageData) (*cacheEntry, error) {
	var buf bytes.Buffer
	if err := s.tmpl.ExecuteTemplate(&buf, "page.html", d); err != nil {
		return nil, err
	}
	return entry(buf.Bytes(), "text/html; charset=utf-8"), nil
}

func entry(body []byte, ctype string) *cacheEntry {
	sum := sha256.Sum256(body)
	return &cacheEntry{body: body, ctype: ctype, etag: `"` + hex.EncodeToString(sum[:12]) + `"`}
}

// candidates loads the stories since a time from the enabled sources.
// allHidden reports that the filter hides every source.
func (s *Server) candidates(r *http.Request, since time.Time, hidden []string) (stories []model.Story, allHidden bool, err error) {
	enabled := s.enabled(hidden)
	if len(s.sources) > 0 && len(enabled) == 0 {
		return nil, true, nil
	}
	stories, err = s.store.Stories(r.Context(), model.StoryQuery{Since: since, Sources: enabled})
	if err != nil {
		return nil, false, err
	}
	return s.onlyEnabled(stories, enabled), false, nil
}

// onlyEnabled removes sightings from hidden sources, so they affect neither
// ranking nor badges, and drops stories left without any.
func (s *Server) onlyEnabled(stories []model.Story, enabled []string) []model.Story {
	if len(s.sources) == 0 {
		return stories
	}
	out := stories[:0]
	for _, st := range stories {
		sg := make([]model.Sighting, 0, len(st.Sightings))
		for _, x := range st.Sightings {
			if slices.Contains(enabled, x.Source) {
				sg = append(sg, x)
			}
		}
		if len(sg) == 0 {
			continue
		}
		st.Sightings = sg
		out = append(out, st)
	}
	return out
}

// storyTime is PostedAt, or FirstSeen when that is unknown.
func storyTime(s model.Story) time.Time {
	if !s.PostedAt.IsZero() {
		return s.PostedAt
	}
	return s.FirstSeen
}

// storyLink is where the title points: the article, or the first discussion
// when there is none.
func storyLink(st model.Story) string {
	if st.URL == "" && len(st.Sightings) > 0 {
		return st.Sightings[0].DiscussionURL
	}
	return st.URL
}

// etagMatch reports whether an If-None-Match header value matches etag.
func etagMatch(header, etag string) bool {
	for t := range strings.SplitSeq(header, ",") {
		t = strings.TrimPrefix(strings.TrimSpace(t), "W/")
		if t == etag || t == "*" {
			return true
		}
	}
	return false
}

// distinctSources counts the different sources a story was seen on.
func distinctSources(st model.Story) int {
	seen := make(map[string]bool, len(st.Sightings))
	for _, sg := range st.Sightings {
		seen[sg.Source] = true
	}
	return len(seen)
}
