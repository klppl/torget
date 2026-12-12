package web

import (
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Display preferences. They change only presentation (and, for "show", which
// stories are listed), are stored in one cookie, and are applied as classes
// on <html> so the CSS does the work and no JavaScript is needed.
//
// The menu is plain links to /display?k=<key>&v=<value>&r=<path>, which sets
// the cookie and redirects back: one click per change.

const (
	prefsCookie = "torget_display"
	prefsPath   = "/display"
)

type prefOption struct{ Value, Label, Hint string }

type prefDef struct {
	Key, Label, Default string
	Options             []prefOption
}

// prefDefs is the whole menu, in display order. Add a group here and style
// its "<key>-<value>" class in style.css.
var prefDefs = []prefDef{
	{Key: "density", Label: "Density", Default: "compact", Options: []prefOption{
		{"dense", "Dense", "one line per story, titles truncated"},
		{"compact", "Compact", "tight rows, wraps when needed"},
		{"comfortable", "Comfortable", "larger text, details on their own line"},
	}},
	{Key: "cols", Label: "Columns", Default: "1", Options: []prefOption{
		{"1", "1", ""}, {"2", "2", ""}, {"3", "3", ""}, {"4", "4", ""}, {"5", "5", ""},
	}},
	{Key: "layout", Label: "Layout", Default: "rows", Options: []prefOption{
		{"rows", "Rows", "ruled list"},
		{"cards", "Cards", "each story in its own box"},
		{"paper", "Newspaper", "serif headlines, column rules, top stories larger"},
	}},
	{Key: "theme", Label: "Theme", Default: "auto", Options: []prefOption{
		{"auto", "Auto", "follow the system"},
		{"light", "Light", ""},
		{"dark", "Dark", ""},
		{"sepia", "Sepia", "warm paper"},
		{"terminal", "Terminal", "green phosphor"},
	}},
	{Key: "font", Label: "Font", Default: "sans", Options: []prefOption{
		{"sans", "Sans", ""}, {"serif", "Serif", ""}, {"mono", "Mono", ""},
	}},
	{Key: "badges", Label: "Badges", Default: "full", Options: []prefOption{
		{"full", "Full", "source, points and comments"},
		{"labels", "Labels", "source only"},
		{"dots", "Dots", "a coloured dot per source"},
	}},
	{Key: "numbers", Label: "Numbers", Default: "off", Options: []prefOption{
		{"off", "Off", ""}, {"on", "On", "number the stories"},
	}},
	{Key: "show", Label: "Show", Default: "all", Options: []prefOption{
		{"all", "All", ""},
		{"multi", "Cross-posted", "only stories seen on 2+ sources"},
		{"links", "Links only", "hide self-posts and discussion-only items"},
	}},
}

// prefs maps every prefDefs key to a valid value.
type prefs map[string]string

func defaultPrefs() prefs {
	p := make(prefs, len(prefDefs))
	for _, d := range prefDefs {
		p[d.Key] = d.Default
	}
	return p
}

// valid reports whether v is an option of key.
func validPref(key, v string) bool {
	for _, d := range prefDefs {
		if d.Key == key {
			for _, o := range d.Options {
				if o.Value == v {
					return true
				}
			}
		}
	}
	return false
}

// readPrefs parses the cookie; anything unknown or invalid falls back to the
// default, so an old or tampered cookie can never break the page.
func readPrefs(r *http.Request) prefs {
	p := defaultPrefs()
	c, err := r.Cookie(prefsCookie)
	if err != nil {
		return p
	}
	vals, err := url.ParseQuery(c.Value)
	if err != nil {
		return p
	}
	for k := range p {
		if v := vals.Get(k); validPref(k, v) {
			p[k] = v
		}
	}
	return p
}

// encode returns the non-default values in prefDefs order, e.g.
// "cols=3&theme=sepia"; "" when everything is default. It doubles as the
// cache-key component.
func (p prefs) encode() string {
	var b strings.Builder
	for _, d := range prefDefs {
		if v := p[d.Key]; v != d.Default {
			if b.Len() > 0 {
				b.WriteByte('&')
			}
			b.WriteString(d.Key + "=" + v)
		}
	}
	return b.String()
}

// classes is the class list for <html>, one "<key>-<value>" per group.
func (p prefs) classes() string {
	parts := make([]string, 0, len(prefDefs))
	for _, d := range prefDefs {
		parts = append(parts, d.Key+"-"+p[d.Key])
	}
	return strings.Join(parts, " ")
}

// Menu data for the template.
type prefGroup struct {
	Label   string
	Options []prefLink
}

type prefLink struct {
	Label, Hint, URL string
	Active           bool
}

func (p prefs) menu(back string) []prefGroup {
	out := make([]prefGroup, 0, len(prefDefs))
	for _, d := range prefDefs {
		g := prefGroup{Label: d.Label}
		for _, o := range d.Options {
			g.Options = append(g.Options, prefLink{
				Label:  o.Label,
				Hint:   o.Hint,
				URL:    prefsPath + "?" + url.Values{"k": {d.Key}, "v": {o.Value}, "r": {back}}.Encode(),
				Active: p[d.Key] == o.Value,
			})
		}
		out = append(out, g)
	}
	return out
}

// localPath parses a redirect target and keeps it on this site: a path
// starting with a single "/", with its query. Anything else becomes "/".
func localPath(r string) *url.URL {
	root := &url.URL{Path: "/"}
	if !strings.HasPrefix(r, "/") || strings.HasPrefix(r, "//") || strings.Contains(r, "\\") {
		return root
	}
	u, err := url.Parse(r)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil || u.Opaque != "" ||
		!strings.HasPrefix(u.Path, "/") || strings.HasPrefix(u.Path, "//") {
		return root
	}
	return &url.URL{Path: u.Path, RawQuery: u.RawQuery}
}

// setDisplay handles /display?k=&v=&r= and /display?reset=1&r=.
func (s *Server) setDisplay(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	p := readPrefs(r)
	if q.Has("reset") {
		p = defaultPrefs()
	} else if k, v := q.Get("k"), q.Get("v"); validPref(k, v) {
		p[k] = v
	}
	c := &http.Cookie{
		Name:     prefsCookie,
		Value:    p.encode(),
		Path:     "/",
		MaxAge:   365 * 24 * 60 * 60,
		Expires:  s.now().Add(365 * 24 * time.Hour),
		HttpOnly: true,
		Secure:   secure(r),
		SameSite: http.SameSiteLaxMode,
	}
	if c.Value == "" {
		c.MaxAge, c.Expires = -1, time.Unix(0, 0)
	}
	http.SetCookie(w, c)
	w.Header().Set("Cache-Control", "no-store")
	// Land with the menu still open so several settings can be tried in a row.
	back := localPath(q.Get("r"))
	bq := back.Query()
	bq.Set("menu", "1")
	back.RawQuery = bq.Encode()
	http.Redirect(w, r, back.String(), http.StatusSeeOther)
}
