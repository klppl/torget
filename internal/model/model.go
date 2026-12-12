// Package model holds the types shared between sources, the store, ranking
// and the web layer. It has no dependencies on other internal packages.
package model

import "time"

// Unknown marks a Score or Comments value the source does not provide
// (Feber, Digg sitemap).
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
	TitleOnly     bool      // item has no article URL we can trust for dedup (Digg); fuzzy matching may join it across domains
}

// Sighting is one appearance of a story on one source.
type Sighting struct {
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
