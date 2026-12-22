package web

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/klppl/torget/internal/canon"
	"github.com/klppl/torget/internal/model"
)

// Sparkline size in SVG user units (CSS pixels).
const (
	sparkW   = 120
	sparkH   = 24
	sparkMax = 120 // points per line; longer histories are thinned
)

type storyView struct {
	ID        int64
	Title     string
	URL       string
	Domain    string
	Key       string
	SelfPost  bool
	Posted    timeView
	FirstSeen timeView
	Sightings []sightingView
}

type timeView struct {
	ISO  string // RFC 3339, for <time datetime>
	Full string // "2026-12-12 09:00 UTC"
	Age  string // "3h"
}

type sightingView struct {
	Class, Label, URL string
	Points, Comments  string // "" when unknown
	Rank              string // "#3 of 30", "" when unknown
	On                bool
	FirstSeen         timeView
	LastSeen          timeView
	Gain              string // "+12.5/h", "" when 0
	ScoreSpark        string // polyline points, "" when there is too little history
	RankSpark         string
	History           int // number of recorded points
}

func newTimeView(t, now time.Time) timeView {
	if t.IsZero() {
		return timeView{}
	}
	return timeView{
		ISO:  t.UTC().Format(time.RFC3339),
		Full: t.UTC().Format("2006-01-02 15:04 UTC"),
		Age:  age(now.Sub(t)),
	}
}

// storyPage handles /s/{id}.
func (s *Server) storyPage(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		s.notFound(w, r)
		return
	}
	rq := request{view: viewStory, id: id, prefs: readPrefs(r), menu: r.URL.Query().Get("menu") == "1"}
	rq.hidden, _ = s.hiddenSet(r)
	key := fmt.Sprintf("story|%d|%s|%s|%v", id, strings.Join(rq.hidden, ","), rq.prefs.encode(), rq.menu)
	s.serve(w, r, key, func() (*cacheEntry, error) {
		st, hist, err := s.store.Story(r.Context(), id)
		if err != nil {
			return nil, err
		}
		now := s.now()
		d := s.basePage(rq, now)
		d.Heading = st.Title
		d.Story = s.storyView(st, hist, now)
		return s.html(d)
	})
}

// notFound writes the 404 page. It is not cached: it is cheap, and garbage
// ids must not fill the cache.
func (s *Server) notFound(w http.ResponseWriter, r *http.Request) {
	rq := request{view: viewNotFound, prefs: readPrefs(r)}
	rq.hidden, _ = s.hiddenSet(r)
	d := s.basePage(rq, s.now())
	d.Heading = "Not found"
	e, err := s.html(d)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", e.ctype)
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", csp)
	w.WriteHeader(http.StatusNotFound)
	w.Write(e.body)
}

func (s *Server) storyView(st model.Story, hist map[int64][]model.Point, now time.Time) *storyView {
	v := &storyView{
		ID:        st.ID,
		Title:     st.Title,
		URL:       storyLink(st),
		Key:       st.Key,
		SelfPost:  st.SelfPost,
		Posted:    newTimeView(storyTime(st), now),
		FirstSeen: newTimeView(st.FirstSeen, now),
	}
	if !st.SelfPost {
		v.Domain = canon.DisplayDomain(st.Domain)
	}
	for _, sg := range s.orderSightings(st.Sightings) {
		si, ok := s.byName[sg.Source]
		if !ok {
			si = SourceInfo{Name: sg.Source, Label: sg.Source}
		}
		x := sightingView{
			Class:     cssClass(sg.Source),
			Label:     si.Label,
			URL:       sg.DiscussionURL,
			On:        sg.OnFrontPage,
			FirstSeen: newTimeView(sg.FirstSeen, now),
			LastSeen:  newTimeView(sg.LastSeen, now),
		}
		if sg.Score >= 0 {
			x.Points = strconv.Itoa(sg.Score)
		}
		if sg.Comments >= 0 {
			x.Comments = strconv.Itoa(sg.Comments)
		}
		if sg.Rank > 0 {
			x.Rank = "#" + strconv.Itoa(sg.Rank)
			if sg.ListSize > 0 {
				x.Rank += " of " + strconv.Itoa(sg.ListSize)
			}
		}
		if g := sg.Gain; g != 0 {
			x.Gain = strconv.FormatFloat(g, 'f', 1, 64) + "/h"
			if g > 0 {
				x.Gain = "+" + x.Gain
			}
		}
		pts := hist[sg.ID]
		x.History = len(pts)
		if sg.Score >= 0 {
			x.ScoreSpark = sparkline(pts, func(p model.Point) (float64, bool) { return float64(p.Score), p.Score >= 0 })
		}
		// Rank inverted: #1 at the top.
		x.RankSpark = sparkline(pts, func(p model.Point) (float64, bool) { return -float64(p.Rank), p.Rank > 0 })
		v.Sightings = append(v.Sightings, x)
	}
	return v
}

// thin cuts in to sparkMax elements: the first, the last and evenly spaced
// ones between.
func thin[T any](in []T) []T {
	if len(in) <= sparkMax {
		return in
	}
	out := make([]T, 0, sparkMax)
	for i := range sparkMax {
		out = append(out, in[i*(len(in)-1)/(sparkMax-1)])
	}
	return out
}

// sparkline returns the points attribute of an SVG polyline of value over
// time, scaled to sparkW×sparkH with higher values higher up; "" when fewer
// than two points have a value. pts are oldest first.
func sparkline(pts []model.Point, value func(model.Point) (float64, bool)) string {
	type xy struct {
		t time.Time
		v float64
	}
	var in []xy
	for _, p := range pts {
		if v, ok := value(p); ok {
			in = append(in, xy{p.At, v})
		}
	}
	if len(in) < 2 {
		return ""
	}
	in = thin(in)
	t0, t1 := in[0].t, in[len(in)-1].t
	lo, hi := in[0].v, in[0].v
	for _, p := range in {
		lo, hi = min(lo, p.v), max(hi, p.v)
	}
	const pad = 1.5 // keep the stroke inside the box
	var b strings.Builder
	for i, p := range in {
		x := float64(i) / float64(len(in)-1)
		if span := t1.Sub(t0); span > 0 {
			x = float64(p.t.Sub(t0)) / float64(span)
		}
		y := 0.5
		if hi > lo {
			y = (p.v - lo) / (hi - lo)
		}
		if i > 0 {
			b.WriteByte(' ')
		}
		fmt.Fprintf(&b, "%.1f,%.1f", pad+x*(sparkW-2*pad), pad+(1-y)*(sparkH-2*pad))
	}
	return b.String()
}
