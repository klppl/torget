package web

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

type healthReport struct {
	Status  string         `json:"status"`
	DB      string         `json:"db"`
	Sources []healthSource `json:"sources"`
}

type healthSource struct {
	Source      string     `json:"source"`
	LastSuccess *time.Time `json:"last_success"` // null if never
	Failures    int        `json:"failures"`
	LastError   string     `json:"last_error"`
}

// healthz reports database reachability and per-source fetch health. Error
// details go to the log, not the response.
func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()

	rep := healthReport{Status: "ok", DB: "ok", Sources: []healthSource{}}
	code := http.StatusOK
	if err := s.store.Ping(ctx); err != nil {
		s.log.Error("web: healthz ping", "err", err)
		rep.Status, rep.DB = "error", "error"
		code = http.StatusServiceUnavailable
	} else if sts, err := s.store.Statuses(ctx); err != nil {
		s.log.Error("web: healthz statuses", "err", err)
	} else {
		for _, st := range sts {
			hs := healthSource{Source: st.Source, Failures: st.Failures, LastError: st.LastError}
			if !st.LastSuccess.IsZero() {
				t := st.LastSuccess.UTC()
				hs.LastSuccess = &t
			}
			rep.Sources = append(rep.Sources, hs)
		}
	}

	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(rep)
}
