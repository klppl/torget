package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/klppl/torget/internal/canon"
	"github.com/klppl/torget/internal/model"
)

// The JSON API under /api/v1 serves the iOS app. It is read-only and ignores
// cookies: the client keeps its own settings and sends them as parameters.

// apiExcluded are sources the API never returns, whatever ?hide= says.
var apiExcluded = []string{"feber"}

type apiSourceList struct {
	Sources []apiSource `json:"sources"`
}

type apiSource struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	Short string `json:"short"`
}

type apiStoryList struct {
	Stories []apiStoryItem `json:"stories"`
}

type apiStoryItem struct {
	ID        int64         `json:"id"`
	Title     string        `json:"title"`
	URL       string        `json:"url"`    // article, or the discussion when there is none
	Domain    string        `json:"domain"` // "" for self-posts
	SelfPost  bool          `json:"self_post"`
	PostedAt  *time.Time    `json:"posted_at"`
	FirstSeen *time.Time    `json:"first_seen"`
	Sightings []apiSighting `json:"sightings"`
}

type apiStoryDetail struct {
	apiStoryItem
	Key string `json:"key"`
}

type apiSighting struct {
	Source      string     `json:"source"`
	URL         string     `json:"url"` // discussion
	Points      *int       `json:"points"`
	Comments    *int       `json:"comments"`
	Rank        *int       `json:"rank"`
	ListSize    int        `json:"list_size"`
	OnFrontPage bool       `json:"on_front_page"`
	GainPerHour float64    `json:"gain_per_hour"`
	FirstSeen   *time.Time `json:"first_seen"`
	LastSeen    *time.Time `json:"last_seen"`
	History     []apiPoint `json:"history,omitempty"` // story detail only, oldest first
}

type apiPoint struct {
	At       *time.Time `json:"at"`
	Points   *int       `json:"points"`
	Comments *int       `json:"comments"`
	Rank     *int       `json:"rank"`
}

type apiError struct {
	Error string `json:"error"`
}

func (s *Server) apiSources(w http.ResponseWriter, r *http.Request) {
	s.serveAPI(w, r, "api|sources", func() (any, error) {
		out := apiSourceList{Sources: []apiSource{}}
		for _, si := range s.sources {
			if !slices.Contains(apiExcluded, si.Name) {
				out.Sources = append(out.Sources, apiSource{Name: si.Name, Label: si.Label, Short: si.Short})
			}
		}
		return out, nil
	})
}

func (s *Server) apiStories(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	view := q.Get("view")
	switch view {
	case "":
		view = viewHot
	case viewHot, viewRising, viewNew, viewTop:
	default:
		writeAPIError(w, http.StatusBadRequest, "invalid view")
		return
	}
	if t := q.Get("t"); t != "" && !slices.ContainsFunc(windows, func(win window) bool { return win.label == t }) {
		writeAPIError(w, http.StatusBadRequest, "invalid t")
		return
	}
	s.apiList(w, r, request{view: view, win: s.window(r, view)})
}

func (s *Server) apiSearch(w http.ResponseWriter, r *http.Request) {
	s.apiList(w, r, request{view: viewSearch, query: searchText(r.URL.Query().Get("q"))})
}

// apiList answers with the stories of rq, after adding the show and hide
// parameters to it.
func (s *Server) apiList(w http.ResponseWriter, r *http.Request, rq request) {
	rq.prefs = defaultPrefs()
	if v := r.URL.Query().Get("show"); v != "" {
		if !validPref("show", v) {
			writeAPIError(w, http.StatusBadRequest, "invalid show")
			return
		}
		rq.prefs["show"] = v
	}
	rq.hidden = s.apiHidden(r)
	key := fmt.Sprintf("api|%s|%s|%s|%s|%q", rq.view, strings.Join(rq.hidden, ","), rq.win.d, rq.prefs["show"], rq.query)
	s.serveAPI(w, r, key, func() (any, error) {
		stories, _, err := s.list(r, rq, s.now())
		if err != nil {
			return nil, err
		}
		out := apiStoryList{Stories: make([]apiStoryItem, 0, len(stories))}
		for _, st := range stories {
			out.Stories = append(out.Stories, s.apiItem(st))
		}
		return out, nil
	})
}

func (s *Server) apiStory(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeAPIError(w, http.StatusNotFound, "not found")
		return
	}
	s.serveAPI(w, r, fmt.Sprintf("api|story|%d", id), func() (any, error) {
		st, hist, err := s.store.Story(r.Context(), id)
		if err != nil {
			return nil, err
		}
		st.Sightings = slices.DeleteFunc(st.Sightings, func(sg model.Sighting) bool {
			return slices.Contains(apiExcluded, sg.Source)
		})
		if len(st.Sightings) == 0 {
			return nil, model.ErrNotFound
		}
		out := apiStoryDetail{apiStoryItem: s.apiItem(st), Key: st.Key}
		for i, sg := range s.orderSightings(st.Sightings) {
			for _, p := range thin(hist[sg.ID]) {
				out.Sightings[i].History = append(out.Sightings[i].History, apiPoint{
					At: apiTime(p.At), Points: known(p.Score, 0), Comments: known(p.Comments, 0), Rank: known(p.Rank, 1),
				})
			}
		}
		return out, nil
	})
}

// apiHidden is ?hide= plus apiExcluded: known names, sorted and unique.
func (s *Server) apiHidden(r *http.Request) []string {
	var hidden []string
	if r.URL.Query().Has(hideParam) { // without it hiddenSet reads the cookie
		hidden, _ = s.hiddenSet(r)
	}
	for _, name := range apiExcluded {
		if _, ok := s.byName[name]; ok {
			hidden = append(hidden, name)
		}
	}
	slices.Sort(hidden)
	return slices.Compact(hidden)
}

// apiItem converts st, with its sightings in configured source order.
func (s *Server) apiItem(st model.Story) apiStoryItem {
	it := apiStoryItem{
		ID:        st.ID,
		Title:     st.Title,
		URL:       storyLink(st),
		SelfPost:  st.SelfPost,
		PostedAt:  apiTime(storyTime(st)),
		FirstSeen: apiTime(st.FirstSeen),
		Sightings: make([]apiSighting, 0, len(st.Sightings)),
	}
	if !st.SelfPost {
		it.Domain = canon.DisplayDomain(st.Domain)
	}
	for _, sg := range s.orderSightings(st.Sightings) {
		it.Sightings = append(it.Sightings, apiSighting{
			Source:      sg.Source,
			URL:         sg.DiscussionURL,
			Points:      known(sg.Score, 0),
			Comments:    known(sg.Comments, 0),
			Rank:        known(sg.Rank, 1),
			ListSize:    sg.ListSize,
			OnFrontPage: sg.OnFrontPage,
			GainPerHour: sg.Gain,
			FirstSeen:   apiTime(sg.FirstSeen),
			LastSeen:    apiTime(sg.LastSeen),
		})
	}
	return it
}

// known returns nil for values below lowest, which mean "unknown".
func known(v, lowest int) *int {
	if v < lowest {
		return nil
	}
	return &v
}

// apiTime is t in UTC, nil when zero. Whole seconds, because Swift's ISO 8601
// date decoding rejects fractions.
func apiTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	t = t.UTC().Truncate(time.Second)
	return &t
}

// serveAPI answers with build's value as JSON, through the page cache.
func (s *Server) serveAPI(w http.ResponseWriter, r *http.Request, key string, build func() (any, error)) {
	e, err := s.cached(key, func() (*cacheEntry, error) {
		v, err := build()
		if err != nil {
			return nil, err
		}
		b, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		return entry(b, "application/json"), nil
	})
	if errors.Is(err, model.ErrNotFound) {
		writeAPIError(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		s.log.Error("web: api", "key", key, "err", err)
		writeAPIError(w, http.StatusInternalServerError, "could not load stories")
		return
	}
	writeEntry(w, r, e)
}

func writeAPIError(w http.ResponseWriter, code int, msg string) {
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(apiError{Error: msg})
}
