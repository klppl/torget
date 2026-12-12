package web

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/klppl/torget/internal/canon"
	"github.com/klppl/torget/internal/model"
)

type pageData struct {
	Title     string
	Heading   string // page name after the site title in <title>; "" on Hot
	View      string
	Action    string // Sources form target: the current list view's path
	Keep      []hiddenField
	Back      string // this page's URL (path and query), for redirects back here
	Canonical string // absolute URL when Options.BaseURL is set
	CSS       string
	Favicon   string
	FeedURL   string
	Windows   []windowChip
	Query     string // search text
	Sources   []sourceToggle
	Stories   []storyRow
	AllHidden bool
	Classes   string      // display prefs as classes for <html>
	Menu      []prefGroup // display menu
	MenuOpen  bool
	Reset     string // URL that restores default display
	Show      string // the "show" display pref: all, multi, links

	NewCount   int    // rows new since the visit mark
	MarkISO    string // the mark, for <time datetime>
	MarkLabel  string // the mark, for people
	ResetVisit string // "mark all read" URL

	Story *storyView // story page
}

type hiddenField struct{ Name, Value string }

type sourceToggle struct {
	Name, Label, Class string
	Hidden             bool
}

type storyRow struct {
	ID       int64
	Title    string
	URL      string
	Domain   string
	Datetime string // RFC 3339, for <time datetime>
	Full     string // human timestamp, for title=
	Age      string // "3h"
	Badges   []badge
	NSources int  // distinct sources; the row is marked when >= 2
	New      bool // first seen after the visit mark
}

// Class is the row's class list: "multi" when on 2+ sources, "new" when new
// since the last visit.
func (r storyRow) Class() string {
	var c []string
	if r.NSources >= 2 {
		c = append(c, "multi")
	}
	if r.New {
		c = append(c, "new")
	}
	return strings.Join(c, " ")
}

type badge struct {
	Class string
	Short string
	Label string // tooltip
	Stats string // "123p · 45c", "" when unknown
	URL   string
	Off   bool // no longer on that source's front page
}

var headings = map[string]string{viewRising: "Rising", viewNew: "New", viewTop: "Top", viewSearch: "Search"}

// basePage fills what every HTML page has: header, menus, links back.
func (s *Server) basePage(rq request, now time.Time) pageData {
	d := pageData{
		Title:   s.opts.Title,
		Heading: headings[rq.view],
		View:    rq.view,
		Action:  "/",
		CSS:     s.staticURL("style.css"),
		Favicon: s.staticURL("favicon.svg"),
		FeedURL: "/feed.xml",
		Query:   rq.query,
		Classes: rq.prefs.classes(),
		Show:    rq.prefs["show"],
	}
	back := &url.URL{Path: "/"}
	if p, ok := viewPaths[rq.view]; ok {
		d.Action, back.Path = p, p
		q := url.Values{}
		if rq.view == viewSearch {
			if rq.query != "" {
				q.Set("q", rq.query)
			}
		} else if t := s.windowQuery(rq.view, rq.win); t != "" {
			q.Set("t", t)
		}
		for k, v := range q {
			d.Keep = append(d.Keep, hiddenField{k, v[0]})
		}
		back.RawQuery = q.Encode()
		d.Windows = s.windowChips(rq.view, rq.win)
	} else if rq.view == viewStory {
		back.Path = "/s/" + strconv.FormatInt(rq.id, 10)
	}
	d.Back = back.String()
	if s.base != "" && rq.view != viewNotFound {
		d.Canonical = s.base + d.Back
	}
	d.Menu = rq.prefs.menu(d.Back)
	d.MenuOpen = rq.menu
	d.Reset = prefsPath + "?" + url.Values{"reset": {"1"}, "r": {d.Back}}.Encode()
	d.ResetVisit = visitResetPath + "?" + url.Values{"r": {d.Back}}.Encode()
	if len(rq.hidden) > 0 {
		d.FeedURL += "?" + url.Values{hideParam: {strings.Join(rq.hidden, ",")}}.Encode()
	}
	for _, si := range s.sources {
		d.Sources = append(d.Sources, sourceToggle{
			Name: si.Name, Label: si.Label, Class: cssClass(si.Name),
			Hidden: slices.Contains(rq.hidden, si.Name),
		})
	}
	return d
}

// pageData is basePage plus the story rows of a list or search page.
func (s *Server) pageData(rq request, stories []model.Story, allHidden bool, now time.Time) pageData {
	d := s.basePage(rq, now)
	d.AllHidden = allHidden
	d.Stories = make([]storyRow, 0, len(stories))
	for _, st := range stories {
		r := s.row(st, now)
		if !rq.mark.IsZero() && st.FirstSeen.After(rq.mark) {
			r.New = true
			d.NewCount++
		}
		d.Stories = append(d.Stories, r)
	}
	if d.NewCount > 0 {
		d.MarkISO = rq.mark.UTC().Format(time.RFC3339)
		d.MarkLabel = markLabel(rq.mark, now)
	}
	return d
}

// markLabel formats the visit mark: "14:05 UTC" today, "Dec 11 14:05 UTC"
// otherwise.
func markLabel(t, now time.Time) string {
	t, now = t.UTC(), now.UTC()
	if t.YearDay() == now.YearDay() && t.Year() == now.Year() {
		return t.Format("15:04 UTC")
	}
	return t.Format("Jan 2 15:04 UTC")
}

func (s *Server) row(st model.Story, now time.Time) storyRow {
	t := storyTime(st)
	r := storyRow{
		ID:       st.ID,
		Title:    st.Title,
		URL:      st.URL,
		Domain:   canon.DisplayDomain(st.Domain),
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
