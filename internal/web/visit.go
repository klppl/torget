package web

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

// New since your last visit. The torget_visit cookie holds two unix times,
// "mark.last": last is the latest list-page view, mark is where the current
// session started reading. A gap of more than sessionGap starts a new
// session, which moves mark to the previous last. Stories first seen after
// mark are highlighted.

const (
	visitCookie    = "torget_visit"
	visitResetPath = "/visit/reset"
	sessionGap     = 30 * time.Minute
)

// readVisit parses the cookie; anything invalid counts as a first visit.
func readVisit(r *http.Request) (mark, last int64) {
	c, err := r.Cookie(visitCookie)
	if err != nil {
		return 0, 0
	}
	a, b, ok := strings.Cut(c.Value, ".")
	if !ok {
		return 0, 0
	}
	m, err1 := strconv.ParseInt(a, 10, 64)
	l, err2 := strconv.ParseInt(b, 10, 64)
	if err1 != nil || err2 != nil || m < 0 || l <= 0 {
		return 0, 0
	}
	return m, l
}

// visit updates the cookie for a list-page view and returns the mark,
// rounded down to the minute (it is part of the cache key); zero when there
// is none yet.
func (s *Server) visit(w http.ResponseWriter, r *http.Request) time.Time {
	now := s.now().Unix()
	mark, last := readVisit(r)
	if last > 0 && now-last > int64(sessionGap/time.Second) {
		mark = last
	}
	s.setVisitCookie(w, r, mark, now)
	if mark == 0 {
		return time.Time{}
	}
	return time.Unix(mark, 0).UTC().Truncate(time.Minute)
}

func (s *Server) setVisitCookie(w http.ResponseWriter, r *http.Request, mark, last int64) {
	http.SetCookie(w, &http.Cookie{
		Name:     visitCookie,
		Value:    strconv.FormatInt(mark, 10) + "." + strconv.FormatInt(last, 10),
		Path:     "/",
		MaxAge:   365 * 24 * 60 * 60,
		Expires:  s.now().Add(365 * 24 * time.Hour),
		HttpOnly: true,
		Secure:   secure(r),
		SameSite: http.SameSiteLaxMode,
	})
}

// resetVisit handles /visit/reset?r=<path>: everything seen so far is read.
func (s *Server) resetVisit(w http.ResponseWriter, r *http.Request) {
	now := s.now().Unix()
	s.setVisitCookie(w, r, now, now)
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, localPath(r.URL.Query().Get("r")).String(), http.StatusSeeOther)
}

// secure reports whether the request arrived over TLS, directly or via a
// proxy, so cookies get the Secure flag.
func secure(r *http.Request) bool {
	return r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
}
