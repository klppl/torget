package canon

import (
	"net/url"
	"strings"
	"testing"

	"github.com/klppl/torget/internal/model"
)

var urlCases = []struct {
	in, want string
}{
	// --- From the recorded fixtures (internal/source/testdata) ---
	{"https://feber.se/internet/youtube-testar-flera-tumnaglar-per-video/500755/?utm_source=rss&utm_medium=feed",
		"https://feber.se/internet/youtube-testar-flera-tumnaglar-per-video/500755"},
	{"https://feber.se/spel/lite-gameplay-fran-resident-evil-veronica/500754/?utm_source=rss&amp;utm_medium=feed", // un-decoded &amp;
		"https://feber.se/spel/lite-gameplay-fran-resident-evil-veronica/500754"},
	{"https://feber.se/", "https://feber.se"},
	{"https://impidev.substack.com/p/anthropic-ceo-dario-amodei-wants", "https://impidev.substack.com/p/anthropic-ceo-dario-amodei-wants"},
	{"https://impidev.substack.com/p/anthropic-ceo-dario-amodei-wants?r=2abc&triedRedirect=true", "https://impidev.substack.com/p/anthropic-ceo-dario-amodei-wants"},
	{"https://openai.com/index/introducing-gpt-6-3-astra/", "https://openai.com/index/introducing-gpt-6-3-astra"},
	{"https://cryptography-letter.ai", "https://cryptography-letter.ai"},
	{"https://jank-lang.org/blog/2026-12-11-clojurenative/", "https://jank-lang.org/blog/2026-12-11-clojurenative"},
	{"https://www.da.vidbuchanan.co.uk/blog/sony-backdoor.html", "https://da.vidbuchanan.co.uk/blog/sony-backdoor.html"},
	{"https://www.reuters.com/sports/cricket/lava-shards-volcanic-ashes-icelands-cricket-ambitions-are-no-joke-2026-12-11/",
		"https://reuters.com/sports/cricket/lava-shards-volcanic-ashes-icelands-cricket-ambitions-are-no-joke-2026-12-11"},
	{"https://en.wikipedia.org/wiki/Biological_soil_crust?wprov=sfla1", "https://en.wikipedia.org/wiki/Biological_soil_crust"},
	{"https://www.nytimes.com/live/2026/12/11/us/milwaukee-shooting-islamic-center?unlocked_article_code=1.XFE.zS7h.yY52nD-dBEjy",
		"https://nytimes.com/live/2026/12/11/us/milwaukee-shooting-islamic-center"},
	{"https://tildes.net/~comp.advent_of_code/1xak/day_12", "https://tildes.net/~comp.advent_of_code/1xak/day_12"},
	{"https://lobste.rs/s/abc123/jank_is_being_renamed?utm_source=feed", "https://lobste.rs/s/abc123/jank_is_being_renamed"},
	// Digg / pcmag outbound links
	{"https://www.pcmag.com/news/some-story?taid=6759a1b2c3d4e5&utm_campaign=trueanthem&utm_medium=social&utm_source=twitter",
		"https://pcmag.com/news/some-story"},
	{"https://www.pcmag.com/news/some-story?test_uuid=01iI2GpryXngy77uIpA3Y4B&taid=abc", "https://pcmag.com/news/some-story?test_uuid=01iI2GpryXngy77uIpA3Y4B"},

	// --- Scheme, host, port, userinfo, fragment, whitespace ---
	{"http://www.Example.COM/Path", "https://example.com/Path"},
	{"HTTPS://EXAMPLE.com/", "https://example.com"},
	{"  https://example.com/a \n", "https://example.com/a"},
	{"http://example.com:80/a", "https://example.com/a"},
	{"https://example.com:443/a", "https://example.com/a"},
	{"https://example.com:8080/a", "https://example.com:8080/a"},
	{"https://user:pass@example.com/a", "https://example.com/a"},
	{"https://example.com/a#section-2", "https://example.com/a"},
	{"https://example.com/a#:~:text=some%20quote", "https://example.com/a"},
	{"https://example.com./a", "https://example.com/a"},
	{"https://www.www.example.com/a", "https://example.com/a"},
	{"https://www.com/a", "https://www.com/a"},
	{"https://blog.example.com/post", "https://blog.example.com/post"},
	{"http://[::1]:8080/x", "https://[::1]:8080/x"},

	// --- IDN ---
	{"https://bücher.de/katalog", "https://xn--bcher-kva.de/katalog"},
	{"https://xn--bcher-kva.de/katalog", "https://xn--bcher-kva.de/katalog"},
	{"https://BÜCHER.de/katalog", "https://xn--bcher-kva.de/katalog"},
	{"https://www.räksmörgås.se/", "https://xn--rksmrgs-5wao1o.se"},
	{"https://münchen.de", "https://xn--mnchen-3ya.de"},

	// --- Path ---
	{"https://example.com//a///b//", "https://example.com/a/b"},
	{"https://example.com/a/b/", "https://example.com/a/b"},
	{"https://example.com/a/index.html", "https://example.com/a"},
	{"https://example.com/index.php", "https://example.com"},
	{"https://example.com/docs/index.htm", "https://example.com/docs"},
	{"https://example.com/%7Euser/x", "https://example.com/~user/x"},
	{"https://example.com/%7euser/x", "https://example.com/~user/x"},
	{"https://example.com/a%2fb", "https://example.com/a%2Fb"},
	{"https://example.com/caf%c3%a9", "https://example.com/caf%C3%A9"},
	{"https://example.com/café", "https://example.com/caf%C3%A9"},
	{"https://example.com/a b", "https://example.com/a%20b"},
	{"https://example.com/a/./b/../c", "https://example.com/a/c"},
	{"https://example.com/%41%42c", "https://example.com/ABc"},

	// --- Query ---
	{"https://example.com/a?", "https://example.com/a"},
	{"https://example.com/a?&&", "https://example.com/a"},
	{"https://example.com/a?b=2&a=1", "https://example.com/a?a=1&b=2"},
	{"https://example.com/a?x=2&a=1&x=1", "https://example.com/a?a=1&x=2&x=1"},
	{"https://example.com/a?=orphan&b=1", "https://example.com/a?b=1"},
	{"https://example.com/a?flag&b=", "https://example.com/a?b=&flag"},
	{"https://example.com/a?q=%7e%2f", "https://example.com/a?q=~%2F"},
	{"https://example.com/a?q=a b", "https://example.com/a?q=a%20b"},
	{"https://example.com/a?q=100%", "https://example.com/a?q=100%25"},
	{"https://example.com/?fbclid=IwAR0abc&gclid=xyz&msclkid=1&mc_cid=2&mc_eid=3&_hsenc=4&_hsmi=5", "https://example.com"},
	{"https://example.com/a?UTM_Source=x&ref=hn&ref_src=twsrc&igshid=1&mkt_tok=2&smid=3&share=4&id=7", "https://example.com/a?id=7"},
	{"https://example.com/a?src=rss", "https://example.com/a?src=rss"},

	// --- AMP ---
	{"https://www.google.com/amp/s/www.example.com/news/story.html", "https://example.com/news/story.html"},
	{"https://www.google.com/amp/s/example.com/news/story/amp/?utm_source=x", "https://example.com/news/story"},
	{"https://www-example-com.cdn.ampproject.org/c/s/www.example.com/news/story.amp.html", "https://example.com/news/story.html"},
	{"https://www-example-com.cdn.ampproject.org/v/s/www.example.com/news/story?amp=1", "https://example.com/news/story"},
	{"https://example.com/news/story/amp", "https://example.com/news/story"},
	{"https://example.com/news/story/amp/", "https://example.com/news/story"},
	{"https://example.com/news/story?outputType=amp&page=2", "https://example.com/news/story?page=2"},
	{"https://example.com/news/story?amp", "https://example.com/news/story"},
	{"https://example.com/amp", "https://example.com/amp"},

	// --- Mobile hosts: only known ones ---
	{"https://m.facebook.com/somepage", "https://facebook.com/somepage"},
	{"https://m.imdb.com/title/tt0111161/", "https://imdb.com/title/tt0111161"},
	{"https://m.example.com/a", "https://m.example.com/a"},
	{"https://mobile.example.com/a", "https://mobile.example.com/a"},

	// --- YouTube ---
	{"https://youtu.be/dQw4w9WgXcQ?si=abcdef", "https://youtube.com/watch?v=dQw4w9WgXcQ"},
	{"https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=42s&list=PL123&index=3&pp=ygU&feature=share", "https://youtube.com/watch?v=dQw4w9WgXcQ"},
	{"https://m.youtube.com/watch?feature=youtu.be&v=dQw4w9WgXcQ", "https://youtube.com/watch?v=dQw4w9WgXcQ"},
	{"https://www.youtube.com/shorts/dQw4w9WgXcQ?feature=share", "https://youtube.com/watch?v=dQw4w9WgXcQ"},
	{"https://www.youtube.com/embed/dQw4w9WgXcQ?autoplay=1", "https://youtube.com/watch?v=dQw4w9WgXcQ"},
	{"https://www.youtube.com/live/dQw4w9WgXcQ?si=x", "https://youtube.com/watch?v=dQw4w9WgXcQ"},
	{"https://music.youtube.com/watch?v=dQw4w9WgXcQ&list=RDAMVM", "https://youtube.com/watch?v=dQw4w9WgXcQ"},
	{"https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ", "https://youtube.com/watch?v=dQw4w9WgXcQ"},
	{"https://www.youtube.com/@SomeChannel/videos?si=abc", "https://youtube.com/@SomeChannel/videos"},
	{"https://www.youtube.com/playlist?list=PL123&si=abc", "https://youtube.com/playlist?list=PL123"},

	// --- Twitter / X ---
	{"https://twitter.com/jack/status/20?s=20&t=abc", "https://x.com/jack/status/20"},
	{"https://mobile.twitter.com/Jack/status/20", "https://x.com/jack/status/20"},
	{"https://mobile.x.com/jack/status/20", "https://x.com/jack/status/20"},
	{"https://fxtwitter.com/jack/status/20", "https://x.com/jack/status/20"},
	{"https://vxtwitter.com/jack/status/20", "https://x.com/jack/status/20"},
	{"https://nitter.net/jack/status/20#m", "https://x.com/jack/status/20"},
	{"https://x.com/jack/status/20?lang=en", "https://x.com/jack/status/20"},

	// --- GitHub ---
	{"https://github.com/Golang/Go", "https://github.com/golang/go"},
	{"https://github.com/golang/go.git", "https://github.com/golang/go"},
	{"https://github.com/golang/go/blob/master/README.md?plain=1", "https://github.com/golang/go/blob/master/README.md"},
	{"https://github.com/Golang/go?tab=readme-ov-file&utm_source=x", "https://github.com/golang/go?tab=readme-ov-file"},
	{"https://github.com/someone/amp", "https://github.com/someone/amp"},

	// --- arXiv ---
	{"https://arxiv.org/abs/2401.12345v2", "https://arxiv.org/abs/2401.12345"},
	{"https://arxiv.org/pdf/2401.12345", "https://arxiv.org/abs/2401.12345"},
	{"https://arxiv.org/pdf/2401.12345v3.pdf", "https://arxiv.org/abs/2401.12345"},
	{"http://export.arxiv.org/abs/2401.12345", "https://arxiv.org/abs/2401.12345"},
	{"https://arxiv.org/html/2401.12345v1", "https://arxiv.org/abs/2401.12345"},
	{"https://arxiv.org/abs/hep-th/9901001v1", "https://arxiv.org/abs/hep-th/9901001"},

	// --- Reddit ---
	{"https://old.reddit.com/r/golang/comments/abc123/some_title/?share_id=x", "https://reddit.com/r/golang/comments/abc123"},
	{"https://np.reddit.com/r/Golang/comments/abc123/", "https://reddit.com/r/golang/comments/abc123"},
	{"https://www.reddit.com/r/golang/comments/abc123/some_title/?utm_source=share&utm_medium=web2x", "https://reddit.com/r/golang/comments/abc123"},
	{"https://new.reddit.com/r/golang/comments/abc123/some_title/def456/", "https://reddit.com/r/golang/comments/abc123/some_title/def456"},

	// --- Wikipedia ---
	{"https://en.m.wikipedia.org/wiki/Go_(programming_language)", "https://en.wikipedia.org/wiki/Go_(programming_language)"},
	{"https://sv.m.wikipedia.org/wiki/R%C3%A4ksm%C3%B6rg%C3%A5s", "https://sv.wikipedia.org/wiki/R%C3%A4ksm%C3%B6rg%C3%A5s"},
	{"https://en.wikipedia.org/w/index.php?title=Go&oldid=123", "https://en.wikipedia.org/w?oldid=123&title=Go"},

	// --- Medium ---
	{"https://medium.com/@someone/a-post-1a2b3c?source=rss----abc---4", "https://medium.com/@someone/a-post-1a2b3c"},
	{"https://blog.medium.com/a-post-1a2b3c?source=collection_home", "https://blog.medium.com/a-post-1a2b3c"},

	// --- Hacker News / Lobsters / Tildes discussions ---
	{"https://news.ycombinator.com/item?id=42000000&p=2&utm_source=x", "https://news.ycombinator.com/item?id=42000000"},
	{"https://news.ycombinator.com/item?goto=x&id=42000000", "https://news.ycombinator.com/item?id=42000000"},
	{"https://lobste.rs/s/xyzabc", "https://lobste.rs/s/xyzabc"},

	// --- News sites: whole query dropped ---
	{"https://www.theguardian.com/world/2026/dec/11/story?CMP=share_btn_link", "https://theguardian.com/world/2026/dec/11/story"},
	{"https://www.bbc.co.uk/news/articles/c123?at_medium=RSS&at_campaign=rss", "https://bbc.co.uk/news/articles/c123"},
	{"https://arstechnica.com/science/2026/12/story/?comments=1", "https://arstechnica.com/science/2026/12/story"},
	{"https://www.bloomberg.com/news/articles/2026-12-11/story?srnd=homepage", "https://bloomberg.com/news/articles/2026-12-11/story"},
	{"https://edition.cnn.com/2026/12/11/tech/story/index.html?iid=x", "https://edition.cnn.com/2026/12/11/tech/story"},
	{"https://notsubstack.com/p/x?keep=1", "https://notsubstack.com/p/x?keep=1"},
	{"https://tjock.se/artikel/123?campaign=x", "https://tjock.se/artikel/123"},
}

var badURLs = []string{
	"",
	"   ",
	"ftp://example.com/file",
	"mailto:someone@example.com",
	"javascript:alert(1)",
	"/relative/path",
	"example.com/no-scheme",
	"//example.com/scheme-relative",
	"https://",
	"https:///path-only",
	"http:opaque",
	"https://exa mple.com/",
	"https://example.com/%zz",
	"https://ex..ample.com/",
}

func TestURL(t *testing.T) {
	if len(urlCases) < 60 {
		t.Fatalf("want at least 60 cases, have %d", len(urlCases))
	}
	for _, c := range urlCases {
		got, err := URL(c.in)
		if err != nil {
			t.Errorf("URL(%q) error: %v", c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("URL(%q)\n got  %s\n want %s", c.in, got, c.want)
		}
		// One pass of the rules must already be stable; URL's fixed-point
		// loop is only a safety net.
		if once, err := canonOnce(got, 0); err != nil || once != got {
			t.Errorf("single pass not stable: canonOnce(%q) = %q, %v", got, once, err)
		}
		again, err := URL(got)
		if err != nil || again != got {
			t.Errorf("not idempotent: URL(%q) = %q, URL(that) = %q, %v", c.in, got, again, err)
		}
	}
}

func TestURLErrors(t *testing.T) {
	for _, in := range badURLs {
		if got, err := URL(in); err == nil {
			t.Errorf("URL(%q) = %q, want error", in, got)
		}
	}
}

func TestURLCollisions(t *testing.T) {
	same := [][]string{
		{ // YouTube: every form of one video
			"https://youtu.be/dQw4w9WgXcQ",
			"https://youtu.be/dQw4w9WgXcQ?t=10&si=x",
			"https://www.youtube.com/watch?v=dQw4w9WgXcQ",
			"http://youtube.com/watch?feature=share&v=dQw4w9WgXcQ&t=1m",
			"https://m.youtube.com/watch?v=dQw4w9WgXcQ",
			"https://music.youtube.com/watch?v=dQw4w9WgXcQ",
			"https://www.youtube.com/shorts/dQw4w9WgXcQ",
			"https://www.youtube.com/embed/dQw4w9WgXcQ",
			"https://www.youtube.com/live/dQw4w9WgXcQ",
			"https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ",
		},
		{
			"https://twitter.com/jack/status/20",
			"https://x.com/jack/status/20?s=46",
			"https://mobile.twitter.com/jack/status/20",
			"https://fxtwitter.com/Jack/status/20",
			"https://nitter.net/jack/status/20",
		},
		{
			"https://github.com/golang/go",
			"https://github.com/Golang/Go.git",
			"http://www.github.com/golang/go/",
		},
		{
			"https://arxiv.org/abs/2401.12345",
			"https://arxiv.org/abs/2401.12345v4",
			"https://arxiv.org/pdf/2401.12345",
			"https://arxiv.org/pdf/2401.12345v1.pdf",
			"https://export.arxiv.org/abs/2401.12345v2",
		},
		{
			"https://feber.se/mac/apple-homeview/500745/?utm_source=rss&utm_medium=feed",
			"https://feber.se/mac/apple-homeview/500745/",
			"http://www.feber.se/mac/apple-homeview/500745",
		},
		{
			"https://example.com/~user/page",
			"https://example.com/%7Euser/page",
			"https://example.com/%7euser/page/",
			"https://EXAMPLE.com//%7euser//page/index.html#top",
		},
		{
			"https://example.com/article",
			"https://www.google.com/amp/s/example.com/article/amp",
			"https://example-com.cdn.ampproject.org/c/s/example.com/article?amp=1",
			"https://example.com/article/amp/",
		},
		{
			"https://en.wikipedia.org/wiki/Go",
			"https://en.m.wikipedia.org/wiki/Go",
			"https://en.wikipedia.org/wiki/Go?wprov=sfti1#History",
		},
		{
			"https://example.com/s?a=1&b=2",
			"https://example.com/s?b=2&a=1",
			"https://example.com/s?b=2&utm_source=x&a=1&",
		},
		{
			"https://bücher.de/",
			"https://xn--bcher-kva.de",
			"https://www.BÜCHER.de",
		},
		{
			"https://foo.substack.com/p/bar",
			"https://foo.substack.com/p/bar?r=1x&utm_campaign=post&showWelcomeOnShare=true",
		},
	}
	for _, group := range same {
		want, err := URL(group[0])
		if err != nil {
			t.Fatalf("URL(%q): %v", group[0], err)
		}
		for _, in := range group[1:] {
			if got, err := URL(in); err != nil || got != want {
				t.Errorf("URL(%q) = %q, %v; want same key as %q (%q)", in, got, err, group[0], want)
			}
		}
	}

	differ := [][2]string{
		{"https://youtu.be/dQw4w9WgXcQ", "https://youtu.be/oHg5SJYRHA0"},
		{"https://example.com/a", "https://example.com/A"},
		{"https://notsubstack.com/p/x?id=1", "https://notsubstack.com/p/x?id=2"},
		{"https://m.example.com/a", "https://example.com/a"},
		{"https://blog.example.com/a", "https://example.com/a"},
		{"https://example.com/a?id=1", "https://example.com/a?id=2"},
		{"https://example.com/a%2Fb", "https://example.com/a/b"},
		{"https://example.com:8080/a", "https://example.com/a"},
		{"https://github.com/golang/go", "https://github.com/golang/tools"},
		{"https://arxiv.org/abs/2401.12345", "https://arxiv.org/abs/2401.12346"},
		{"https://news.ycombinator.com/item?id=1", "https://news.ycombinator.com/item?id=2"},
		{"https://x.com/jack/status/20", "https://x.com/jack/status/21"},
		{"https://reddit.com/r/golang/comments/abc", "https://reddit.com/r/golang/comments/abd"},
		{"https://en.wikipedia.org/wiki/Go", "https://sv.wikipedia.org/wiki/Go"},
		{"https://example.com/amp", "https://example.com"},
		{"https://music.youtube.com/playlist?list=1", "https://youtube.com/playlist?list=1"},
	}
	for _, d := range differ {
		a, errA := URL(d[0])
		b, errB := URL(d[1])
		if errA != nil || errB != nil {
			t.Errorf("unexpected error: %v / %v", errA, errB)
			continue
		}
		if a == b {
			t.Errorf("%q and %q both canonicalize to %q; want distinct", d[0], d[1], a)
		}
	}
}

func TestLookupRuleLabelBoundary(t *testing.T) {
	for host, want := range map[string]bool{
		"substack.com":        true,
		"foo.substack.com":    true,
		"a.b.substack.com":    true,
		"notsubstack.com":     false,
		"substack.com.evil.x": false,
		"example.com":         false,
	} {
		r := lookupRule(host)
		if got := r != nil && r.dropQuery; got != want {
			t.Errorf("lookupRule(%q) dropQuery = %v, want %v", host, got, want)
		}
	}
}

func TestPunycode(t *testing.T) {
	// Vectors from RFC 3492 section 7.1 and well-known IDN hosts.
	for in, want := range map[string]string{
		"bücher":     "bcher-kva",
		"münchen":    "mnchen-3ya",
		"räksmörgås": "rksmrgs-5wao1o",
		"例え":         "r8jz45g",
		"ü":          "tda",
		"他们为什么不说中文":  "ihqwcrb4cv8a8dqg056pqjye",
	} {
		got, ok := punycodeEncode(in)
		if !ok || got != want {
			t.Errorf("punycodeEncode(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
}

func TestKey(t *testing.T) {
	cases := []struct {
		name     string
		it       model.Item
		key      string
		selfPost bool
	}{
		{
			name: "article",
			it: model.Item{Source: "hn", ExternalID: "1", URL: "https://www.example.com/a/?utm_source=hn",
				DiscussionURL: "https://news.ycombinator.com/item?id=1"},
			key: "https://example.com/a",
		},
		{
			name:     "self-post",
			it:       model.Item{Source: "hn", ExternalID: "2", DiscussionURL: "https://news.ycombinator.com/item?id=2"},
			key:      "https://news.ycombinator.com/item?id=2",
			selfPost: true,
		},
		{
			name: "tildes text topic links to itself",
			it: model.Item{Source: "tildes", ExternalID: "1xaj",
				URL:           "https://tildes.net/~talk/1xaj/my_15_year_old_came_out_as_a_girl",
				DiscussionURL: "https://tildes.net/~talk/1xaj/my_15_year_old_came_out_as_a_girl/"},
			key:      "https://tildes.net/~talk/1xaj/my_15_year_old_came_out_as_a_girl",
			selfPost: true,
		},
		{
			name: "bad article URL falls back to discussion",
			it: model.Item{Source: "lobsters", ExternalID: "abc", URL: "javascript:void(0)",
				DiscussionURL: "https://lobste.rs/s/abc"},
			key:      "https://lobste.rs/s/abc",
			selfPost: true,
		},
		{
			name:     "nothing usable",
			it:       model.Item{Source: "digg", ExternalID: "xyz", URL: "not a url", DiscussionURL: ""},
			key:      "digg:xyz",
			selfPost: true,
		},
		{
			name: "article without discussion URL",
			it:   model.Item{Source: "feber", ExternalID: "500755", URL: "https://feber.se/x/500755/?utm_source=rss"},
			key:  "https://feber.se/x/500755",
		},
	}
	for _, c := range cases {
		key, self := Key(c.it)
		if key != c.key || self != c.selfPost {
			t.Errorf("%s: Key = %q, %v; want %q, %v", c.name, key, self, c.key, c.selfPost)
		}
	}
}

func TestDomain(t *testing.T) {
	for in, want := range map[string]string{
		"https://example.com/a":          "example.com",
		"https://blog.example.com/a":     "blog.example.com",
		"https://example.com:8080/a":     "example.com",
		"https://xn--bcher-kva.de":       "xn--bcher-kva.de",
		"https://www.example.com/legacy": "example.com",
		"::not a url":                    "",
	} {
		if got := Domain(in); got != want {
			t.Errorf("Domain(%q) = %q, want %q", in, got, want)
		}
	}
	// Domain of a canonical URL equals its host for every test row.
	for _, c := range urlCases {
		u, err := url.Parse(c.want)
		if err != nil {
			t.Fatal(err)
		}
		host := u.Hostname()
		if got := Domain(c.want); got != host {
			t.Errorf("Domain(%q) = %q, want %q", c.want, got, host)
		}
	}
}

func FuzzURL(f *testing.F) {
	for _, c := range urlCases {
		f.Add(c.in)
	}
	for _, in := range badURLs {
		f.Add(in)
	}
	f.Fuzz(func(t *testing.T, in string) {
		got, err := URL(in)
		if err != nil {
			return
		}
		again, err := URL(got)
		if err != nil {
			t.Fatalf("URL(%q) = %q, but URL(%q) errors: %v", in, got, got, err)
		}
		if again != got {
			t.Fatalf("not idempotent: URL(%q) = %q, URL(%q) = %q", in, got, got, again)
		}
		if !strings.HasPrefix(got, "https://") {
			t.Fatalf("URL(%q) = %q lacks https://", in, got)
		}
		_ = Domain(got)
	})
}
