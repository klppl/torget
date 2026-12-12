// Package canon normalizes URLs so the same article submitted to several
// sites gets one key, and provides cheap title similarity for fuzzy grouping.
//
// The rule tables (tracking parameters, host aliases, per-domain rules) live
// in rules.go; title handling lives in title.go.
package canon

import (
	"errors"
	"net/url"
	"sort"
	"strings"

	"github.com/klppl/torget/internal/model"
)

// maxPasses bounds how often URL re-applies the rules to reach a fixed point.
// One pass is enough for every known input; the extra passes are a guard so
// the result is idempotent by construction.
const maxPasses = 4

// maxUnwrap bounds nested AMP-cache unwrapping.
const maxUnwrap = 3

var (
	errScheme = errors.New("canon: not an http(s) URL")
	errHost   = errors.New("canon: missing or invalid host")
	errUnfix  = errors.New("canon: URL does not normalize to a stable form")
)

// URL returns the canonical form of raw, or an error if it is not an
// absolute http(s) URL.
//
// The result is idempotent: URL(URL(x)) == URL(x) for every x it accepts.
func URL(raw string) (string, error) {
	c, err := canonOnce(raw, 0)
	if err != nil {
		return "", err
	}
	for range maxPasses {
		next, err := canonOnce(c, 0)
		if err != nil {
			return "", errUnfix
		}
		if next == c {
			return c, nil
		}
		c = next
	}
	return "", errUnfix
}

// param is one query parameter, kept in its (normalized) escaped form so
// re-encoding does not change its meaning.
type param struct {
	key, val string
	hasEq    bool   // "k=" vs bare "k"
	name     string // decoded, lowercased key, for matching rules
}

// parts is a URL being canonicalized.
type parts struct {
	host  string  // lowercase ASCII host, no www., no port
	port  string  // non-default port or ""
	path  string  // normalized escaped path: "" or "/seg/seg"
	query []param // in original order until the final sort
}

func canonOnce(raw string, depth int) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", errScheme
	}
	if u.Opaque != "" {
		return "", errHost
	}
	host, err := normalizeHost(u.Hostname())
	if err != nil {
		return "", err
	}
	port := u.Port()
	if port == "80" || port == "443" {
		port = ""
	}

	if depth < maxUnwrap {
		if inner, ok := unwrapAMPCache(host, u); ok {
			return canonOnce(inner, depth+1)
		}
	}

	if a, ok := hostAliases[host]; ok {
		host = a
	}
	host = stripWikiMobile(host)

	p := &parts{
		host:  host,
		port:  port,
		path:  normalizePath(u.EscapedPath()),
		query: parseQuery(u.RawQuery),
	}

	r := lookupRule(p.host)
	if r == nil || !r.keepAMPPath {
		p.path = stripAMPPath(p.path)
	}
	p.query = filterQuery(p.query, r)
	if r != nil && r.rewrite != nil {
		r.rewrite(p)
	}
	return p.String(), nil
}

// String assembles the canonical URL; query params are sorted by key, and
// the sort is stable so repeated keys keep their order.
func (p *parts) String() string {
	var b strings.Builder
	b.WriteString("https://")
	if strings.Contains(p.host, ":") {
		b.WriteString("[" + p.host + "]")
	} else {
		b.WriteString(p.host)
	}
	if p.port != "" {
		b.WriteString(":" + p.port)
	}
	b.WriteString(p.path)
	q := make([]param, 0, len(p.query))
	for _, kv := range p.query {
		if kv.key != "" {
			q = append(q, kv)
		}
	}
	sort.SliceStable(q, func(i, j int) bool { return q[i].key < q[j].key })
	for i, kv := range q {
		if i == 0 {
			b.WriteByte('?')
		} else {
			b.WriteByte('&')
		}
		b.WriteString(kv.key)
		if kv.hasEq {
			b.WriteByte('=')
			b.WriteString(kv.val)
		}
	}
	return b.String()
}

// normalizeHost lowercases, strips a trailing dot and leading "www." labels,
// converts Unicode labels to punycode and rejects anything that is not a
// plausible host name or IP literal.
func normalizeHost(h string) (string, error) {
	h = strings.TrimSuffix(strings.ToLower(h), ".")
	if h == "" {
		return "", errHost
	}
	if strings.Contains(h, ":") { // IPv6 literal
		for i := 0; i < len(h); i++ {
			c := h[i]
			if !(isHex(c) || c == ':' || c == '.') {
				return "", errHost
			}
		}
		return h, nil
	}
	labels := strings.Split(h, ".")
	for i, l := range labels {
		if l == "" {
			return "", errHost
		}
		if !isASCII(l) {
			enc, ok := punycodeEncode(l)
			if !ok {
				return "", errHost
			}
			l = "xn--" + enc
			labels[i] = l
		}
		for j := 0; j < len(l); j++ {
			c := l[j]
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
				return "", errHost
			}
		}
	}
	// Strip leading "www." labels; repeating it keeps URL idempotent for
	// the odd www.www.example.com. "www.com" itself is left alone.
	for len(labels) > 2 && labels[0] == "www" {
		labels = labels[1:]
	}
	return strings.Join(labels, "."), nil
}

// unwrapAMPCache returns the publisher URL wrapped by a Google AMP cache URL.
//
//	google.com/amp/s/<host>/<path>            → https://<host>/<path>
//	google.com/amp/<host>/<path>              → http://<host>/<path>
//	<x>.cdn.ampproject.org/{c,v,i}/s/<host>/… → https://<host>/…
//	<x>.cdn.ampproject.org/{c,v,i}/<host>/…   → http://<host>/…
func unwrapAMPCache(host string, u *url.URL) (string, bool) {
	p := u.EscapedPath()
	var rest string
	switch {
	case host == "google.com":
		r, ok := strings.CutPrefix(p, "/amp/")
		if !ok {
			return "", false
		}
		rest = r
	case host == "cdn.ampproject.org" || strings.HasSuffix(host, ".cdn.ampproject.org"):
		var ok bool
		for _, pre := range []string{"/c/", "/v/", "/i/"} {
			if rest, ok = strings.CutPrefix(p, pre); ok {
				break
			}
		}
		if !ok {
			return "", false
		}
	default:
		return "", false
	}
	scheme := "http://"
	if r, ok := strings.CutPrefix(rest, "s/"); ok {
		scheme, rest = "https://", r
	}
	if rest == "" || rest[0] == '/' {
		return "", false
	}
	inner := scheme + rest
	if u.RawQuery != "" {
		inner += "?" + u.RawQuery
	}
	return inner, true
}

// normalizePath normalizes percent-encoding, collapses duplicate slashes,
// resolves dot segments, strips trailing index files and the trailing slash.
// The root path becomes "".
func normalizePath(escaped string) string {
	escaped = normalizeEscapes(escaped, pathSafe)
	var segs []string
	for s := range strings.SplitSeq(escaped, "/") {
		switch s {
		case "", ".":
		case "..":
			if len(segs) > 0 {
				segs = segs[:len(segs)-1]
			}
		default:
			segs = append(segs, s)
		}
	}
	for len(segs) > 0 && indexFiles[segs[len(segs)-1]] {
		segs = segs[:len(segs)-1]
	}
	return joinPath(segs)
}

var indexFiles = map[string]bool{"index.html": true, "index.htm": true, "index.php": true}

// stripAMPPath removes AMP path variants: a trailing "amp" segment
// (/foo/amp → /foo) and ".amp" before a file extension (/foo.amp.html →
// /foo.html). A lone "/amp" is left alone.
func stripAMPPath(path string) string {
	segs := splitPath(path)
	for len(segs) > 1 && strings.EqualFold(segs[len(segs)-1], "amp") {
		segs = segs[:len(segs)-1]
	}
	if n := len(segs); n > 0 {
		last := segs[n-1]
		if i := strings.LastIndex(last, ".amp."); i > 0 {
			ext := last[i+len(".amp."):]
			if ext != "" && !strings.Contains(ext, ".") {
				segs[n-1] = last[:i] + "." + ext
			}
		}
	}
	return joinPath(segs)
}

func splitPath(path string) []string {
	path = strings.Trim(path, "/")
	if path == "" {
		return nil
	}
	return strings.Split(path, "/")
}

func joinPath(segs []string) string {
	if len(segs) == 0 {
		return ""
	}
	return "/" + strings.Join(segs, "/")
}

func parseQuery(raw string) []param {
	var out []param
	for kv := range strings.SplitSeq(raw, "&") {
		if kv == "" {
			continue
		}
		k, v, hasEq := strings.Cut(kv, "=")
		k = normalizeEscapes(k, querySafe)
		if k == "" {
			continue
		}
		name, err := url.QueryUnescape(k)
		if err != nil {
			name = k
		}
		out = append(out, param{
			key:   k,
			val:   normalizeEscapes(v, querySafe),
			hasEq: hasEq,
			name:  strings.ToLower(name),
		})
	}
	return out
}

// filterQuery drops tracking and AMP params, then applies the rule's query
// policy.
func filterQuery(q []param, r *rule) []param {
	out := q[:0]
	for _, p := range q {
		switch {
		case strings.HasPrefix(p.name, "utm_"), trackingParams[p.name]:
			continue
		case p.name == "amp", p.name == "outputtype" && strings.EqualFold(p.val, "amp"):
			continue
		}
		if r != nil {
			if r.dropQuery {
				continue
			}
			if r.keepParams != nil && !contains(r.keepParams, p.name) {
				continue
			}
			if contains(r.dropParams, p.name) {
				continue
			}
		}
		out = append(out, p)
	}
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// get returns the escaped value of the first param named name.
func (p *parts) get(name string) string {
	for _, kv := range p.query {
		if kv.name == name {
			return kv.val
		}
	}
	return ""
}

// keep retains only params whose name is in names.
func (p *parts) keep(names ...string) {
	out := p.query[:0]
	for _, kv := range p.query {
		if contains(names, kv.name) {
			out = append(out, kv)
		}
	}
	p.query = out
}

// drop removes params whose name is in names.
func (p *parts) drop(names ...string) {
	out := p.query[:0]
	for _, kv := range p.query {
		if !contains(names, kv.name) {
			out = append(out, kv)
		}
	}
	p.query = out
}

// Byte classes for normalizeEscapes. Bytes outside the class are escaped.
const (
	pathSafe  = 1 << iota // unreserved, sub-delims, ':', '@', '/'
	querySafe             // as path, plus '?', minus '&' and '=' handled by caller
)

func isUnreserved(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
		c == '-' || c == '.' || c == '_' || c == '~'
}

func isSafe(c byte, class int) bool {
	if isUnreserved(c) {
		return true
	}
	switch c {
	case '!', '$', '\'', '(', ')', '*', '+', ',', ';', ':', '@', '/':
		return true
	case '&', '=':
		// path: literal; query: only reaches here inside a value ('=') since
		// the caller split on '&' and the first '='.
		return true
	case '?':
		return class == querySafe
	}
	return false
}

// normalizeEscapes decodes percent-escapes of unreserved characters,
// uppercases the hex of the rest, escapes a stray '%' as %25 and
// percent-encodes any byte not allowed in this URL component. "%7e", "%7E"
// and "~" all become "~".
func normalizeEscapes(s string, class int) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '%' {
			if i+2 < len(s) && isHex(s[i+1]) && isHex(s[i+2]) {
				d := unhex(s[i+1])<<4 | unhex(s[i+2])
				if isUnreserved(d) {
					b.WriteByte(d)
				} else {
					b.WriteByte('%')
					b.WriteByte(hex[d>>4])
					b.WriteByte(hex[d&15])
				}
				i += 2
				continue
			}
			b.WriteString("%25")
			continue
		}
		if isSafe(c, class) {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&15])
	}
	return b.String()
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func unhex(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	default:
		return c - 'A' + 10
	}
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// lowerASCII lowercases ASCII letters but leaves percent-escapes (whose hex
// is uppercase by convention) untouched.
func lowerASCII(s string) string {
	b := []byte(s)
	for i := 0; i < len(b); i++ {
		if b[i] == '%' {
			i += 2
			continue
		}
		if b[i] >= 'A' && b[i] <= 'Z' {
			b[i] += 'a' - 'A'
		}
	}
	return string(b)
}

// Key returns the story key for an item: the canonical article URL, or the
// canonical discussion URL for self-posts (selfPost = true). An item whose
// article URL is its own discussion URL (a Tildes text topic) is a self-post.
// If neither URL is usable the key is "source:externalID".
func Key(it model.Item) (key string, selfPost bool) {
	disc, discErr := URL(it.DiscussionURL)
	if it.URL != "" {
		if k, err := URL(it.URL); err == nil {
			return k, discErr == nil && k == disc
		}
	}
	if discErr == nil {
		return disc, true
	}
	return it.Source + ":" + it.ExternalID, true
}

// Domain returns the display domain of a canonical URL: its host without
// "www." and without port. Subdomains are kept (blog.example.com). IDN hosts
// are returned in their punycode (xn--) form, as in the canonical URL.
func Domain(canonical string) string {
	u, err := url.Parse(canonical)
	if err != nil {
		return ""
	}
	h := strings.ToLower(u.Hostname())
	if strings.Count(h, ".") >= 2 {
		h = strings.TrimPrefix(h, "www.")
	}
	return h
}
