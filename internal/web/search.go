package web

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/klppl/torget/internal/model"
)

const searchMax = 200 // characters

// searchText normalizes user input: valid UTF-8, runs of white space
// collapsed, trimmed, at most searchMax characters.
func searchText(q string) string {
	q = strings.Join(strings.Fields(strings.ToValidUTF8(q, "")), " ")
	if utf8.RuneCountInString(q) > searchMax {
		q = string([]rune(q)[:searchMax])
		q = strings.TrimSpace(q)
	}
	return q
}

// searchResults runs the search over the enabled sources. An empty query
// does not touch the store.
func (s *Server) searchResults(r *http.Request, rq request) (stories []model.Story, allHidden bool, err error) {
	if rq.query == "" {
		return nil, false, nil
	}
	enabled := s.enabled(rq.hidden)
	if len(s.sources) > 0 && len(enabled) == 0 {
		return nil, true, nil
	}
	stories, err = s.store.Search(r.Context(), model.SearchQuery{Text: rq.query, Sources: enabled})
	if err != nil {
		return nil, false, err
	}
	return s.onlyEnabled(stories, enabled), false, nil
}
