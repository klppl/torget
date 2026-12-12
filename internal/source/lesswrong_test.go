package source

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/klppl/torget/internal/model"
)

// lwServer checks the GraphQL request and answers with body.
func lwServer(t *testing.T, body []byte, gotQuery *string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/graphql" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodPost {
			t.Errorf("method %s, want POST", r.Method)
		}
		if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
			t.Errorf("content type %q", r.Header.Get("Content-Type"))
		}
		raw, _ := io.ReadAll(r.Body)
		var req struct {
			Query string `json:"query"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			t.Errorf("request body is not JSON: %v: %s", err, raw)
		}
		if gotQuery != nil {
			*gotQuery = req.Query
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestLessWrongFixture(t *testing.T) {
	var q string
	srv := lwServer(t, bFixture(t, "lesswrong_frontpage.json"), &q)
	s := bNew(t, Config{Name: "lw", Kind: "lesswrong", URL: srv.URL})
	if s.Name() != "lw" {
		t.Fatalf("Name() = %q", s.Name())
	}
	in := State{ETag: "keep", LastModified: "me"}
	items, st, err := s.Fetch(context.Background(), srv.Client(), in)
	if err != nil {
		t.Fatal(err)
	}
	if st != in {
		t.Errorf("state changed: %+v", st)
	}
	if !strings.Contains(q, `view:"frontpage"`) || !strings.Contains(q, "limit:30") {
		t.Errorf("query %q lacks frontpage view or default limit", q)
	}
	if len(items) != 30 {
		t.Fatalf("got %d items, want 30", len(items))
	}
	bCheckRanks(t, items)

	want := model.Item{
		Source:        "lw",
		ExternalID:    "rQBfzgSzpma5RoP5h",
		Title:         "The 2025 LessWrong Annual Review",
		DiscussionURL: "https://www.lesswrong.com/posts/rQBfzgSzpma5RoP5h/the-2025-lesswrong-annual-review-1",
		Score:         95,
		Comments:      29,
		Rank:          1,
		Author:        "Raemon",
		PostedAt:      bTime(t, "2026-12-03T21:11:55.726Z"),
	}
	if items[0] != want {
		t.Errorf("first item\n got %+v\nwant %+v", items[0], want)
	}
	link := items[6]
	if link.ExternalID != "eSy2u8CHaXKtRaQXH" || link.URL != "https://hgreer.com/Pleccative/" ||
		link.Score != 35 || link.Comments != 4 || link.Author != "Hastings" || link.Rank != 7 {
		t.Errorf("link post: %+v", link)
	}
	last := items[29]
	if last.ExternalID != "vJ3ohbbGSvGsAGT2J" || last.URL != "" || last.Score != 72 || last.Comments != 8 ||
		!last.PostedAt.Equal(bTime(t, "2026-12-08T17:41:49.806Z")) {
		t.Errorf("last item: %+v", last)
	}
	links := 0
	for _, it := range items {
		if it.URL != "" {
			links++
		}
		if it.DiscussionURL == "" || it.Source != "lw" {
			t.Errorf("incomplete item %+v", it)
		}
	}
	if links != 7 {
		t.Errorf("got %d link posts, want 7", links)
	}
}

func TestLessWrongLimit(t *testing.T) {
	var q string
	srv := lwServer(t, bFixture(t, "lesswrong_frontpage.json"), &q)
	s := bNew(t, Config{Name: "lw", Kind: "lesswrong", URL: srv.URL + "/", Limit: 12})
	items, _, err := s.Fetch(context.Background(), srv.Client(), State{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(q, "limit:12") {
		t.Errorf("query %q does not carry limit 12", q)
	}
	// The server ignores the limit here; the adapter must still honour it.
	if len(items) != 12 {
		t.Errorf("got %d items, want 12", len(items))
	}
}

func TestLessWrongOddInput(t *testing.T) {
	body := `{"data":{"posts":{"results":[
	 {"_id":"a1","title":"Tom &amp; Jerry &#8212; &quot;x&quot;","pageUrl":"/posts/a1/tom","url":"/out/rel","postedAt":"2026-12-11T10:00:00Z","baseScore":12.0,"commentCount":null,"user":null},
	 {"_id":"","title":"no id"},
	 {"_id":"b2","title":"   "},
	 {"_id":"c3","title":"Bare","pageUrl":"","url":null,"postedAt":"bogus","baseScore":null,"commentCount":3,"user":{"displayName":" Zed "}}
	]}}}`
	s := &lessWrong{name: "lw", base: "https://lw.example", limit: 30}
	items, err := s.parse([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("got %d items, want 2: %+v", len(items), items)
	}
	a := items[0]
	if a.Title != `Tom & Jerry — "x"` {
		t.Errorf("title %q", a.Title)
	}
	if a.URL != "https://lw.example/out/rel" || a.DiscussionURL != "https://lw.example/posts/a1/tom" {
		t.Errorf("relative urls: %q %q", a.URL, a.DiscussionURL)
	}
	if a.Score != 12 || a.Comments != model.Unknown || a.Author != "" {
		t.Errorf("numbers/author: %+v", a)
	}
	c := items[1]
	if c.Rank != 2 || c.URL != "" || c.DiscussionURL != "https://lw.example/posts/c3" ||
		c.Score != model.Unknown || c.Comments != 3 || c.Author != "Zed" || !c.PostedAt.IsZero() {
		t.Errorf("second item: %+v", c)
	}
}

func TestLessWrongErrors(t *testing.T) {
	srv := bStatusServer(t, http.StatusInternalServerError)
	s := bNew(t, Config{Name: "lw", Kind: "lesswrong", URL: srv.URL})
	if _, _, err := s.Fetch(context.Background(), srv.Client(), State{}); err == nil || errors.Is(err, ErrNotModified) {
		t.Errorf("HTTP 500: err = %v", err)
	}
	cases := map[string]string{
		"graphql errors": `{"errors":[{"message":"Cannot query field \"foo\""}],"data":null}`,
		"partial errors": `{"errors":[{"message":"rate limited"}],"data":{"posts":{"results":[]}}}`,
		"malformed":      `{"data":{"posts":{"results":[{"_id":`,
		"html":           `<html>cloudflare</html>`,
		"no data":        `{}`,
		"null posts":     `{"data":{"posts":null}}`,
		"wrong type":     `{"data":{"posts":{"results":{"_id":"x"}}}}`,
	}
	for name, body := range cases {
		srv := lwServer(t, []byte(body), nil)
		s := bNew(t, Config{Name: "lw", Kind: "lesswrong", URL: srv.URL})
		_, _, err := s.Fetch(context.Background(), srv.Client(), State{})
		if err == nil {
			t.Errorf("%s: want error", name)
			continue
		}
		if strings.HasPrefix(name, "graphql") && !strings.Contains(err.Error(), "Cannot query field") {
			t.Errorf("%s: error should carry the GraphQL message: %v", name, err)
		}
	}
	srv = lwServer(t, []byte(`{"data":{"posts":{"results":[]}}}`), nil)
	s = bNew(t, Config{Name: "lw", Kind: "lesswrong", URL: srv.URL})
	if items, _, err := s.Fetch(context.Background(), srv.Client(), State{}); err != nil || len(items) != 0 {
		t.Errorf("empty results: %v %v", items, err)
	}
}

func TestNewBuildsKindsB(t *testing.T) {
	for _, kind := range []string{"lesswrong", "feber", "digg"} {
		s, err := New(Config{Kind: kind})
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		if s.Name() != kind {
			t.Errorf("%s: empty Name should default to the kind, got %q", kind, s.Name())
		}
	}
	lw := bNew(t, Config{Kind: "lesswrong"}).(*lessWrong)
	fb := bNew(t, Config{Kind: "feber"}).(*feber)
	dg := bNew(t, Config{Kind: "digg"}).(*digg)
	if lw.base != "https://www.lesswrong.com" || lw.limit != 30 ||
		fb.base != "https://feber.se" || fb.limit != 30 ||
		dg.base != "https://digg.com" || dg.limit != 50 {
		t.Errorf("defaults: %+v %+v %+v", lw, fb, dg)
	}
}
