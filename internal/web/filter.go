package web

import (
	"net/http"
	"slices"
	"strings"
	"time"
)

const (
	hideParam  = "hide"
	hideCookie = "torget_hide"
)

// hiddenSet returns the sorted, de-duplicated names of known sources the
// visitor has hidden. The ?hide= query parameter wins (fromQuery is true);
// otherwise the torget_hide cookie applies. Unknown names are dropped.
func (s *Server) hiddenSet(r *http.Request) (hidden []string, fromQuery bool) {
	var raw []string
	if vals, ok := r.URL.Query()[hideParam]; ok {
		raw, fromQuery = vals, true
	} else if c, err := r.Cookie(hideCookie); err == nil {
		raw = []string{c.Value}
	}
	for _, v := range raw {
		for name := range strings.SplitSeq(v, ",") {
			name = strings.ToLower(strings.TrimSpace(name))
			if _, ok := s.byName[name]; ok && !slices.Contains(hidden, name) {
				hidden = append(hidden, name)
			}
		}
	}
	slices.Sort(hidden)
	return hidden, fromQuery
}

// setHideCookie persists hidden, or deletes the cookie when nothing is hidden.
func (s *Server) setHideCookie(w http.ResponseWriter, r *http.Request, hidden []string) {
	c := &http.Cookie{
		Name:     hideCookie,
		Value:    strings.Join(hidden, ","),
		Path:     "/",
		MaxAge:   365 * 24 * 60 * 60,
		Expires:  s.now().Add(365 * 24 * time.Hour),
		HttpOnly: true,
		Secure:   r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
		SameSite: http.SameSiteLaxMode,
	}
	if len(hidden) == 0 {
		c.Value, c.MaxAge, c.Expires = "", -1, time.Unix(0, 0)
	}
	http.SetCookie(w, c)
}

// enabled returns the configured source names not in hidden, in config order.
func (s *Server) enabled(hidden []string) []string {
	out := make([]string, 0, len(s.sources))
	for _, si := range s.sources {
		if !slices.Contains(hidden, si.Name) {
			out = append(out, si.Name)
		}
	}
	return out
}

// cssClass turns a source name into a safe CSS class: "src-" followed by
// lower-case letters, digits and dashes.
func cssClass(name string) string {
	var b strings.Builder
	b.WriteString("src-")
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	return b.String()
}
