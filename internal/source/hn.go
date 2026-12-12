package source

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/klppl/torget/internal/model"
)

const (
	hnDefaultBase    = "https://hn.algolia.com"
	hnDefaultTopBase = "https://hacker-news.firebaseio.com"
	hnDefaultLimit   = 30
)

func init() {
	Register("hn", func(cfg Config) (Source, error) {
		return newHN(cfg), nil
	})
}

// hn reads the Hacker News front page. Algolia gives the story data but not
// HN's rank, so the Firebase topstories list supplies the order.
type hn struct {
	name    string
	base    string // Algolia base URL
	topBase string // Firebase base URL (overridden in tests)
	limit   int
}

func newHN(cfg Config) *hn {
	h := &hn{
		name:    cmp.Or(cfg.Name, "hn"),
		base:    strings.TrimRight(cmp.Or(cfg.URL, hnDefaultBase), "/"),
		topBase: hnDefaultTopBase,
		limit:   cfg.Limit,
	}
	if h.limit <= 0 {
		h.limit = hnDefaultLimit
	}
	return h
}

func (h *hn) Name() string { return h.name }

type hnHit struct {
	ObjectID    string  `json:"objectID"`
	Title       string  `json:"title"`
	URL         *string `json:"url"`
	Points      *int    `json:"points"`
	NumComments *int    `json:"num_comments"`
	CreatedAtI  *int64  `json:"created_at_i"`
	Author      string  `json:"author"`
}

type hnSearch struct {
	Hits *[]hnHit `json:"hits"`
}

func (h *hn) Fetch(ctx context.Context, c *http.Client, st State) ([]model.Item, State, error) {
	body, nst, err := Get(ctx, c, h.base+"/api/v1/search?tags=front_page&hitsPerPage=50", st, nil)
	if err != nil {
		return nil, nst, fmt.Errorf("%s: %w", h.name, err)
	}
	var res hnSearch
	if err := json.Unmarshal(body, &res); err != nil {
		return nil, nst, fmt.Errorf("%s: decode algolia response: %w", h.name, err)
	}
	if res.Hits == nil {
		return nil, nst, fmt.Errorf("%s: algolia response has no hits field", h.name)
	}

	items := make([]model.Item, 0, len(*res.Hits))
	seen := make(map[string]bool)
	for _, hit := range *res.Hits {
		id := strings.TrimSpace(hit.ObjectID)
		title := strings.TrimSpace(html.UnescapeString(hit.Title))
		if id == "" || title == "" || seen[id] {
			continue
		}
		seen[id] = true
		it := model.Item{
			Source:        h.name,
			ExternalID:    id,
			Title:         title,
			DiscussionURL: "https://news.ycombinator.com/item?id=" + id,
			Score:         unknownIfNil(hit.Points),
			Comments:      unknownIfNil(hit.NumComments),
			Author:        hit.Author,
		}
		if hit.URL != nil {
			it.URL = strings.TrimSpace(*hit.URL)
		}
		if hit.CreatedAtI != nil && *hit.CreatedAtI > 0 {
			it.PostedAt = time.Unix(*hit.CreatedAtI, 0).UTC()
		}
		items = append(items, it)
	}

	// Topstories failing is not fatal: fall back to points order.
	pos := map[string]int{}
	if top, err := h.topStories(ctx, c); err == nil {
		for i, id := range top {
			if _, dup := pos[id]; !dup {
				pos[id] = i
			}
		}
	}
	slices.SortStableFunc(items, func(a, b model.Item) int {
		pa, oka := pos[a.ExternalID]
		pb, okb := pos[b.ExternalID]
		switch {
		case oka && okb:
			return cmp.Compare(pa, pb)
		case oka:
			return -1
		case okb:
			return 1
		}
		return cmp.Compare(b.Score, a.Score)
	})

	if len(items) > h.limit {
		items = items[:h.limit]
	}
	for i := range items {
		items[i].Rank = i + 1
	}
	return items, nst, nil
}

// topStories returns story ids in HN rank order.
func (h *hn) topStories(ctx context.Context, c *http.Client) ([]string, error) {
	body, _, err := Get(ctx, c, strings.TrimRight(h.topBase, "/")+"/v0/topstories.json", State{}, nil)
	if err != nil {
		return nil, err
	}
	var ids []json.Number
	if err := json.Unmarshal(body, &ids); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, errors.New("empty topstories")
	}
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = id.String()
	}
	return out, nil
}
