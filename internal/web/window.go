package web

import (
	"net/http"
	"net/url"
	"time"
)

// window is how far back a list view looks. label is the ?t= value of a
// chip, or "" for a configured default that matches no chip.
type window struct {
	label string
	d     time.Duration
}

// windows are the time-window chips, in display order.
var windows = []window{
	{"24h", 24 * time.Hour},
	{"48h", 48 * time.Hour},
	{"7d", 7 * 24 * time.Hour},
}

// defWindow is the window a view uses without ?t=: 24h for Top,
// Options.Window (48h unless configured) for the others and the feed.
func (s *Server) defWindow(view string) window {
	d := s.opts.Window
	if view == viewTop {
		d = 24 * time.Hour
	}
	for _, w := range windows {
		if w.d == d {
			return w
		}
	}
	return window{d: d}
}

// window parses ?t=; anything but a chip value gives the view's default.
func (s *Server) window(r *http.Request, view string) window {
	t := r.URL.Query().Get("t")
	for _, w := range windows {
		if w.label == t {
			return w
		}
	}
	return s.defWindow(view)
}

// windowQuery is the ?t= value to put in links for w: "" for the default.
func (s *Server) windowQuery(view string, w window) string {
	if w == s.defWindow(view) {
		return ""
	}
	return w.label
}

type windowChip struct {
	Label, URL string
	Active     bool
}

// windowChips returns the chips for a list view, linking to the same view.
func (s *Server) windowChips(view string, cur window) []windowChip {
	path, ok := viewPaths[view]
	if !ok || view == viewSearch {
		return nil
	}
	out := make([]windowChip, 0, len(windows))
	for _, w := range windows {
		u := path
		if t := s.windowQuery(view, w); t != "" {
			u += "?" + url.Values{"t": {t}}.Encode()
		}
		out = append(out, windowChip{Label: w.label, URL: u, Active: w.d == cur.d})
	}
	return out
}
