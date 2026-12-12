package source

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/klppl/torget/internal/model"
)

const (
	lessWrongKind         = "lesswrong"
	lessWrongDefaultBase  = "https://www.lesswrong.com"
	lessWrongDefaultLimit = 30
)

func init() {
	Register(lessWrongKind, func(cfg Config) (Source, error) {
		return &lessWrong{
			name:  bNameOr(cfg.Name, lessWrongKind),
			base:  bBaseOr(cfg.URL, lessWrongDefaultBase),
			limit: bLimitOr(cfg.Limit, lessWrongDefaultLimit),
		}, nil
	})
}

// lessWrong reads the frontpage view through LessWrong's GraphQL API; the
// RSS feed is large, short and has no scores.
type lessWrong struct {
	name  string
	base  string
	limit int
}

func (s *lessWrong) Name() string { return s.name }

type lwResponse struct {
	Data *struct {
		Posts *struct {
			Results []lwPost `json:"results"`
		} `json:"posts"`
	} `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

type lwPost struct {
	ID           string   `json:"_id"`
	Title        string   `json:"title"`
	PageURL      string   `json:"pageUrl"`
	URL          *string  `json:"url"`
	PostedAt     string   `json:"postedAt"`
	BaseScore    *float64 `json:"baseScore"`
	CommentCount *float64 `json:"commentCount"`
	User         *struct {
		DisplayName string `json:"displayName"`
	} `json:"user"`
}

func (s *lessWrong) query() string {
	return fmt.Sprintf(`{ posts(input:{terms:{view:"frontpage",limit:%d}}){ results { _id title pageUrl url postedAt baseScore commentCount user { displayName } } } }`, s.limit)
}

func (s *lessWrong) Fetch(ctx context.Context, c *http.Client, st State) ([]model.Item, State, error) {
	payload, err := json.Marshal(map[string]string{"query": s.query()})
	if err != nil {
		return nil, st, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.base+"/graphql", bytes.NewReader(payload))
	if err != nil {
		return nil, st, fmt.Errorf("lesswrong: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	body, _, err := Do(c, req, st)
	if err != nil {
		return nil, st, fmt.Errorf("lesswrong: %w", err)
	}
	items, err := s.parse(body)
	if err != nil {
		return nil, st, err
	}
	// POST responses are not cacheable: hand the state back unchanged.
	return items, st, nil
}

func (s *lessWrong) parse(body []byte) ([]model.Item, error) {
	var r lwResponse
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("lesswrong: decode response: %w", err)
	}
	if len(r.Errors) > 0 {
		msgs := make([]string, 0, len(r.Errors))
		for _, e := range r.Errors {
			msgs = append(msgs, e.Message)
		}
		return nil, fmt.Errorf("lesswrong: graphql: %s", strings.Join(msgs, "; "))
	}
	if r.Data == nil || r.Data.Posts == nil || r.Data.Posts.Results == nil {
		return nil, errors.New("lesswrong: response has no data.posts.results")
	}
	items := make([]model.Item, 0, len(r.Data.Posts.Results))
	for _, p := range r.Data.Posts.Results {
		if len(items) >= s.limit {
			break
		}
		title := bPlainTitle(p.Title)
		if p.ID == "" || title == "" {
			continue
		}
		it := model.Item{
			Source:        s.name,
			ExternalID:    p.ID,
			Title:         title,
			DiscussionURL: bResolveURL(s.base, p.PageURL),
			Score:         model.Unknown,
			Comments:      model.Unknown,
			PostedAt:      bParseTime(p.PostedAt),
		}
		if it.DiscussionURL == "" {
			it.DiscussionURL = s.base + "/posts/" + p.ID
		}
		if p.URL != nil {
			it.URL = bResolveURL(s.base, *p.URL)
		}
		if p.BaseScore != nil {
			it.Score = int(*p.BaseScore)
		}
		if p.CommentCount != nil {
			it.Comments = int(*p.CommentCount)
		}
		if p.User != nil {
			it.Author = strings.TrimSpace(p.User.DisplayName)
		}
		it.Rank = len(items) + 1
		items = append(items, it)
	}
	return items, nil
}
