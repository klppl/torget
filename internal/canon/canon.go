// Package canon normalizes URLs so the same article submitted to several
// sites gets one key, and provides cheap title similarity for fuzzy grouping.
//
// FOUNDATION STUB: signatures are the contract other packages build against.
// The canon worker replaces the bodies (and adds rules + tests).
package canon

import (
	"net/url"
	"strings"

	"github.com/klppl/torget/internal/model"
)

// URL returns the canonical form of raw, or an error if it is not an
// absolute http(s) URL.
func URL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", err
	}
	u.Host = strings.TrimPrefix(strings.ToLower(u.Host), "www.")
	u.Scheme = "https"
	u.Fragment = ""
	return u.String(), nil
}

// Key returns the story key for an item: the canonical article URL, or the
// canonical discussion URL for self-posts (selfPost = true).
func Key(it model.Item) (key string, selfPost bool) {
	if it.URL != "" {
		if k, err := URL(it.URL); err == nil {
			return k, false
		}
	}
	k, err := URL(it.DiscussionURL)
	if err != nil {
		k = it.Source + ":" + it.ExternalID
	}
	return k, true
}

// Domain returns the display domain of a canonical URL (host without www.).
func Domain(canonical string) string {
	u, err := url.Parse(canonical)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// TitleTokens normalizes a title into a set of comparable tokens.
func TitleTokens(title string) []string {
	return strings.Fields(strings.ToLower(title))
}

// Similarity returns the Jaccard similarity of two token sets, 0..1.
func Similarity(a, b []string) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	set := map[string]bool{}
	for _, t := range a {
		set[t] = true
	}
	inter := 0
	seen := map[string]bool{}
	for _, t := range b {
		if set[t] && !seen[t] {
			inter++
		}
		seen[t] = true
	}
	union := len(set) + len(seen) - inter
	return float64(inter) / float64(union)
}
