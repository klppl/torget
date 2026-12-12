package web

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/klppl/torget/internal/model"
)

type pageData struct {
	Title     string
	View      string
	Action    string // form target: the current view's path
	CSS       string
	Favicon   string
	FeedURL   string
	Sources   []sourceToggle
	Stories   []storyRow
	AllHidden bool
	Classes   string      // display prefs as classes for <html>
	Menu      []prefGroup // display menu
	MenuOpen  bool
	Reset     string // URL that restores default display
	MultiOnly bool   // "show: cross-posted" is on
}

type sourceToggle struct {
	Name, Label, Class string
	Hidden             bool
}

type storyRow struct {
	Title    string
	URL      string
	Domain   string
	Datetime string // RFC 3339, for <time datetime>
	Full     string // human timestamp, for title=
	Age      string // "3h"
	Badges   []badge
	NSources int // distinct sources; the row is marked when >= 2
}

type badge struct {
	Class string
	Short string
	Label string // tooltip
	Stats string // "123p · 45c", "" when unknown
	URL   string
	Off   bool // no longer on that source's front page
}

func (s *Server) pageData(view string, stories []model.Story, hidden []string, allHidden bool, now time.Time, p prefs, menuOpen bool) pageData {
	d := pageData{
		Title:     s.opts.Title,
		View:      view,
		Action:    "/",
		CSS:       s.staticURL("style.css"),
		Favicon:   s.staticURL("favicon.svg"),
		FeedURL:   "/feed.xml",
		AllHidden: allHidden,
	}
	if view == viewNew {
		d.Action = "/new"
	}
	d.Classes = p.classes()
	d.Menu = p.menu(d.Action)
	d.MenuOpen = menuOpen
	d.Reset = prefsPath + "?" + url.Values{"reset": {"1"}, "r": {d.Action}}.Encode()
	d.MultiOnly = p["show"] == "multi"
	if len(hidden) > 0 {
		d.FeedURL += "?" + url.Values{hideParam: {strings.Join(hidden, ",")}}.Encode()
	}
	for _, si := range s.sources {
		hid := false
		for _, h := range hidden {
			hid = hid || h == si.Name
		}
		d.Sources = append(d.Sources, sourceToggle{Name: si.Name, Label: si.Label, Class: cssClass(si.Name), Hidden: hid})
	}
	d.Stories = make([]storyRow, 0, len(stories))
	for _, st := range stories {
		d.Stories = append(d.Stories, s.row(st, now))
	}
	return d
}

func (s *Server) row(st model.Story, now time.Time) storyRow {
	t := storyTime(st)
	r := storyRow{
		Title:    st.Title,
		URL:      st.URL,
		Domain:   st.Domain,
		Datetime: t.UTC().Format(time.RFC3339),
		Full:     t.UTC().Format("2006-01-02 15:04 UTC"),
		Age:      age(now.Sub(t)),
	}
	if st.SelfPost {
		r.Domain = ""
	}
	if r.URL == "" && len(st.Sightings) > 0 {
		r.URL = st.Sightings[0].DiscussionURL
	}
	if t.IsZero() {
		r.Datetime, r.Full, r.Age = "", "", ""
	}
	seen := map[string]bool{}
	for _, sg := range s.orderSightings(st.Sightings) {
		if !seen[sg.Source] {
			seen[sg.Source] = true
			r.NSources++
		}
		si, ok := s.byName[sg.Source]
		if !ok {
			si = SourceInfo{Name: sg.Source, Label: sg.Source, Short: sg.Source}
		}
		b := badge{
			Class: cssClass(sg.Source),
			Short: si.Short,
			Stats: stats(sg.Score, sg.Comments),
			URL:   sg.DiscussionURL,
			Off:   !sg.OnFrontPage,
		}
		b.Label = si.Label
		if sg.Rank > 0 {
			b.Label += fmt.Sprintf(" #%d", sg.Rank)
		}
		if b.Off {
			b.Label += " (off front page)"
		}
		r.Badges = append(r.Badges, b)
	}
	return r
}

// orderSightings sorts sightings by the configured source order, unknown
// sources last, without modifying the input.
func (s *Server) orderSightings(in []model.Sighting) []model.Sighting {
	out := make([]model.Sighting, 0, len(in))
	for _, si := range s.sources {
		for _, sg := range in {
			if sg.Source == si.Name {
				out = append(out, sg)
			}
		}
	}
	for _, sg := range in {
		if _, ok := s.byName[sg.Source]; !ok {
			out = append(out, sg)
		}
	}
	return out
}

// stats formats points and comments, leaving out unknown values.
func stats(score, comments int) string {
	var parts []string
	if score >= 0 {
		parts = append(parts, fmt.Sprintf("%dp", score))
	}
	if comments >= 0 {
		parts = append(parts, fmt.Sprintf("%dc", comments))
	}
	return strings.Join(parts, " · ")
}

// age formats a duration compactly: "now", "42m", "3h", "2d".
func age(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	default:
		return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
	}
}
