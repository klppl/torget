// Package model holds the types shared between sources, the store, ranking
// and the web layer. It has no dependencies on other internal packages.
package model

import (
	"errors"
	"time"
)

// Unknown marks a Score or Comments value the source does not provide
// (e.g. Feber).
const Unknown = -1

// Item is one entry as a source reports it, before deduplication.
type Item struct {
	Source        string    // config name of the source, e.g. "hn", "lobsters"
	ExternalID    string    // stable id within the source
	Title         string    // plain text, HTML entities already decoded
	URL           string    // external article URL; "" for self-posts / discussion-only items
	DiscussionURL string    // where the thread lives on the source site; always set
	Score         int       // points/votes, or Unknown
	Comments      int       // comment count, or Unknown
	Rank          int       // 1-based position in the source's current list
	Author        string    // optional
	PostedAt      time.Time // when it was submitted; zero if unknown
	TitleOnly     bool      // item has no article URL we can trust for dedup (e.g. sitemap-only sources); fuzzy matching may join it across domains
}

// ErrNotFound is returned by lookups (e.g. a story id) that match nothing.
var ErrNotFound = errors.New("not found")

// GainWindow is how far back Sighting.Gain looks.
const GainWindow = 2 * time.Hour

// Sighting is one appearance of a story on one source.
type Sighting struct {
	ID            int64 // database id; keys Story history
	Source        string
	ExternalID    string
	DiscussionURL string
	Score         int  // or Unknown
	Comments      int  // or Unknown
	Rank          int  // last known 1-based rank
	ListSize      int  // number of items in the batch that rank came from
	OnFrontPage   bool // seen in the source's most recent successful fetch
	PostedAt      time.Time
	FirstSeen     time.Time
	LastSeen      time.Time
	// Gain is points gained per hour over roughly the last GainWindow
	// (or since first seen, if younger), from the score history. 0 when the
	// source has no scores or there is not enough history yet.
	Gain float64
}

// Point is one recorded state of a sighting, for history charts.
type Point struct {
	At       time.Time
	Score    int
	Comments int
	Rank     int
}

// SearchQuery is a full-text search over story titles and domains.
type SearchQuery struct {
	Text    string   // user input; the store sanitizes it for FTS
	Sources []string // as in StoryQuery
	Limit   int      // 0 = store default (100)
}

// Story is a deduplicated entry: one canonical URL (or discussion URL for
// self-posts) with every place it was seen.
type Story struct {
	ID        int64
	Key       string // canonical URL, or canonical discussion URL for self-posts
	URL       string // link the title points to: article URL, or first discussion URL for self-posts
	Title     string
	Domain    string // host without www., "" for self-posts
	SelfPost  bool
	PostedAt  time.Time // earliest PostedAt across sightings (FirstSeen if unknown)
	FirstSeen time.Time
	Sightings []Sighting
}

// Order selects how a story list is sorted.
type Order int

const (
	OrderHot Order = iota // ranked by rank.Score
	OrderNew              // newest PostedAt first
)

// StoryQuery asks the store for candidate stories.
type StoryQuery struct {
	Sources []string  // only stories with at least one sighting from these; empty = all
	Since   time.Time // only stories with PostedAt (or FirstSeen) after this
	Limit   int       // 0 = no limit
}

// SourceStatus describes the fetch health of one source, for /healthz.
type SourceStatus struct {
	Source      string
	LastSuccess time.Time
	LastError   string
	LastErrorAt time.Time
	Failures    int // consecutive failures
}
