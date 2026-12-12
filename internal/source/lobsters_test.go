package source

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/klppl/torget/internal/model"
)

const lobstersETag = `W/"abc123"`

// lobstersServer serves body at /hottest.json with an ETag and answers 304
// when the client sends it back.
func lobstersServer(t *testing.T, status int, body []byte) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/hottest.json" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("If-None-Match") == lobstersETag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", lobstersETag)
		w.Header().Set("Last-Modified", "Sat, 12 Dec 2026 08:00:00 GMT")
		w.WriteHeader(status)
		w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func lobstersFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func lobstersFetch(t *testing.T, srv *httptest.Server, cfg Config, st State) ([]model.Item, State, error) {
	t.Helper()
	cfg.Kind = "lobsters"
	cfg.URL = srv.URL + "/"
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return s.Fetch(context.Background(), srv.Client(), st)
}

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	ts, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return ts
}

func checkRanks(t *testing.T, items []model.Item, source string) {
	t.Helper()
	for i, it := range items {
		if it.Rank != i+1 {
			t.Errorf("item %d: rank %d", i, it.Rank)
		}
		if it.Source != source {
			t.Errorf("item %d: source %q, want %q", i, it.Source, source)
		}
	}
}

func TestLobstersFetch(t *testing.T) {
	srv := lobstersServer(t, 200, lobstersFixture(t, "lobsters_hottest.json"))
	items, st, err := lobstersFetch(t, srv, Config{Name: "lobsters"}, State{})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 25 {
		t.Fatalf("got %d items, want 25", len(items))
	}
	checkRanks(t, items, "lobsters")
	want := model.Item{
		Source:        "lobsters",
		ExternalID:    "dghvwf",
		Title:         "jank is being renamed to ClojureNative",
		URL:           "https://jank-lang.org/blog/2026-12-11-clojurenative/",
		DiscussionURL: "https://lobste.rs/s/dghvwf/jank_is_being_renamed_clojurenative",
		Score:         100,
		Comments:      9,
		Rank:          1,
		Author:        "jeaye",
		PostedAt:      mustTime(t, "2026-12-11T12:09:58.861-06:00"),
	}
	if !items[0].PostedAt.Equal(want.PostedAt) {
		t.Errorf("first PostedAt %v", items[0].PostedAt)
	}
	items[0].PostedAt = want.PostedAt
	if items[0] != want {
		t.Errorf("first item\n got %+v\nwant %+v", items[0], want)
	}
	last := items[24]
	if last.ExternalID != "ezlwzo" || last.Title != "Cloudflare’s forced withdrawal of 1.1.1.1 from Belgium" ||
		last.URL != "https://blog.cloudflare.com/1111-withdrawal-from-belgium/" ||
		last.DiscussionURL != "https://lobste.rs/s/ezlwzo/cloudflare_s_forced_withdrawal_1_1_1_1_from" ||
		last.Score != 82 || last.Comments != 21 || last.Rank != 25 ||
		!last.PostedAt.Equal(mustTime(t, "2026-12-10T07:34:29.243-06:00")) {
		t.Errorf("last item: %+v", last)
	}
	self := items[17]
	if self.ExternalID != "ckfnrp" || self.Title != "What are you doing this weekend?" || self.URL != "" ||
		self.DiscussionURL != "https://lobste.rs/s/ckfnrp/what_are_you_doing_this_weekend" || self.Comments != 35 {
		t.Errorf("self-post: %+v", self)
	}

	// ETag round-trip: the state comes back and a repeat fetch gets 304.
	if st.ETag != lobstersETag || st.LastModified == "" {
		t.Fatalf("state not recorded: %+v", st)
	}
	_, st2, err := lobstersFetch(t, srv, Config{Name: "lobsters"}, st)
	if !errors.Is(err, ErrNotModified) {
		t.Fatalf("want ErrNotModified, got %v", err)
	}
	if st2 != st {
		t.Errorf("state changed on 304: %+v", st2)
	}
}

func TestLobstersTildeNews(t *testing.T) {
	srv := lobstersServer(t, 200, lobstersFixture(t, "tildenews_hottest.json"))
	items, _, err := lobstersFetch(t, srv, Config{Name: "tildenews"}, State{})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 25 {
		t.Fatalf("got %d items, want 25", len(items))
	}
	checkRanks(t, items, "tildenews")
	first := items[0]
	if first.ExternalID != "52gqwo" || first.Title != "GitLab Pushes a Prompt Injection to Every Instance" ||
		first.URL != "https://blog.dera.page/posts/gitlab-pushes-a-prompt-injection-to-every-instance/" ||
		first.DiscussionURL != "https://tilde.news/s/52gqwo/gitlab_pushes_prompt_injection_every" ||
		first.Score != 3 || first.Comments != 2 || first.Author != "yalla" ||
		!first.PostedAt.Equal(mustTime(t, "2026-12-11T09:21:47-06:00")) {
		t.Errorf("first item: %+v", first)
	}
	last := items[24]
	if last.ExternalID != "l1ac1m" || last.URL != "https://www.youtube.com/watch?v=oj3xA28N60I" ||
		last.Score != 1 || last.Comments != 0 || last.Rank != 25 ||
		!last.PostedAt.Equal(mustTime(t, "2026-10-24T11:39:42-05:00")) {
		t.Errorf("last item: %+v", last)
	}
	// The tilde.news fixture has no text posts; self-posts are covered by
	// TestLobstersFetch and TestLobstersOddInput.
}

func TestLobstersLimit(t *testing.T) {
	srv := lobstersServer(t, 200, lobstersFixture(t, "lobsters_hottest.json"))
	items, _, err := lobstersFetch(t, srv, Config{Name: "lobsters", Limit: 5}, State{})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 5 || items[4].ExternalID != "w2b0wx" || items[4].Rank != 5 {
		t.Fatalf("got %d items: %+v", len(items), items)
	}
}

func TestLobstersErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		body   string
	}{
		"500":       {500, "oops"},
		"malformed": {200, `[{"short_id":`},
		"object":    {200, `{"error":"nope"}`},
		"html":      {200, `<html>maintenance</html>`},
	} {
		t.Run(name, func(t *testing.T) {
			srv := lobstersServer(t, tc.status, []byte(tc.body))
			if _, _, err := lobstersFetch(t, srv, Config{Name: "lobsters"}, State{}); err == nil {
				t.Fatal("want error")
			}
		})
	}
}

func TestLobstersOddInput(t *testing.T) {
	body := `[
		{"short_id":"a1","title":"Text &amp; talk","url":"","score":null,"comment_count":null,"created_at":"bogus","submitter_user":{"username":"old"}},
		{"short_id":"","title":"no id"},
		{"short_id":"b2","title":null},
		{"short_id":"c3","title":"Minimal","url":null,"submitter_user":null}
	]`
	srv := lobstersServer(t, 200, []byte(body))
	items, _, err := lobstersFetch(t, srv, Config{Name: "lobsters"}, State{})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("got %d items: %+v", len(items), items)
	}
	a := items[0]
	if a.Title != "Text & talk" || a.URL != "" || a.Score != model.Unknown || a.Comments != model.Unknown ||
		a.Author != "old" || !a.PostedAt.IsZero() || a.DiscussionURL != srv.URL+"/s/a1" || a.Rank != 1 {
		t.Errorf("odd item: %+v", a)
	}
	if c := items[1]; c.ExternalID != "c3" || c.Rank != 2 || c.Author != "" {
		t.Errorf("minimal item: %+v", c)
	}

	srv = lobstersServer(t, 200, []byte(`[]`))
	items, _, err = lobstersFetch(t, srv, Config{Name: "lobsters"}, State{})
	if err != nil || len(items) != 0 {
		t.Fatalf("empty: %v %v", items, err)
	}
}
