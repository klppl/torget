// Package web serves Torget's server-rendered pages, the Atom feed and the
// health endpoint. Pages are plain HTML with no JavaScript; rendered bytes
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

	hotLimit  = 60
	newLimit  = 100
	feedLimit = 50

	viewHot  = "hot"
	viewNew  = "new"
	viewFeed = "feed"
)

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
	Window  time.Duration // how far back the hot and new views look; default 48h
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
	mux.HandleFunc("GET /new", s.page(viewNew))
	mux.HandleFunc("GET /feed.xml", s.page(viewFeed))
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

// page returns the handler for one cached view.
func (s *Server) page(view string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		hidden, fromQuery := s.hiddenSet(r)
		if fromQuery && view != viewFeed {
			s.setHideCookie(w, r, hidden)
		}
		p := readPrefs(r)
		menuOpen := view != viewFeed && r.URL.Query().Get("menu") == "1"
		key := view + "|" + strings.Join(hidden, ",")
		if view != viewFeed {
			key += "|" + p.encode() + "|" + fmt.Sprint(menuOpen)
		}

		gen := s.cache.generation()
		e, ok := s.cache.get(key, s.now())
		if !ok {
			var err error
			e, err = s.render(r, view, hidden, p, menuOpen)
			if err != nil {
				s.log.Error("web: render", "view", view, "err", err)
				http.Error(w, "Could not load stories. Try again shortly.", http.StatusInternalServerError)
				return
			}
			s.cache.put(key, e, gen, s.now())
		}

		h := w.Header()
		h.Set("Content-Type", e.ctype)
		h.Set("Cache-Control", "no-cache")
		h.Set("ETag", e.etag)
		h.Set("Vary", "Cookie")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		if view != viewFeed {
			h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self'; img-src 'self' data:")
		}
		if etagMatch(r.Header.Get("If-None-Match"), e.etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Write(e.body)
	}
}

// render builds the bytes for one view.
func (s *Server) render(r *http.Request, view string, hidden []string, p prefs, menuOpen bool) (*cacheEntry, error) {
	now := s.now()
	stories, allHidden, err := s.candidates(r, now, hidden)
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	ctype := "text/html; charset=utf-8"
	switch view {
	case viewFeed:
		rank.Sort(stories, now, s.weights)
		stories = stories[:min(len(stories), feedLimit)]
		ctype = "application/atom+xml; charset=utf-8"
		if err := s.writeFeed(&buf, stories, hidden, now); err != nil {
			return nil, err
		}
	default:
		if p["show"] == "multi" {
			stories = slices.DeleteFunc(stories, func(st model.Story) bool { return distinctSources(st) < 2 })
		}
		if view == viewNew {
			slices.SortStableFunc(stories, func(a, b model.Story) int {
				return storyTime(b).Compare(storyTime(a))
			})
			stories = stories[:min(len(stories), newLimit)]
		} else {
			rank.Sort(stories, now, s.weights)
			stories = stories[:min(len(stories), hotLimit)]
		}
		if err := s.tmpl.ExecuteTemplate(&buf, "page.html", s.pageData(view, stories, hidden, allHidden, now, p, menuOpen)); err != nil {
			return nil, err
		}
	}
	sum := sha256.Sum256(buf.Bytes())
	return &cacheEntry{
		body:  buf.Bytes(),
		ctype: ctype,
		etag:  `"` + hex.EncodeToString(sum[:12]) + `"`,
	}, nil
}

// candidates loads the stories in the window from the enabled sources, with
// sightings from hidden sources removed so they affect neither ranking nor
// badges. allHidden reports that the filter hides every source.
func (s *Server) candidates(r *http.Request, now time.Time, hidden []string) (stories []model.Story, allHidden bool, err error) {
	enabled := s.enabled(hidden)
	if len(s.sources) > 0 && len(enabled) == 0 {
		return nil, true, nil
	}
	stories, err = s.store.Stories(r.Context(), model.StoryQuery{
		Since:   now.Add(-s.opts.Window),
		Sources: enabled,
	})
	if err != nil {
		return nil, false, err
	}
	if len(s.sources) == 0 {
		return stories, false, nil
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
	return out, false, nil
}

// storyTime is PostedAt, or FirstSeen when that is unknown.
func storyTime(s model.Story) time.Time {
	if !s.PostedAt.IsZero() {
		return s.PostedAt
	}
	return s.FirstSeen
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
