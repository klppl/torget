package source

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/klppl/torget/internal/model"
)

const (
	feberKind         = "feber"
	feberDefaultBase  = "https://feber.se"
	feberDefaultLimit = 30
)

func init() {
	Register(feberKind, func(cfg Config) (Source, error) {
		return &feber{
			name:  bNameOr(cfg.Name, feberKind),
			base:  bBaseOr(cfg.URL, feberDefaultBase),
			limit: bLimitOr(cfg.Limit, feberDefaultLimit),
		}, nil
	})
}

// feber reads Feber's RSS feed. Feber is editorial: each item is the
// article itself and there are no scores or comment counts.
type feber struct {
	name  string
	base  string
	limit int
}

func (s *feber) Name() string { return s.name }

type feberRSS struct {
	XMLName xml.Name `xml:"rss"`
	Channel *struct {
		Items []feberItem `xml:"item"`
	} `xml:"channel"`
}

type feberItem struct {
	Title    string `xml:"title"`
	Link     string `xml:"link"`
	Comments string `xml:"comments"`
	Creator  string `xml:"http://purl.org/dc/elements/1.1/ creator"`
	PubDate  string `xml:"pubDate"`
	GUID     string `xml:"guid"`
}

var feberArticleID = regexp.MustCompile(`/(\d+)/?$`)

func (s *feber) Fetch(ctx context.Context, c *http.Client, st State) ([]model.Item, State, error) {
	body, nst, err := Get(ctx, c, s.base+"/rss/", st, http.Header{
		"Accept": {"application/rss+xml, application/xml;q=0.9, */*;q=0.1"},
	})
	if err != nil {
		if errors.Is(err, ErrNotModified) {
			return nil, st, err
		}
		return nil, st, fmt.Errorf("feber: %w", err)
	}
	items, err := s.parse(body)
	if err != nil {
		return nil, st, err
	}
	return items, nst, nil
}

func (s *feber) parse(body []byte) ([]model.Item, error) {
	var r feberRSS
	dec := xml.NewDecoder(bytes.NewReader(body))
	dec.CharsetReader = bCharsetReader
	if err := dec.Decode(&r); err != nil {
		return nil, fmt.Errorf("feber: decode rss: %w", err)
	}
	if r.Channel == nil {
		return nil, errors.New("feber: rss has no channel")
	}
	items := make([]model.Item, 0, min(len(r.Channel.Items), s.limit))
	for _, x := range r.Channel.Items {
		if len(items) >= s.limit {
			break
		}
		title := bPlainTitle(x.Title)
		link := bResolveURL(s.base+"/", x.Link)
		if title == "" || link == "" {
			continue
		}
		disc := bResolveURL(s.base+"/", x.Comments)
		if disc == "" {
			disc = link
		}
		items = append(items, model.Item{
			Source:        s.name,
			ExternalID:    feberID(x.GUID, link),
			Title:         title,
			URL:           link,
			DiscussionURL: disc,
			Score:         model.Unknown,
			Comments:      model.Unknown,
			Rank:          len(items) + 1,
			Author:        strings.TrimSpace(bPlainTitle(x.Creator)),
			PostedAt:      bParseTime(x.PubDate),
		})
	}
	return items, nil
}

// feberID prefers the numeric article id in the path (".../500755/"),
// else the guid (or link) without query and fragment.
func feberID(guid, link string) string {
	raw := strings.TrimSpace(guid)
	if raw == "" {
		raw = link
	}
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	if m := feberArticleID.FindStringSubmatch(u.Path); m != nil {
		return m[1]
	}
	u.RawQuery, u.Fragment = "", ""
	return u.String()
}
