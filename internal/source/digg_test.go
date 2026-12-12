package source

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/klppl/torget/internal/model"
)

func TestDiggFixture(t *testing.T) {
	srv := bServe(t, "/news-sitemap.xml", "application/xml", bFixture(t, "digg_news_sitemap.xml"))
	s := bNew(t, Config{Name: "digg-news", Kind: "digg", URL: srv.URL})
	if s.Name() != "digg-news" {
		t.Fatalf("Name() = %q", s.Name())
	}
	items, st, err := s.Fetch(context.Background(), srv.Client(), State{})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 50 {
		t.Fatalf("got %d items, want default 50", len(items))
	}
	bCheckRanks(t, items)
	want := model.Item{
		Source:        "digg-news",
		ExternalID:    "swd08o0t",
		Title:         "Bloomberg: 286 of 429 Texas data center projects seeking grid connections lack customers",
		DiscussionURL: "https://digg.com/tech/swd08o0t",
		Score:         model.Unknown,
		Comments:      model.Unknown,
		Rank:          1,
		PostedAt:      bTime(t, "2026-12-12T08:05:59.382Z"),
		TitleOnly:     true,
	}
	if items[0] != want {
		t.Errorf("first item\n got %+v\nwant %+v", items[0], want)
	}
	if items[1].Title != "X posts mock Fury's performance and a 114-114 scorecard" {
		t.Errorf("entity decoding: %q", items[1].Title)
	}
	last := items[49]
	if last.ExternalID != "ziiwgj13" || last.Title != "Kings say Tyler Toffoli’s 1,000-game gifts include an Alaska cruise" ||
		!last.PostedAt.Equal(bTime(t, "2026-12-12T03:41:37.719Z")) {
		t.Errorf("last item: %+v", last)
	}
	for _, it := range items {
		if it.URL != "" || !it.TitleOnly || it.Score != model.Unknown || it.Comments != model.Unknown {
			t.Errorf("%s: %+v", it.ExternalID, it)
		}
	}

	_, st2, err := s.Fetch(context.Background(), srv.Client(), st)
	if !errors.Is(err, ErrNotModified) {
		t.Fatalf("conditional fetch: err = %v, want ErrNotModified", err)
	}
	if st2 != st {
		t.Errorf("state changed on 304: %+v", st2)
	}
	_, _, err = s.Fetch(context.Background(), srv.Client(), State{LastModified: st.LastModified})
	if !errors.Is(err, ErrNotModified) {
		t.Fatalf("If-Modified-Since: err = %v, want ErrNotModified", err)
	}
}

func TestDiggLimit(t *testing.T) {
	srv := bServe(t, "/news-sitemap.xml", "application/xml", bFixture(t, "digg_news_sitemap.xml"))
	for _, tc := range []struct{ limit, want int }{{3, 3}, {60, 60}, {500, 60}} {
		s := bNew(t, Config{Name: "d", Kind: "digg", URL: srv.URL, Limit: tc.limit})
		items, _, err := s.Fetch(context.Background(), srv.Client(), State{})
		if err != nil {
			t.Fatal(err)
		}
		if len(items) != tc.want {
			t.Errorf("limit %d: got %d items, want %d", tc.limit, len(items), tc.want)
		}
	}
}

const diggHead = `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9" xmlns:news="http://www.google.com/schemas/sitemap-news/0.9">`

func diggEntry(loc, date, title string) string {
	return `<url><loc>` + loc + `</loc><news:news><news:publication><news:name>Digg</news:name></news:publication>` +
		`<news:publication_date>` + date + `</news:publication_date><news:title>` + title + `</news:title></news:news></url>`
}

// The decoder must stop after limit entries: garbage after them is never read.
func TestDiggEarlyStop(t *testing.T) {
	body := diggHead +
		diggEntry("https://digg.com/tech/aaa", "2026-12-12T08:00:00Z", "One") +
		diggEntry("https://digg.com/tech/bbb/", "2026-12-12T07:00:00+01:00", "Two &amp;amp; three") +
		"<url><loc>broken</loc><<<< not xml"
	s := &digg{name: "d", base: "https://digg.com", limit: 2}
	items, err := s.parse([]byte(body))
	if err != nil {
		t.Fatalf("limit 2 should stop before the garbage: %v", err)
	}
	if len(items) != 2 || items[1].ExternalID != "bbb" || items[1].Title != "Two & three" ||
		!items[1].PostedAt.Equal(bTime(t, "2026-12-12T06:00:00Z")) {
		t.Errorf("items: %+v", items)
	}
	s.limit = 50
	if _, err := s.parse([]byte(body)); err == nil {
		t.Error("reading past the entries into garbage should fail")
	}
}

func TestDiggOddInput(t *testing.T) {
	body := diggHead +
		diggEntry("", "2026-12-12T08:00:00Z", "no loc") +
		diggEntry("https://digg.com/tech/x1", "", "") +
		diggEntry("https://digg.com/world/x2", "yesterday", "  Spaced\n  title ") +
		`<extra><url><loc>https://digg.com/nested/no</loc></url></extra>` +
		`</urlset>`
	s := &digg{name: "d", base: "https://digg.com", limit: 50}
	items, err := s.parse([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("got %d items, want 1: %+v", len(items), items)
	}
	if it := items[0]; it.Title != "Spaced title" || it.Rank != 1 || !it.PostedAt.IsZero() || it.ExternalID != "x2" {
		t.Errorf("item: %+v", it)
	}

	empty := diggHead + `</urlset>`
	if items, err := s.parse([]byte(empty)); err != nil || len(items) != 0 {
		t.Errorf("empty urlset: %v %v", items, err)
	}
}

func TestDiggErrors(t *testing.T) {
	srv := bStatusServer(t, http.StatusInternalServerError)
	s := bNew(t, Config{Name: "d", Kind: "digg", URL: srv.URL})
	if _, _, err := s.Fetch(context.Background(), srv.Client(), State{}); err == nil || errors.Is(err, ErrNotModified) {
		t.Errorf("HTTP 500: err = %v", err)
	}
	for name, body := range map[string]string{
		"html":      "<html><body>blocked</body></html>",
		"empty":     "",
		"truncated": diggHead + `<url><loc>https://digg.com/a/b</loc><news:news><news:title>x`,
		"index":     `<sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9"></sitemapindex>`,
		"json":      `{"error":"nope"}`,
	} {
		srv := bServe(t, "/news-sitemap.xml", "application/xml", []byte(body))
		s := bNew(t, Config{Name: "d", Kind: "digg", URL: srv.URL})
		if _, _, err := s.Fetch(context.Background(), srv.Client(), State{}); err == nil {
			t.Errorf("%s: want error", name)
		} else if !strings.HasPrefix(err.Error(), "digg:") {
			t.Errorf("%s: error lacks context: %v", name, err)
		}
	}
}
