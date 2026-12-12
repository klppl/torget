package source

import (
	"fmt"
	"html"
	"io"
	"net/url"
	"strings"
	"time"
)

// Helpers shared by the LessWrong, Feber and Digg adapters. Names carry a
// "b" prefix so they cannot clash with util_a.go on merge.

// bBaseOr returns cfg URL without a trailing slash, or def when it is empty.
func bBaseOr(u, def string) string {
	u = strings.TrimSpace(u)
	if u == "" {
		u = def
	}
	return strings.TrimRight(u, "/")
}

// bLimitOr returns n when positive, otherwise def.
func bLimitOr(n, def int) int {
	if n > 0 {
		return n
	}
	return def
}

// bNameOr returns name, or kind when name is empty.
func bNameOr(name, kind string) string {
	if name != "" {
		return name
	}
	return kind
}

// bPlainTitle decodes HTML entities and collapses whitespace.
func bPlainTitle(s string) string {
	return strings.Join(strings.Fields(html.UnescapeString(s)), " ")
}

// bResolveURL resolves ref against base. An empty ref stays empty; a ref
// that cannot be parsed is returned trimmed as is.
func bResolveURL(base, ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	r, err := url.Parse(ref)
	if err != nil {
		return ref
	}
	if r.IsAbs() {
		return r.String()
	}
	b, err := url.Parse(base)
	if err != nil {
		return ref
	}
	return b.ResolveReference(r).String()
}

var bTimeLayouts = []string{
	time.RFC1123Z,
	time.RFC1123,
	time.RFC3339Nano,
	time.RFC3339,
	"Mon, 2 Jan 2006 15:04:05 -0700",
	"Mon, 2 Jan 2006 15:04:05 MST",
	"Mon, 2 Jan 2006 15:04 -0700",
	"Mon, 2 Jan 2006 15:04 MST",
	"2 Jan 2006 15:04:05 -0700",
	"2 Jan 2006 15:04:05 MST",
	"2006-01-02T15:04:05",
	"2006-01-02 15:04:05",
	"2006-01-02",
}

// bParseTime parses the date formats feeds use in practice. It returns
// the zero time when nothing matches.
func bParseTime(s string) time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}
	}
	for _, l := range bTimeLayouts {
		if t, err := time.Parse(l, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

// bCharsetReader lets encoding/xml accept feeds that declare UTF-8 (or
// ASCII) under another spelling; any other charset is an error rather than
// mojibake.
func bCharsetReader(charset string, in io.Reader) (io.Reader, error) {
	switch strings.ToLower(strings.TrimSpace(charset)) {
	case "", "utf-8", "utf8", "us-ascii", "ascii":
		return in, nil
	}
	return nil, fmt.Errorf("unsupported charset %q", charset)
}
