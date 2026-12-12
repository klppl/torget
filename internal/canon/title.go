package canon

import (
	"regexp"
	"strings"
	"unicode"
)

// Thresholds for Similarity on TitleTokens. Jaccard on small token sets is
// coarse: with 4-6 content words, one differing word costs ~0.15-0.25.
const (
	// SameDomainThreshold joins two ordinary items whose URLs differ but
	// whose domains are equal (e.g. the same article under two paths) when
	// their titles are at least this similar. The shared domain is strong
	// evidence, so a lower bar is fine. Tuned up from 0.6: a 4-token title
	// differing in one token scores exactly 0.6 ("The Ardent Titan, part 1"
	// vs "part 2"), while real same-story edits in the tests score >= 0.75.
	// Compare with >=.
	SameDomainThreshold = 0.65

	// TitleOnlyThreshold joins a TitleOnly item (a source without article URLs) to a story on any
	// domain. With no URL evidence, require a clearly higher overlap so that
	// distinct stories about the same topic stay apart. Compare with >=.
	TitleOnlyThreshold = 0.75
)

// titlePrefixes are stripped from the start of a title (after lowercasing).
var titlePrefixes = []string{"show hn:", "ask hn:", "tell hn:", "launch hn:"}

// titleMarkers are removed wherever they appear (after lowercasing).
var titleMarkers = []string{"[pdf]", "(pdf)", "[video]", "(video)", "[audio]", "(audio)"}

// trailingYear matches "(2024)" or "[2024]" at the end of a title.
var trailingYear = regexp.MustCompile(`\s*[(\[](1[89]|20)\d\d[)\]]\s*$`)

// attributionVerbs end Digg-style attribution clauses: "…, CTech reports".
var attributionVerbs = setOf("says", "said", "reports", "reported", "writes", "claims")

// stopwords (English and Swedish), already diacritic-folded.
var stopwords = setOf(
	// English
	"the", "an", "and", "or", "but", "of", "to", "in", "on", "at", "for",
	"from", "by", "with", "as", "is", "are", "was", "were", "be", "been",
	"it", "its", "this", "that", "these", "those", "how", "why", "what",
	"who", "when", "where", "which", "you", "your", "we", "our", "they",
	"their", "my", "not", "no", "do", "does", "has", "have", "had", "will",
	"can", "about", "into", "than", "so", "if", "just", "vs", "via",
	// Swedish
	"och", "att", "det", "som", "en", "ett", "ar", "pa", "av", "med", "till",
	"den", "de", "om", "har", "inte", "jag", "du", "vi", "ni", "han", "hon",
	"men", "var", "fran", "eller", "ska", "kan", "sa", "nar", "hur", "vad",
	"vid", "hos", "sin", "sitt", "sina", "efter",
)

// TitleTokens normalizes a title into a deduplicated list of comparable
// tokens: lowercased, diacritics folded (å→a), split on non-letter/digit
// runs, with HN prefixes, [pdf]-style markers, trailing years, a short
// " - Site Name" / " | Site Name" suffix, a Digg-style ", X says" clause,
// stopwords and one-letter tokens removed. Decimal numbers ("6.3") stay one
// token, and one-digit numbers are kept since they often distinguish
// versions.
func TitleTokens(title string) []string {
	t := stripTitleNoise(strings.ToLower(title))
	t = foldDiacritics(t)

	var out []string
	seen := map[string]bool{}
	for _, tok := range splitTokens(t) {
		if stopwords[tok] || seen[tok] {
			continue
		}
		if r := []rune(tok); len(r) == 1 && !unicode.IsDigit(r[0]) {
			continue
		}
		seen[tok] = true
		out = append(out, tok)
	}
	return out
}

func stripTitleNoise(t string) string {
	t = strings.TrimSpace(t)
	for changed := true; changed; {
		changed = false
		for _, p := range titlePrefixes {
			if s, ok := strings.CutPrefix(t, p); ok {
				t, changed = strings.TrimSpace(s), true
			}
		}
		for _, m := range titleMarkers {
			if strings.Contains(t, m) {
				t, changed = strings.TrimSpace(strings.ReplaceAll(t, m, " ")), true
			}
		}
		if loc := trailingYear.FindStringIndex(t); loc != nil {
			t, changed = strings.TrimSpace(t[:loc[0]]), true
		}
	}
	t = stripSiteSuffix(t)
	t = stripAttribution(t)
	return t
}

// stripSiteSuffix removes a trailing " - Site Name" or " | Site Name" if the
// suffix is at most 4 words and at least 2 words remain before it.
func stripSiteSuffix(t string) string {
	i := max(strings.LastIndex(t, " - "), strings.LastIndex(t, " | "))
	if i < 0 {
		return t
	}
	head, tail := t[:i], t[i+3:]
	if n := len(strings.Fields(tail)); n == 0 || n > 4 || len(strings.Fields(head)) < 2 {
		return t
	}
	return strings.TrimSpace(head)
}

// stripAttribution removes a trailing Digg-style attribution clause such as
// ", CTech reports" or ", @someone says" (at most 4 words, ending in a
// reporting verb).
func stripAttribution(t string) string {
	i := strings.LastIndex(t, ", ")
	if i < 0 {
		return t
	}
	w := strings.Fields(t[i+2:])
	if len(w) < 2 || len(w) > 4 || !attributionVerbs[w[len(w)-1]] {
		return t
	}
	return strings.TrimSpace(t[:i])
}

// splitTokens splits on runs of characters that are neither letters nor
// digits, except that '.' or ',' between two digits is kept ("6.3", "1,000").
func splitTokens(s string) []string {
	r := []rune(s)
	var out []string
	start := -1
	for i, c := range r {
		in := unicode.IsLetter(c) || unicode.IsDigit(c) ||
			(c == '.' || c == ',') && i > 0 && i+1 < len(r) && unicode.IsDigit(r[i-1]) && unicode.IsDigit(r[i+1])
		switch {
		case in && start < 0:
			start = i
		case !in && start >= 0:
			out = append(out, string(r[start:i]))
			start = -1
		}
	}
	if start >= 0 {
		out = append(out, string(r[start:]))
	}
	return out
}

// foldMap folds lowercase Latin letters with diacritics to ASCII.
var foldMap = func() map[rune]string {
	m := map[rune]string{}
	add := func(to, from string) {
		for _, r := range from {
			m[r] = to
		}
	}
	add("a", "àáâãäåāăąǎ")
	add("ae", "æ")
	add("c", "çćĉċč")
	add("d", "ďđð")
	add("e", "èéêëēĕėęě")
	add("g", "ĝğġģ")
	add("h", "ĥħ")
	add("i", "ìíîïĩīĭįı")
	add("j", "ĵ")
	add("k", "ķ")
	add("l", "ĺļľŀł")
	add("n", "ñńņňŉ")
	add("o", "òóôõöøōŏőǒ")
	add("oe", "œ")
	add("r", "ŕŗř")
	add("s", "śŝşšș")
	add("ss", "ß")
	add("t", "ţťŧț")
	add("th", "þ")
	add("u", "ùúûüũūŭůűųǔ")
	add("w", "ŵ")
	add("y", "ýÿŷ")
	add("z", "źżž")
	return m
}()

func foldDiacritics(s string) string {
	if isASCII(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if f, ok := foldMap[r]; ok {
			b.WriteString(f)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Similarity returns the Jaccard similarity of two token sets, 0..1.
// Duplicates within a list are ignored; two empty lists score 0.
func Similarity(a, b []string) float64 {
	sa := setOf(a...)
	sb := setOf(b...)
	if len(sa) == 0 || len(sb) == 0 {
		return 0
	}
	inter := 0
	for t := range sb {
		if sa[t] {
			inter++
		}
	}
	return float64(inter) / float64(len(sa)+len(sb)-inter)
}
