package web

import (
	"net/http"
	"strings"
	"testing"
)

func prefsCookieFrom(rec interface{ Result() *http.Response }) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == prefsCookie {
			return c
		}
	}
	return nil
}

func TestDisplaySetAndApply(t *testing.T) {
	s := newTest(t, &fakeStore{stories: testStories()})

	rec := get(t, s, "/display?k=cols&v=3&r=/new")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/new?menu=1" {
		t.Fatalf("redirect: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	c := prefsCookieFrom(rec)
	if c == nil || c.Value != "cols=3" {
		t.Fatalf("cookie: %+v", c)
	}

	// A second setting keeps the first.
	rec = get(t, s, "/display?k=theme&v=sepia&r=/", withCookie(c))
	c = prefsCookieFrom(rec)
	if c == nil || c.Value != "cols=3&theme=sepia" {
		t.Fatalf("cookie after second set: %+v", c)
	}

	body := get(t, s, "/?menu=1", withCookie(c)).Body.String()
	mustContain(t, body,
		`class="density-compact cols-3 layout-rows theme-sepia font-sans badges-full numbers-off show-all"`,
		`<details class="pop" id="display" open>`,
		`href="/display?k=cols&amp;r=%2F&amp;v=3" aria-current="true"`,
	)
	// Without menu=1 the menu is closed, and the cache keeps the two apart.
	if b := get(t, s, "/", withCookie(c)).Body.String(); strings.Contains(b, `id="display" open`) {
		t.Error("menu should be closed without ?menu=1")
	}
}

func TestDisplayRejectsBadInput(t *testing.T) {
	s := newTest(t, &fakeStore{stories: testStories()})

	// Unknown key/value and an off-site redirect are ignored.
	rec := get(t, s, "/display?k=cols&v=99&r=https://evil.example/")
	if loc := rec.Header().Get("Location"); loc != "/?menu=1" {
		t.Errorf("redirect escaped: %q", loc)
	}
	if c := prefsCookieFrom(rec); c == nil || c.MaxAge >= 0 {
		t.Errorf("all-default prefs should delete the cookie: %+v", c)
	}

	// A tampered cookie falls back to defaults without breaking the page.
	bad := &http.Cookie{Name: prefsCookie, Value: "cols=7&theme=<script>&layout=cards"}
	body := get(t, s, "/", withCookie(bad)).Body.String()
	mustContain(t, body, `class="density-compact cols-1 layout-cards theme-auto`)
	if strings.Contains(body, "<script>") {
		t.Error("cookie value reflected into page")
	}
}

func TestDisplayReset(t *testing.T) {
	s := newTest(t, &fakeStore{stories: testStories()})
	c := &http.Cookie{Name: prefsCookie, Value: "cols=2&badges=dots"}
	rec := get(t, s, "/display?reset=1&r=/new", withCookie(c))
	if got := prefsCookieFrom(rec); got == nil || got.MaxAge >= 0 {
		t.Fatalf("reset should delete cookie: %+v", got)
	}
}

func TestShowCrossPostedOnly(t *testing.T) {
	s := newTest(t, &fakeStore{stories: testStories()})
	c := &http.Cookie{Name: prefsCookie, Value: "show=multi"}
	body := get(t, s, "/", withCookie(c)).Body.String()
	mustContain(t, body, "Rust 2.0 released")
	if strings.Contains(body, "Svensk nyhet") || strings.Contains(body, "Ask Tildes") {
		t.Error("single-source stories should be hidden")
	}

	// Nothing cross-posted: a helpful empty state.
	s2 := newTest(t, &fakeStore{stories: testStories()[1:]})
	mustContain(t, get(t, s2, "/", withCookie(c)).Body.String(), "No story is on two sources right now.")
}

func TestPrefsEncodeOrder(t *testing.T) {
	p := defaultPrefs()
	if p.encode() != "" {
		t.Errorf("defaults should encode empty, got %q", p.encode())
	}
	p["numbers"], p["density"] = "on", "dense"
	if got := p.encode(); got != "density=dense&numbers=on" {
		t.Errorf("encode = %q", got)
	}
	for _, d := range prefDefs {
		if !validPref(d.Key, d.Default) {
			t.Errorf("%s: default %q is not an option", d.Key, d.Default)
		}
	}
}
