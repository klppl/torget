package source

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/klppl/torget/internal/model"
)

// hnServer serves the Algolia search and Firebase topstories fixtures with
// the given status codes. A non-empty algoliaBody replaces the fixture.
func hnServer(t *testing.T, algolia, top int, algoliaBody string) *httptest.Server {
	t.Helper()
	alg, err := os.ReadFile("testdata/hn_algolia.json")
	if err != nil {
		t.Fatal(err)
	}
	ts, err := os.ReadFile("testdata/hn_topstories.json")
	if err != nil {
		t.Fatal(err)
	}
	if algoliaBody != "" {
		alg = []byte(algoliaBody)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/search":
			if q := r.URL.Query(); q.Get("tags") != "front_page" || q.Get("hitsPerPage") != "50" {
				t.Errorf("unexpected algolia query %q", r.URL.RawQuery)
			}
			w.WriteHeader(algolia)
			w.Write(alg)
		case "/v0/topstories.json":
			w.WriteHeader(top)
			if top == http.StatusOK {
				w.Write(ts)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func hnFetch(t *testing.T, srv *httptest.Server, cfg Config) ([]model.Item, error) {
	t.Helper()
	cfg.Kind = "hn"
	cfg.URL = srv.URL
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	s.(*hn).topBase = srv.URL
	items, _, err := s.Fetch(context.Background(), srv.Client(), State{})
	return items, err
}

func TestHNFetch(t *testing.T) {
	srv := hnServer(t, 200, 200, "")
	items, err := hnFetch(t, srv, Config{Name: "hackernews"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 30 { // 31 hits, default limit 30
		t.Fatalf("got %d items, want 30", len(items))
	}
	// Topstories order first (99999999 is not among the hits), then the
	// rest by points.
	wantIDs := []string{"50857431", "50852005", "50859578", "50854831", "50856761", "50852427"}
	for i, id := range wantIDs {
		if items[i].ExternalID != id {
			t.Errorf("item %d: id %s, want %s", i, items[i].ExternalID, id)
		}
	}
	for i, it := range items {
		if it.Rank != i+1 {
			t.Errorf("item %d: rank %d", i, it.Rank)
		}
		if it.Source != "hackernews" {
			t.Errorf("item %d: source %q", i, it.Source)
		}
	}
	want := model.Item{
		Source:        "hackernews",
		ExternalID:    "50857431",
		Title:         "GPT-6.3 Astra",
		URL:           "https://openai.com/index/introducing-gpt-6-3-astra/",
		DiscussionURL: "https://news.ycombinator.com/item?id=50857431",
		Score:         1388,
		Comments:      766,
		Rank:          1,
		Author:        "sfkgtbor",
		PostedAt:      time.Unix(1797015468, 0).UTC(),
	}
	if items[0] != want {
		t.Errorf("first item\n got %+v\nwant %+v", items[0], want)
	}
	ask := items[3]
	if ask.Title != "Ask HN: Technical books for learning AI?" || ask.URL != "" || ask.Rank != 4 {
		t.Errorf("self-post: %+v", ask)
	}
	if ask.DiscussionURL != "https://news.ycombinator.com/item?id=50854831" {
		t.Errorf("self-post discussion URL %q", ask.DiscussionURL)
	}
	last := items[29]
	if last.ExternalID != "50862399" || last.Title != "Show HN: RDUI – Reaction Diffusion Sandbox (WebGPU)" ||
		last.URL != "https://rdui.app" || last.Score != 6 || last.Comments != 0 || last.Rank != 30 {
		t.Errorf("last item: %+v", last)
	}
}

func TestHNLimit(t *testing.T) {
	srv := hnServer(t, 200, 200, "")
	items, err := hnFetch(t, srv, Config{Name: "hn", Limit: 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 || items[2].ExternalID != "50859578" || items[2].Rank != 3 {
		t.Fatalf("got %d items: %+v", len(items), items)
	}
}

func TestHNTopstoriesFailureFallsBackToPoints(t *testing.T) {
	srv := hnServer(t, 200, http.StatusInternalServerError, "")
	items, err := hnFetch(t, srv, Config{Name: "hn"})
	if err != nil {
		t.Fatalf("topstories failure should not be an error: %v", err)
	}
	if len(items) != 30 {
		t.Fatalf("got %d items", len(items))
	}
	if items[0].ExternalID != "50852005" || items[0].Score != 1967 || items[0].Rank != 1 {
		t.Errorf("first item: %+v", items[0])
	}
	for i := 1; i < len(items); i++ {
		if items[i].Score > items[i-1].Score {
			t.Errorf("not in points order at %d", i)
		}
	}
}

func TestHNAlgoliaErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		body   string
	}{
		"500":       {500, "oops"},
		"malformed": {200, `{"hits": [`},
		"wrong":     {200, `[1,2,3]`},
		"no hits":   {200, `{"nbHits": 0}`},
	} {
		t.Run(name, func(t *testing.T) {
			srv := hnServer(t, tc.status, 200, tc.body)
			if _, err := hnFetch(t, srv, Config{Name: "hn"}); err == nil {
				t.Fatal("want error")
			}
		})
	}
}

func TestHNOddInput(t *testing.T) {
	body := `{"hits":[
		{"objectID":"1","title":"Nulls &amp; gaps","url":null,"points":null,"num_comments":null,"created_at_i":null,"author":null},
		{"objectID":"","title":"no id"},
		{"objectID":"2"},
		{"objectID":"3","title":"ok","url":"https://example.com/","points":5}
	]}`
	srv := hnServer(t, 200, http.StatusNotFound, body)
	items, err := hnFetch(t, srv, Config{Name: "hn"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("got %d items: %+v", len(items), items)
	}
	if items[0].ExternalID != "3" || items[1].ExternalID != "1" {
		t.Errorf("order: %+v", items)
	}
	n := items[1]
	if n.Title != "Nulls & gaps" || n.Score != model.Unknown || n.Comments != model.Unknown || !n.PostedAt.IsZero() || n.URL != "" {
		t.Errorf("null item: %+v", n)
	}

	srv = hnServer(t, 200, 200, `{"hits":[]}`)
	items, err = hnFetch(t, srv, Config{Name: "hn"})
	if err != nil || len(items) != 0 {
		t.Fatalf("empty hits: %v %v", items, err)
	}
}

func TestNewBuildsKinds(t *testing.T) {
	for _, kind := range []string{"hn", "lobsters", "tildes"} {
		s, err := New(Config{Kind: kind})
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		if s.Name() != kind {
			t.Errorf("%s: default name %q", kind, s.Name())
		}
		s, err = New(Config{Kind: kind, Name: "custom"})
		if err != nil || s.Name() != "custom" {
			t.Errorf("%s: name not propagated: %v", kind, err)
		}
	}
}
