package source

import (
	"cmp"
	"context"
	"encoding/xml"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/klppl/torget/internal/model"
)

const (
	tildesDefaultBase  = "https://tildes.net"
	tildesDefaultLimit = 30
)

func init() {
	Register("tildes", func(cfg Config) (Source, error) {
		return newTildes(cfg), nil
	})
}

// tildes reads the Tildes Atom feed.
type tildes struct {
	name  string
	base  string
	limit int
}

func newTildes(cfg Config) *tildes {
	t := &tildes{
		name:  cmp.Or(cfg.Name, "tildes"),
		base:  strings.TrimRight(cmp.Or(cfg.URL, tildesDefaultBase), "/"),
		limit: cfg.Limit,
	}
	if t.limit <= 0 {
		t.limit = tildesDefaultLimit
	}
	return t
}

func (t *tildes) Name() string { return t.name }

type tildesFeed struct {
	XMLName xml.Name      `xml:"feed"`
	Entries []tildesEntry `xml:"entry"`
}

type tildesEntry struct {
	Title     string       `xml:"title"`
	ID        string       `xml:"id"`
	Links     []tildesLink `xml:"link"`
	Content   string       `xml:"content"`
	Author    string       `xml:"author>name"`
	Updated   string       `xml:"updated"`
	Published string       `xml:"published"`
}

type tildesLink struct {
	Rel  string `xml:"rel,attr"`
	Href string `xml:"href,attr"`
}

var (
	tildesVotesRe    = regexp.MustCompile(`<p>\s*Votes:\s*(\d+)\s*</p>`)
	tildesCommentsRe = regexp.MustCompile(`<p>\s*Comments:\s*(\d+)\s*</p>`)
)

func (t *tildes) Fetch(ctx context.Context, c *http.Client, st State) ([]model.Item, State, error) {
	body, nst, err := Get(ctx, c, t.base+"/topics.atom", st, http.Header{"Accept": {"application/atom+xml"}})
	if err != nil {
		return nil, nst, fmt.Errorf("%s: %w", t.name, err)
	}
	var feed tildesFeed
	if err := xml.Unmarshal(body, &feed); err != nil {
		return nil, nst, fmt.Errorf("%s: decode atom feed: %w", t.name, err)
	}

	items := make([]model.Item, 0, len(feed.Entries))
	for _, e := range feed.Entries {
		disc := strings.TrimSpace(e.ID)
		// The title is HTML-escaped inside CDATA, so XML decoding leaves
		// entities such as &#39; in place: unescape once more.
		title := strings.TrimSpace(html.UnescapeString(e.Title))
		if disc == "" || title == "" {
			continue
		}
		it := model.Item{
			Source:        t.name,
			ExternalID:    tildesTopicID(disc),
			Title:         title,
			DiscussionURL: disc,
			Score:         tildesLastInt(tildesVotesRe, e.Content),
			Comments:      tildesLastInt(tildesCommentsRe, e.Content),
			Author:        strings.TrimSpace(e.Author),
		}
		for _, l := range e.Links {
			if l.Rel == "" || l.Rel == "alternate" {
				it.URL = strings.TrimSpace(l.Href)
				break
			}
		}
		if it.URL == disc { // text topic: the alternate link is the topic itself
			it.URL = ""
		}
		if ts, err := time.Parse(time.RFC3339, strings.TrimSpace(cmp.Or(e.Published, e.Updated))); err == nil {
			it.PostedAt = ts
		}
		items = append(items, it)
	}

	// The feed is the newest 50 topics, not a front page (the server ignores
	// sort parameters), so list position means nothing. Rank the batch by
	// votes so the rank reflects what Tildes users find interesting, newest
	// first on ties, and keep the top limit.
	slices.SortStableFunc(items, func(a, b model.Item) int {
		if c := cmp.Compare(b.Score, a.Score); c != 0 {
			return c
		}
		return b.PostedAt.Compare(a.PostedAt)
	})
	if len(items) > t.limit {
		items = items[:t.limit]
	}
	for i := range items {
		items[i].Rank = i + 1
	}
	return items, nst, nil
}

// tildesTopicID extracts the topic id from a discussion URL:
// https://tildes.net/~sports/1xam/slug → 1xam. Falls back to the whole URL.
func tildesTopicID(disc string) string {
	u, err := url.Parse(disc)
	if err != nil {
		return disc
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) >= 2 && strings.HasPrefix(parts[0], "~") && parts[1] != "" {
		return parts[1]
	}
	return disc
}

// tildesLastInt returns the number captured by re's last match in s, or
// model.Unknown. The last match is the feed's footer, not the post body.
func tildesLastInt(re *regexp.Regexp, s string) int {
	m := re.FindAllStringSubmatch(s, -1)
	if len(m) == 0 {
		return model.Unknown
	}
	n, err := strconv.Atoi(m[len(m)-1][1])
	if err != nil {
		return model.Unknown
	}
	return n
}
