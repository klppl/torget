package source

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/klppl/torget/internal/model"
)

func tildesServer(t *testing.T, status int, body []byte) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/topics.atom" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/atom+xml")
		w.WriteHeader(status)
		w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func tildesFetch(t *testing.T, body []byte, cfg Config) ([]model.Item, error) {
	t.Helper()
	srv := tildesServer(t, 200, body)
	cfg.Kind = "tildes"
	cfg.URL = srv.URL
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	items, _, err := s.Fetch(context.Background(), srv.Client(), State{})
	return items, err
}

func tildesFixture(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/tildes_topics.atom")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestTildesFetch(t *testing.T) {
	items, err := tildesFetch(t, tildesFixture(t), Config{Name: "tildes"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 30 { // 50 entries, default limit 30
		t.Fatalf("got %d items, want 30", len(items))
	}
	checkRanks(t, items, "tildes")
	for i := 1; i < len(items); i++ {
		a, b := items[i-1], items[i]
		if b.Score > a.Score || (b.Score == a.Score && b.PostedAt.After(a.PostedAt)) {
			t.Errorf("items %d,%d out of order: %d@%v, %d@%v", i-1, i, a.Score, a.PostedAt, b.Score, b.PostedAt)
		}
	}
	want := model.Item{
		Source:        "tildes",
		ExternalID:    "1x9t",
		Title:         "Cloudflare will block 1.1.1.1 in Belgium",
		URL:           "https://blog.cloudflare.com/1111-withdrawal-from-belgium/",
		DiscussionURL: "https://tildes.net/~tech/1x9t/cloudflare_will_block_1_1_1_1_in_belgium",
		Score:         49,
		Comments:      11,
		Rank:          1,
		Author:        "skybrian",
		PostedAt:      mustTime(t, "2026-12-10T23:31:06Z"),
	}
	if items[0] != want {
		t.Errorf("first item\n got %+v\nwant %+v", items[0], want)
	}
	// Ties on votes: newer first.
	if items[7].ExternalID != "1xa4" || items[8].ExternalID != "1xa2" || items[9].ExternalID != "1x9y" {
		t.Errorf("tie order: %s %s %s", items[7].ExternalID, items[8].ExternalID, items[9].ExternalID)
	}
	if items[7].Title != "Punch the Monkey dies at Japan's Ichikawa zoo" {
		t.Errorf("entity decoding: %q", items[7].Title)
	}
	if items[9].Title != "The Simpsons: Hit & Run | Announce trailer" {
		t.Errorf("entity decoding: %q", items[9].Title)
	}
	// Text topic: alternate link equals the id.
	self := items[5]
	if self.ExternalID != "1xaj" || self.URL != "" || self.Score != 26 || self.Comments != 3 ||
		self.DiscussionURL != "https://tildes.net/~talk/1xaj/my_15_year_old_came_out_as_a_girl" {
		t.Errorf("self-post: %+v", self)
	}
	last := items[29]
	if last.ExternalID != "1x9z" || last.URL != "" || last.Score != 7 || last.Comments != 5 || last.Rank != 30 ||
		last.Title != "Offbeat Fridays – The thread where offbeat headlines become front page news" ||
		!last.PostedAt.Equal(mustTime(t, "2026-12-11T04:29:21Z")) {
		t.Errorf("last item: %+v", last)
	}
}

func TestTildesAllEntriesAndEntities(t *testing.T) {
	items, err := tildesFetch(t, tildesFixture(t), Config{Name: "t", Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 50 {
		t.Fatalf("got %d items, want 50", len(items))
	}
	var iceland *model.Item
	for i := range items {
		if items[i].ExternalID == "1xam" {
			iceland = &items[i]
		}
		if strings.Contains(items[i].Title, "&#") || strings.Contains(items[i].Title, "&amp;") {
			t.Errorf("undecoded title %q", items[i].Title)
		}
	}
	if iceland == nil {
		t.Fatal("1xam missing")
	}
	if !strings.Contains(iceland.Title, "Iceland's cricket") || iceland.Score != 0 || iceland.Comments != 0 ||
		iceland.URL != "https://www.reuters.com/sports/cricket/lava-shards-volcanic-ashes-icelands-cricket-ambitions-are-no-joke-2026-12-11/" ||
		iceland.Author != "mycketforvirrad" {
		t.Errorf("iceland: %+v", iceland)
	}
	// The Advent of Code post has a body before the footer; its counts come
	// from the footer.
	for _, it := range items {
		if it.ExternalID == "1xak" && (it.Score != 1 || it.Comments != 1 || it.URL != "") {
			t.Errorf("day 12: %+v", it)
		}
	}
}

func TestTildesLimit(t *testing.T) {
	items, err := tildesFetch(t, tildesFixture(t), Config{Name: "tildes", Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].ExternalID != "1x9t" || items[1].ExternalID != "1x9w" || items[1].Rank != 2 {
		t.Fatalf("got %+v", items)
	}
}

func TestTildesOddInput(t *testing.T) {
	feed := `<?xml version="1.0"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <entry>
    <title>No counts</title>
    <id>https://tildes.net/~test/1a/no_counts</id>
    <link href="https://example.com/a"/>
    <content type="html">just text</content>
    <published>2026-12-01T10:00:00Z</published>
    <updated>2026-12-05T10:00:00Z</updated>
  </entry>
  <entry>
    <title>Odd id</title>
    <id>urn:x</id>
    <link rel="alternate" href="urn:x"/>
    <updated>garbage</updated>
    <content type="html">&lt;p&gt;Votes: 3&lt;/p&gt;</content>
  </entry>
  <entry><title></title><id>https://tildes.net/~x/2b/empty</id></entry>
  <entry><title>No id</title></entry>
</feed>`
	items, err := tildesFetch(t, []byte(feed), Config{Name: "tildes"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("got %d items: %+v", len(items), items)
	}
	odd, nc := items[0], items[1]
	if odd.ExternalID != "urn:x" || odd.Score != 3 || odd.Comments != model.Unknown || odd.URL != "" || !odd.PostedAt.IsZero() {
		t.Errorf("odd: %+v", odd)
	}
	if nc.ExternalID != "1a" || nc.Score != model.Unknown || nc.URL != "https://example.com/a" ||
		!nc.PostedAt.Equal(mustTime(t, "2026-12-01T10:00:00Z")) {
		t.Errorf("no counts (published preferred): %+v", nc)
	}

	items, err = tildesFetch(t, []byte(`<feed xmlns="http://www.w3.org/2005/Atom"></feed>`), Config{Name: "tildes"})
	if err != nil || len(items) != 0 {
		t.Fatalf("empty feed: %v %v", items, err)
	}
}

func TestTildesErrors(t *testing.T) {
	for name, body := range map[string]string{
		"malformed": `<feed><entry><title>x</ti`,
		"empty":     ``,
		"rss":       `<rss><channel></channel></rss>`,
		"json":      `{"feed": []}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := tildesFetch(t, []byte(body), Config{Name: "tildes"}); err == nil {
				t.Fatal("want error")
			}
		})
	}
	srv := tildesServer(t, 500, []byte("oops"))
	s, _ := New(Config{Kind: "tildes", URL: srv.URL})
	if _, _, err := s.Fetch(context.Background(), srv.Client(), State{}); err == nil {
		t.Fatal("500: want error")
	}
}
