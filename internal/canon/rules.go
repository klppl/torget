package canon

import "strings"

// trackingParams are query parameters dropped on every host (matched on the
// decoded, lowercased name). Every "utm_*" param is dropped as well.
// "src" is deliberately absent: it is meaningful on many sites, so drop it
// per domain via rule.dropParams instead.
var trackingParams = setOf(
	"fbclid", "gclid", "dclid", "gbraid", "wbraid", "msclkid", "yclid",
	"mc_cid", "mc_eid",
	"_hsenc", "_hsmi", "hsctatracking",
	"igshid", "mkt_tok",
	"oly_anon_id", "oly_enc_id", "vero_id", "wickedid", "__s",
	"rss", "ref", "ref_src", "ref_url", "referrer",
	"taid", // Digg/pcmag
	"cmpid", "ocid", "sr_share", "share", "smid",
)

// hostAliases maps a known mirror, mobile or alternate host to the host it
// stands for. Mobile prefixes ("m.", "mobile.") are only stripped for the
// hosts listed here, never generically: m.example.com may be a different site.
// Wikimedia mobile hosts (*.m.wikipedia.org) are handled by stripWikiMobile.
var hostAliases = map[string]string{
	// YouTube
	"m.youtube.com":        "youtube.com",
	"youtube-nocookie.com": "youtube.com",
	// Twitter / X and its embed-fixing mirrors
	"twitter.com":        "x.com",
	"mobile.twitter.com": "x.com",
	"m.twitter.com":      "x.com",
	"mobile.x.com":       "x.com",
	"fxtwitter.com":      "x.com",
	"vxtwitter.com":      "x.com",
	"fixupx.com":         "x.com",
	"fixvx.com":          "x.com",
	"nitter.net":         "x.com",
	// Reddit front ends
	"old.reddit.com": "reddit.com",
	"np.reddit.com":  "reddit.com",
	"new.reddit.com": "reddit.com",
	"m.reddit.com":   "reddit.com",
	// Others
	"m.facebook.com":      "facebook.com",
	"mobile.facebook.com": "facebook.com",
	"m.imdb.com":          "imdb.com",
	"export.arxiv.org":    "arxiv.org",
}

// wikiFamily are Wikimedia sites whose "<lang>.m.<site>" mobile host is the
// same page as "<lang>.<site>".
var wikiFamily = setOf(
	"wikipedia.org", "wiktionary.org", "wikibooks.org", "wikiquote.org",
	"wikisource.org", "wikinews.org", "wikivoyage.org", "wikiversity.org",
	"wikimedia.org", "wikidata.org",
)

func stripWikiMobile(host string) string {
	l := strings.Split(host, ".")
	n := len(l)
	if n >= 3 && l[n-3] == "m" && wikiFamily[l[n-2]+"."+l[n-1]] {
		return strings.Join(append(l[:n-3:n-3], l[n-2:]...), ".")
	}
	return host
}

// rule is a per-domain canonicalization rule. A rule for "example.com"
// applies to example.com and every subdomain of it (label-boundary suffix
// match); the most specific rule wins.
type rule struct {
	dropQuery   bool     // the query string is never significant
	keepParams  []string // if non-nil, keep only these params
	dropParams  []string // extra params to drop on this domain
	keepAMPPath bool     // a trailing "amp" path segment is meaningful here
	rewrite     func(*parts)
}

// newsDropQuery: sites whose article URLs never need a query string.
var newsDropQuery = []string{
	"nytimes.com", "theguardian.com", "bbc.com", "bbc.co.uk",
	"washingtonpost.com", "wsj.com", "bloomberg.com", "ft.com", "reuters.com",
	"theverge.com", "arstechnica.com", "wired.com", "techcrunch.com", "cnn.com",
	"economist.com", "theatlantic.com", "newyorker.com",
	"feber.se", "tjock.se", "substack.com",
}

// rules is the per-domain rule table, keyed by registrable domain or host.
var rules = func() map[string]*rule {
	m := map[string]*rule{
		"youtube.com":          {rewrite: rewriteYouTube},
		"youtu.be":             {rewrite: rewriteYouTuBe},
		"x.com":                {dropQuery: true, rewrite: rewriteX},
		"github.com":           {keepParams: []string{"tab"}, keepAMPPath: true, rewrite: rewriteGitHub},
		"arxiv.org":            {dropQuery: true, rewrite: rewriteArxiv},
		"reddit.com":           {dropQuery: true, rewrite: rewriteReddit},
		"wikipedia.org":        {dropParams: []string{"wprov"}},
		"medium.com":           {dropParams: []string{"source"}},
		"news.ycombinator.com": {keepParams: []string{"id"}},
	}
	for _, d := range newsDropQuery {
		m[d] = &rule{dropQuery: true}
	}
	return m
}()

// lookupRule returns the most specific rule matching host on a label
// boundary: "foo.substack.com" matches "substack.com", "notsubstack.com"
// does not.
func lookupRule(host string) *rule {
	for h := host; ; {
		if r, ok := rules[h]; ok {
			return r
		}
		i := strings.IndexByte(h, '.')
		if i < 0 {
			return nil
		}
		h = h[i+1:]
	}
}

// --- rewrites -------------------------------------------------------------

func setVideo(p *parts, id string) {
	p.host = "youtube.com"
	p.path = "/watch"
	p.query = []param{{key: "v", val: id, hasEq: true, name: "v"}}
}

// rewriteYouTube maps /shorts/ID, /embed/ID, /live/ID, /v/ID and
// /watch?v=ID (on youtube.com, music.youtube.com, …) to
// https://youtube.com/watch?v=ID with no other params.
func rewriteYouTube(p *parts) {
	segs := splitPath(p.path)
	switch {
	case len(segs) == 1 && segs[0] == "watch":
		if id := p.get("v"); id != "" {
			setVideo(p, id)
			return
		}
	case len(segs) >= 2 && (segs[0] == "shorts" || segs[0] == "embed" || segs[0] == "live" || segs[0] == "v" || segs[0] == "e"):
		if segs[1] != "videoseries" {
			setVideo(p, segs[1])
			return
		}
	}
	p.drop("si", "feature", "pp")
}

// rewriteYouTuBe maps youtu.be/ID to https://youtube.com/watch?v=ID.
func rewriteYouTuBe(p *parts) {
	if segs := splitPath(p.path); len(segs) >= 1 {
		setVideo(p, segs[0])
	}
}

// rewriteX lowercases the user name (case-insensitive on X).
func rewriteX(p *parts) {
	if segs := splitPath(p.path); len(segs) > 0 {
		segs[0] = lowerASCII(segs[0])
		p.path = joinPath(segs)
	}
}

// rewriteGitHub strips ".git" from repo URLs and lowercases owner and repo,
// which GitHub treats case-insensitively. Only for github.com itself.
func rewriteGitHub(p *parts) {
	if p.host != "github.com" {
		return
	}
	segs := splitPath(p.path)
	if len(segs) == 2 {
		if r := strings.TrimSuffix(segs[1], ".git"); r != "" {
			segs[1] = r
		}
	}
	for i := 0; i < len(segs) && i < 2; i++ {
		segs[i] = lowerASCII(segs[i])
	}
	p.path = joinPath(segs)
}

// rewriteArxiv maps /pdf/ID, /pdf/ID.pdf, /abs/IDvN and /html/IDvN to
// /abs/ID (version stripped). Old-style IDs (hep-th/9901001) are kept whole.
func rewriteArxiv(p *parts) {
	segs := splitPath(p.path)
	if len(segs) < 2 || (segs[0] != "abs" && segs[0] != "pdf" && segs[0] != "html") {
		return
	}
	id := strings.Join(segs[1:], "/")
	id = strings.TrimSuffix(id, ".pdf")
	if i := strings.LastIndexByte(id, 'v'); i > 0 && isDigit(id[i-1]) && allDigits(id[i+1:]) {
		id = id[:i]
	}
	if id == "" {
		return
	}
	p.path = "/abs/" + id
	p.host = "arxiv.org"
}

// rewriteReddit lowercases the subreddit name and drops the title slug of
// post URLs: /r/Sub/comments/ID/slug → /r/sub/comments/ID.
func rewriteReddit(p *parts) {
	if p.host != "reddit.com" {
		return
	}
	segs := splitPath(p.path)
	if len(segs) >= 2 && (segs[0] == "r" || segs[0] == "u" || segs[0] == "user") {
		segs[1] = lowerASCII(segs[1])
	}
	if len(segs) == 5 && segs[0] == "r" && segs[2] == "comments" {
		segs = segs[:4]
	}
	p.path = joinPath(segs)
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !isDigit(s[i]) {
			return false
		}
	}
	return true
}

func setOf(xs ...string) map[string]bool {
	m := make(map[string]bool, len(xs))
	for _, x := range xs {
		m[x] = true
	}
	return m
}
