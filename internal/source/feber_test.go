package source

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/klppl/torget/internal/model"
)

// Test helpers shared by the LessWrong, Feber and Digg tests.

func bFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// bServe serves body at path with the given content type. Any other path
// is 404. Requests with If-None-Match "etag-1" or If-Modified-Since equal
// to the served Last-Modified get 304.
func bServe(t *testing.T, path, ctype string, body []byte) *httptest.Server {
	t.Helper()
	const lastMod = "Sat, 12 Dec 2026 08:00:00 GMT"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != path {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("If-None-Match") == `"etag-1"` || r.Header.Get("If-Modified-Since") == lastMod {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", ctype)
		w.Header().Set("ETag", `"etag-1"`)
		w.Header().Set("Last-Modified", lastMod)
		w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func bStatusServer(t *testing.T, code int) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", code)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func bNew(t *testing.T, cfg Config) Source {
	t.Helper()
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func bCheckRanks(t *testing.T, items []model.Item) {
	t.Helper()
	for i, it := range items {
		if it.Rank != i+1 {
			t.Errorf("item %d: rank %d", i, it.Rank)
		}
	}
}

func bTime(t *testing.T, s string) time.Time {
	t.Helper()
	tm, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		t.Fatal(err)
	}
	return tm
}

func TestFeberFixture(t *testing.T) {
	srv := bServe(t, "/rss/", "application/rss+xml", bFixture(t, "feber.rss"))
	s := bNew(t, Config{Name: "feber-se", Kind: "feber", URL: srv.URL + "/"})
	if s.Name() != "feber-se" {
		t.Fatalf("Name() = %q", s.Name())
	}
	items, st, err := s.Fetch(context.Background(), srv.Client(), State{})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 30 {
		t.Fatalf("got %d items, want 30", len(items))
	}
	if st.ETag != `"etag-1"` || st.LastModified == "" {
		t.Errorf("state not recorded: %+v", st)
	}
	bCheckRanks(t, items)
	want := model.Item{
		Source:        "feber-se",
		ExternalID:    "500755",
		Title:         "YouTube testar flera tumnaglar per video",
		URL:           "https://feber.se/internet/youtube-testar-flera-tumnaglar-per-video/500755/?utm_source=rss&utm_medium=feed",
		DiscussionURL: "https://feber.se/internet/youtube-testar-flera-tumnaglar-per-video/500755/",
		Score:         model.Unknown,
		Comments:      model.Unknown,
		Rank:          1,
		Author:        "Frode Wikesjö",
		PostedAt:      bTime(t, "2026-12-12T08:00:00Z"),
	}
	if items[0] != want {
		t.Errorf("first item\n got %+v\nwant %+v", items[0], want)
	}
	last := items[29]
	if last.ExternalID != "500713" || last.Title != "Injustice 3 offentliggjort" ||
		!last.PostedAt.Equal(bTime(t, "2026-12-11T13:00:00Z")) || last.Rank != 30 {
		t.Errorf("last item: %+v", last)
	}
	for _, it := range items {
		if it.Score != model.Unknown || it.Comments != model.Unknown || it.TitleOnly {
			t.Errorf("%s: score %d comments %d titleOnly %v", it.ExternalID, it.Score, it.Comments, it.TitleOnly)
		}
		if it.Source != "feber-se" || it.URL == "" || it.DiscussionURL == "" || it.PostedAt.IsZero() {
			t.Errorf("incomplete item %+v", it)
		}
	}

	// Conditional GET with the returned state.
	_, st2, err := s.Fetch(context.Background(), srv.Client(), st)
	if !errors.Is(err, ErrNotModified) {
		t.Fatalf("second fetch: err = %v, want ErrNotModified", err)
	}
	if st2 != st {
		t.Errorf("state changed on 304: %+v", st2)
	}
	_, _, err = s.Fetch(context.Background(), srv.Client(), State{LastModified: st.LastModified})
	if !errors.Is(err, ErrNotModified) {
		t.Fatalf("If-Modified-Since fetch: err = %v, want ErrNotModified", err)
	}
}

func TestFeberLimitAndDefaults(t *testing.T) {
	srv := bServe(t, "/rss/", "application/rss+xml", bFixture(t, "feber.rss"))
	s := bNew(t, Config{Name: "f", Kind: "feber", URL: srv.URL, Limit: 5})
	items, _, err := s.Fetch(context.Background(), srv.Client(), State{})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 5 || items[4].Rank != 5 {
		t.Fatalf("limit 5: got %d items", len(items))
	}
}

const feberOdd = `<?xml version="1.0" encoding="utf-8"?>
<rss version="2.0" xmlns:dc="http://purl.org/dc/elements/1.1/"><channel>
<item>
  <title><![CDATA[Apple &amp; Google: &quot;n&auml;sta&quot; steg]]></title>
  <link>https://feber.se/mobil/apple-google/12345/?utm_source=rss&amp;utm_medium=feed</link>
  <dc:creator>Anna</dc:creator>
  <pubDate>Sat, 12 Dec 2026 09:15:00 +0100</pubDate>
  <guid isPermaLink="false">https://feber.se/mobil/apple-google/12345/?utm_source=rss</guid>
</item>
<item>
  <title>Utan id</title>
  <link>https://feber.se/special/sida/?utm_source=rss</link>
  <pubDate>not a date</pubDate>
  <guid>https://feber.se/special/sida/?utm_source=rss</guid>
</item>
<item><title></title><link>https://feber.se/x/1/</link></item>
</channel></rss>`

func TestFeberOddInput(t *testing.T) {
	s := &feber{name: "f", base: "https://feber.se", limit: 30}
	items, err := s.parse([]byte(feberOdd))
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("got %d items, want 2 (empty title skipped)", len(items))
	}
	a := items[0]
	if a.Title != `Apple & Google: "nästa" steg` {
		t.Errorf("title %q", a.Title)
	}
	if a.DiscussionURL != a.URL {
		t.Errorf("missing comments should fall back to link: %q", a.DiscussionURL)
	}
	if a.ExternalID != "12345" {
		t.Errorf("id %q", a.ExternalID)
	}
	if !a.PostedAt.Equal(bTime(t, "2026-12-12T08:15:00Z")) {
		t.Errorf("RFC 1123Z date: %v", a.PostedAt)
	}
	b := items[1]
	if b.ExternalID != "https://feber.se/special/sida/" {
		t.Errorf("id without number: %q", b.ExternalID)
	}
	if !b.PostedAt.IsZero() || b.Author != "" || b.Rank != 2 {
		t.Errorf("second item: %+v", b)
	}
}

func TestFeberErrors(t *testing.T) {
	srv := bStatusServer(t, http.StatusInternalServerError)
	s := bNew(t, Config{Name: "f", Kind: "feber", URL: srv.URL})
	if _, _, err := s.Fetch(context.Background(), srv.Client(), State{}); err == nil || errors.Is(err, ErrNotModified) {
		t.Errorf("HTTP 500: err = %v", err)
	}
	for name, body := range map[string]string{
		"html":       "<html><body>hi</body></html>",
		"truncated":  "<rss><channel><item><title>x",
		"empty":      "",
		"no channel": "<rss version=\"2.0\"></rss>",
		"garbage":    "\x00\x01not xml",
	} {
		srv := bServe(t, "/rss/", "application/rss+xml", []byte(body))
		s := bNew(t, Config{Name: "f", Kind: "feber", URL: srv.URL})
		if _, _, err := s.Fetch(context.Background(), srv.Client(), State{}); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}
