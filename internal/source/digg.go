package source

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/klppl/torget/internal/model"
)

const (
	diggKind         = "digg"
	diggDefaultBase  = "https://digg.com"
	diggDefaultLimit = 50
)

func init() {
	Register(diggKind, func(cfg Config) (Source, error) {
		return &digg{
			name:  bNameOr(cfg.Name, diggKind),
			base:  bBaseOr(cfg.URL, diggDefaultBase),
			limit: bLimitOr(cfg.Limit, diggDefaultLimit),
		}, nil
	})
}

// digg reads Digg's Google-News sitemap (it has no feed, and robots.txt
// disallows /api/). Entries carry no article URL, score or comment count,
// so items are TitleOnly and link to the Digg page.
type digg struct {
	name  string
	base  string
	limit int
}

func (s *digg) Name() string { return s.name }

type diggURL struct {
	Loc     string `xml:"loc"`
	PubDate string `xml:"news>publication_date"`
	Title   string `xml:"news>title"`
}

func (s *digg) Fetch(ctx context.Context, c *http.Client, st State) ([]model.Item, State, error) {
	body, nst, err := Get(ctx, c, s.base+"/news-sitemap.xml", st, http.Header{
		"Accept": {"application/xml, text/xml;q=0.9, */*;q=0.1"},
	})
	if err != nil {
		if errors.Is(err, ErrNotModified) {
			return nil, st, err
		}
		return nil, st, fmt.Errorf("digg: %w", err)
	}
	items, err := s.parse(body)
	if err != nil {
		return nil, st, err
	}
	return items, nst, nil
}

// parse walks the sitemap token by token and stops once it has limit
// items, so the rest of the 1000 entries are never decoded.
func (s *digg) parse(body []byte) ([]model.Item, error) {
	dec := xml.NewDecoder(bytes.NewReader(body))
	dec.CharsetReader = bCharsetReader
	sawRoot := false
	items := make([]model.Item, 0, s.limit)
	for len(items) < s.limit {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("digg: decode sitemap: %w", err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		if !sawRoot {
			if se.Name.Local != "urlset" {
				return nil, fmt.Errorf("digg: sitemap root is <%s>, want <urlset>", se.Name.Local)
			}
			sawRoot = true
			continue
		}
		if se.Name.Local != "url" {
			if err := dec.Skip(); err != nil {
				return nil, fmt.Errorf("digg: decode sitemap: %w", err)
			}
			continue
		}
		var u diggURL
		if err := dec.DecodeElement(&u, &se); err != nil {
			return nil, fmt.Errorf("digg: decode sitemap entry: %w", err)
		}
		loc := bResolveURL(s.base+"/", u.Loc)
		title := bPlainTitle(u.Title)
		if loc == "" || title == "" {
			continue
		}
		items = append(items, model.Item{
			Source:        s.name,
			ExternalID:    diggID(loc),
			Title:         title,
			DiscussionURL: loc,
			Score:         model.Unknown,
			Comments:      model.Unknown,
			Rank:          len(items) + 1,
			PostedAt:      bParseTime(u.PubDate),
			TitleOnly:     true,
		})
	}
	if !sawRoot {
		return nil, errors.New("digg: empty sitemap")
	}
	return items, nil
}

// diggID is the last path segment of a story URL ("swd08o0t").
func diggID(loc string) string {
	u, err := url.Parse(loc)
	if err != nil || strings.Trim(u.Path, "/") == "" {
		return loc
	}
	return path.Base(strings.TrimRight(u.Path, "/"))
}
