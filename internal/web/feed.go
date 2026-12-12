package web

import (
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"net/url"
	"strings"
	"time"

	"github.com/klppl/torget/internal/canon"
	"github.com/klppl/torget/internal/model"
)

const atomNS = "http://www.w3.org/2005/Atom"

type atomFeed struct {
	XMLName xml.Name    `xml:"http://www.w3.org/2005/Atom feed"`
	Title   string      `xml:"title"`
	ID      string      `xml:"id"`
	Updated string      `xml:"updated"`
	Author  atomAuthor  `xml:"author"`
	Links   []atomLink  `xml:"link"`
	Entries []atomEntry `xml:"entry"`
}

type atomAuthor struct {
	Name string `xml:"name"`
}

type atomLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr,omitempty"`
	Type string `xml:"type,attr,omitempty"`
}

type atomText struct {
	Type string `xml:"type,attr"`
	Body string `xml:",chardata"`
}

type atomEntry struct {
	Title     string     `xml:"title"`
	ID        string     `xml:"id"`
	Updated   string     `xml:"updated"`
	Published string     `xml:"published,omitempty"`
	Links     []atomLink `xml:"link"`
	Content   atomText   `xml:"content"`
}

// writeFeed writes stories as an Atom 1.0 document. Links to the site itself
// are absolute when Options.BaseURL is set, relative otherwise.
func (s *Server) writeFeed(w io.Writer, stories []model.Story, rq request, now time.Time) error {
	self := "/feed.xml"
	id := "tag:torget,2026:feed"
	q := url.Values{}
	if len(rq.hidden) > 0 {
		q.Set(hideParam, strings.Join(rq.hidden, ","))
	}
	if t := s.windowQuery(viewFeed, rq.win); t != "" {
		q.Set("t", t)
	}
	if len(q) > 0 {
		self += "?" + q.Encode()
		id += "?" + q.Encode()
	}
	if s.base != "" {
		self = s.base + self
		id = self
	}
	f := atomFeed{
		Title:  s.opts.Title,
		ID:     id,
		Author: atomAuthor{Name: s.opts.Title},
		Links: []atomLink{
			{Href: self, Rel: "self", Type: "application/atom+xml"},
			{Href: s.base + "/", Rel: "alternate", Type: "text/html"},
		},
	}
	var latest time.Time
	for _, st := range stories {
		upd := lastSeen(st)
		if upd.After(latest) {
			latest = upd
		}
		e := atomEntry{
			Title:   st.Title,
			ID:      entryID(st),
			Updated: atomTime(upd),
			Content: atomText{Type: "html", Body: s.feedContent(st)},
		}
		if t := storyTime(st); !t.IsZero() {
			e.Published = atomTime(t)
		}
		link := st.URL
		if link == "" && len(st.Sightings) > 0 {
			link = st.Sightings[0].DiscussionURL
		}
		if link != "" {
			e.Links = []atomLink{{Href: link, Rel: "alternate"}}
		}
		if s.base != "" && st.ID > 0 {
			e.Links = append(e.Links, atomLink{Href: fmt.Sprintf("%s/s/%d", s.base, st.ID), Rel: "related", Type: "text/html"})
		}
		f.Entries = append(f.Entries, e)
	}
	if latest.IsZero() {
		latest = now
	}
	f.Updated = atomTime(latest)

	if _, err := io.WriteString(w, xml.Header); err != nil {
		return err
	}
	return xml.NewEncoder(w).Encode(f)
}

// feedContent is the entry body: the domain and one discussion link per
// sighting, as escaped HTML.
func (s *Server) feedContent(st model.Story) string {
	var b strings.Builder
	if st.Domain != "" && !st.SelfPost {
		fmt.Fprintf(&b, "<p>%s</p>", html.EscapeString(canon.DisplayDomain(st.Domain)))
	}
	b.WriteString("<ul>")
	for _, sg := range s.orderSightings(st.Sightings) {
		label := sg.Source
		if si, ok := s.byName[sg.Source]; ok {
			label = si.Label
		}
		fmt.Fprintf(&b, `<li><a href="%s">%s</a>`, html.EscapeString(sg.DiscussionURL), html.EscapeString(label))
		var parts []string
		if sg.Score >= 0 {
			parts = append(parts, fmt.Sprintf("%d points", sg.Score))
		}
		if sg.Comments >= 0 {
			parts = append(parts, fmt.Sprintf("%d comments", sg.Comments))
		}
		if len(parts) > 0 {
			b.WriteString(": " + strings.Join(parts, ", "))
		}
		b.WriteString("</li>")
	}
	b.WriteString("</ul>")
	return b.String()
}

// entryID is the story key when it is an absolute URL (it always should be),
// otherwise a tag: URI built from the database id.
func entryID(st model.Story) string {
	if u, err := url.Parse(st.Key); err == nil && u.IsAbs() {
		return st.Key
	}
	return fmt.Sprintf("tag:torget,2026:story:%d", st.ID)
}

// lastSeen is the latest sighting LastSeen, falling back to FirstSeen and
// PostedAt.
func lastSeen(st model.Story) time.Time {
	var t time.Time
	for _, sg := range st.Sightings {
		if sg.LastSeen.After(t) {
			t = sg.LastSeen
		}
	}
	if t.IsZero() {
		t = st.FirstSeen
	}
	if t.IsZero() {
		t = st.PostedAt
	}
	return t
}

func atomTime(t time.Time) string { return t.UTC().Format(time.RFC3339) }
