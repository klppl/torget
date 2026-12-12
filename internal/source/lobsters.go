package source

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"strings"
	"time"

	"github.com/klppl/torget/internal/model"
)

const (
	lobstersDefaultBase  = "https://lobste.rs"
	lobstersDefaultLimit = 25
)

func init() {
	Register("lobsters", func(cfg Config) (Source, error) {
		return newLobsters(cfg), nil
	})
}

// lobsters reads /hottest.json from a Lobsters instance (lobste.rs,
// tilde.news). The array is already in front-page order.
type lobsters struct {
	name  string
	base  string
	limit int
}

func newLobsters(cfg Config) *lobsters {
	l := &lobsters{
		name:  cmp.Or(cfg.Name, "lobsters"),
		base:  strings.TrimRight(cmp.Or(cfg.URL, lobstersDefaultBase), "/"),
		limit: cfg.Limit,
	}
	if l.limit <= 0 {
		l.limit = lobstersDefaultLimit
	}
	return l
}

func (l *lobsters) Name() string { return l.name }

type lobstersStory struct {
	ShortID      string          `json:"short_id"`
	Title        string          `json:"title"`
	URL          *string         `json:"url"`
	Score        *int            `json:"score"`
	CommentCount *int            `json:"comment_count"`
	CommentsURL  string          `json:"comments_url"`
	CreatedAt    string          `json:"created_at"`
	Submitter    json.RawMessage `json:"submitter_user"`
}

func (l *lobsters) Fetch(ctx context.Context, c *http.Client, st State) ([]model.Item, State, error) {
	body, nst, err := Get(ctx, c, l.base+"/hottest.json", st, http.Header{"Accept": {"application/json"}})
	if err != nil {
		return nil, nst, fmt.Errorf("%s: %w", l.name, err)
	}
	var stories []lobstersStory
	if err := json.Unmarshal(body, &stories); err != nil {
		return nil, nst, fmt.Errorf("%s: decode hottest.json: %w", l.name, err)
	}

	items := make([]model.Item, 0, min(len(stories), l.limit))
	for _, s := range stories {
		if len(items) == l.limit {
			break
		}
		id := strings.TrimSpace(s.ShortID)
		title := strings.TrimSpace(html.UnescapeString(s.Title))
		if id == "" || title == "" {
			continue
		}
		it := model.Item{
			Source:        l.name,
			ExternalID:    id,
			Title:         title,
			DiscussionURL: cmp.Or(strings.TrimSpace(s.CommentsURL), l.base+"/s/"+id),
			Score:         unknownIfNil(s.Score),
			Comments:      unknownIfNil(s.CommentCount),
			Rank:          len(items) + 1,
			Author:        lobstersUser(s.Submitter),
		}
		if s.URL != nil {
			it.URL = strings.TrimSpace(*s.URL)
		}
		if t, err := time.Parse(time.RFC3339, s.CreatedAt); err == nil {
			it.PostedAt = t
		}
		items = append(items, it)
	}
	return items, nst, nil
}

// lobstersUser accepts submitter_user as a plain string or as an object
// with a username field (older instances); anything else yields "".
func lobstersUser(raw json.RawMessage) string {
	var name string
	if json.Unmarshal(raw, &name) == nil {
		return name
	}
	var obj struct {
		Username string `json:"username"`
	}
	if json.Unmarshal(raw, &obj) == nil {
		return obj.Username
	}
	return ""
}
