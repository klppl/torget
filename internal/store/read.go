package store

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode"

	"github.com/klppl/torget/internal/model"
)

// Stories returns stories with PostedAt (FirstSeen when unknown) >= q.Since,
// optionally only those sighted on q.Sources, newest first, at most q.Limit.
// Sightings are loaded with one extra query and, when q.Sources is set,
// limited to those sources. Lists are passed to SQLite as JSON arrays
// (json_each), so there is no bound-parameter limit.
func (db *DB) Stories(ctx context.Context, q model.StoryQuery) ([]model.Story, error) {
	var srcJSON []byte
	if len(q.Sources) > 0 {
		var err error
		if srcJSON, err = json.Marshal(q.Sources); err != nil {
			return nil, err
		}
	}

	var sb strings.Builder
	args := []any{}
	sb.WriteString(`SELECT id, key, url, title, domain, self_post, posted_at, first_seen FROM stories s WHERE 1 = 1`)
	if !q.Since.IsZero() {
		sb.WriteString(` AND posted_at >= ?`)
		args = append(args, q.Since.Unix())
	}
	if srcJSON != nil {
		sb.WriteString(` AND EXISTS (SELECT 1 FROM sightings g WHERE g.story_id = s.id
			AND g.source IN (SELECT value FROM json_each(?)))`)
		args = append(args, string(srcJSON))
	}
	sb.WriteString(` ORDER BY posted_at DESC, id DESC`)
	if q.Limit > 0 {
		sb.WriteString(` LIMIT ?`)
		args = append(args, q.Limit)
	}

	stories, err := db.queryStories(ctx, sb.String(), args...)
	if err != nil {
		return nil, err
	}
	return stories, db.loadSightings(ctx, stories, srcJSON)
}

const storyCols = `s.id, s.key, s.url, s.title, s.domain, s.self_post, s.posted_at, s.first_seen`

// queryStories runs a query selecting storyCols.
func (db *DB) queryStories(ctx context.Context, query string, args ...any) ([]model.Story, error) {
	rows, err := db.r.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var stories []model.Story
	for rows.Next() {
		var s model.Story
		var posted, first int64
		if err := rows.Scan(&s.ID, &s.Key, &s.URL, &s.Title, &s.Domain, &s.SelfPost, &posted, &first); err != nil {
			return nil, err
		}
		s.PostedAt, s.FirstSeen = fromUnix(posted), fromUnix(first)
		stories = append(stories, s)
	}
	return stories, rows.Err()
}

// loadSightings fills Sightings (with ID and Gain) for stories using two
// queries, keeping only sightings from the JSON source list srcJSON if set.
func (db *DB) loadSightings(ctx context.Context, stories []model.Story, srcJSON []byte) error {
	if len(stories) == 0 {
		return nil
	}
	index := make(map[int64]int, len(stories))
	ids := make([]int64, 0, len(stories))
	for i, s := range stories {
		index[s.ID] = i
		ids = append(ids, s.ID)
	}
	idJSON, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	sq := `SELECT g.id, g.story_id, g.source, g.external_id, g.discussion_url, g.score, g.comments,
		g.rank, g.list_size, g.posted_at, g.first_seen, g.last_seen,
		g.last_seen >= COALESCE(ss.last_success, 0)
		FROM sightings g LEFT JOIN source_state ss ON ss.source = g.source
		WHERE g.story_id IN (SELECT value FROM json_each(?))`
	sargs := []any{string(idJSON)}
	if srcJSON != nil {
		sq += ` AND g.source IN (SELECT value FROM json_each(?))`
		sargs = append(sargs, string(srcJSON))
	}
	sq += ` ORDER BY g.story_id, g.first_seen, g.id`
	srows, err := db.r.QueryContext(ctx, sq, sargs...)
	if err != nil {
		return err
	}
	defer srows.Close()
	type ref struct{ story, sighting int }
	refs := map[int64]ref{}
	var sids []int64
	for srows.Next() {
		var g model.Sighting
		var storyID, posted, first, last int64
		if err := srows.Scan(&g.ID, &storyID, &g.Source, &g.ExternalID, &g.DiscussionURL, &g.Score, &g.Comments,
			&g.Rank, &g.ListSize, &posted, &first, &last, &g.OnFrontPage); err != nil {
			return err
		}
		g.PostedAt, g.FirstSeen, g.LastSeen = fromUnix(posted), fromUnix(first), fromUnix(last)
		if i, ok := index[storyID]; ok {
			refs[g.ID] = ref{i, len(stories[i].Sightings)}
			sids = append(sids, g.ID)
			stories[i].Sightings = append(stories[i].Sightings, g)
		}
	}
	if err := srows.Err(); err != nil {
		return err
	}
	srows.Close()

	gains, err := db.gains(ctx, sids)
	if err != nil {
		return err
	}
	for id, gain := range gains {
		r := refs[id]
		stories[r.story].Sightings[r.sighting].Gain = gain
	}
	return nil
}

// minGainHours floors the interval Gain divides by, so two points minutes
// apart do not produce a huge rate.
const minGainHours = 0.25

// gainQuery finds, per sighting, its latest history point and the point Gain
// measures from: the latest one at or before (latest - GainWindow), else the
// earliest. Every lookup is a seek on the (sighting_id, at) primary key.
const gainQuery = `WITH ids(id) AS (SELECT value FROM json_each(?1)),
	last AS (SELECT ids.id,
		(SELECT h.at FROM sighting_history h WHERE h.sighting_id = ids.id ORDER BY h.at DESC LIMIT 1) AS at
		FROM ids),
	pts AS (SELECT last.id, last.at AS last_at, COALESCE(
		(SELECT h.at FROM sighting_history h WHERE h.sighting_id = last.id AND h.at <= last.at - ?2
			ORDER BY h.at DESC LIMIT 1),
		(SELECT h.at FROM sighting_history h WHERE h.sighting_id = last.id ORDER BY h.at LIMIT 1)) AS then_at
		FROM last WHERE last.at IS NOT NULL)
	SELECT pts.id, pts.last_at, a.score, pts.then_at, b.score
	FROM pts
	JOIN sighting_history a ON a.sighting_id = pts.id AND a.at = pts.last_at
	JOIN sighting_history b ON b.sighting_id = pts.id AND b.at = pts.then_at`

// gains computes model.Sighting.Gain for the given sightings in one query.
// Sightings with no gain (unknown score, a single point) are left out.
func (db *DB) gains(ctx context.Context, ids []int64) (map[int64]float64, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	idJSON, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := db.r.QueryContext(ctx, gainQuery, string(idJSON), int64(model.GainWindow/time.Second))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]float64{}
	for rows.Next() {
		var id, lastAt, thenAt int64
		var scoreNow, scoreThen int
		if err := rows.Scan(&id, &lastAt, &scoreNow, &thenAt, &scoreThen); err != nil {
			return nil, err
		}
		if g := gain(scoreThen, scoreNow, thenAt, lastAt); g != 0 {
			out[id] = g
		}
	}
	return out, rows.Err()
}

// gain is points per hour between two history points (unix seconds).
func gain(scoreThen, scoreNow int, thenAt, nowAt int64) float64 {
	if scoreThen == model.Unknown || scoreNow == model.Unknown || nowAt <= thenAt {
		return 0
	}
	hours := math.Max(float64(nowAt-thenAt)/3600, minGainHours)
	return float64(scoreNow-scoreThen) / hours
}

// Story returns one story with all its sightings and each sighting's
// history, oldest point first. It wraps model.ErrNotFound if id is unknown.
func (db *DB) Story(ctx context.Context, id int64) (model.Story, map[int64][]model.Point, error) {
	ss, err := db.queryStories(ctx, `SELECT `+storyCols+` FROM stories s WHERE s.id = ?`, id)
	if err != nil {
		return model.Story{}, nil, err
	}
	if len(ss) == 0 {
		return model.Story{}, nil, fmt.Errorf("store: story %d: %w", id, model.ErrNotFound)
	}
	if err := db.loadSightings(ctx, ss, nil); err != nil {
		return model.Story{}, nil, err
	}
	rows, err := db.r.QueryContext(ctx, `SELECT h.sighting_id, h.at, h.score, h.comments, h.rank
		FROM sightings g JOIN sighting_history h ON h.sighting_id = g.id
		WHERE g.story_id = ? ORDER BY h.sighting_id, h.at`, id)
	if err != nil {
		return model.Story{}, nil, err
	}
	defer rows.Close()
	hist := map[int64][]model.Point{}
	for rows.Next() {
		var sid, at int64
		var p model.Point
		if err := rows.Scan(&sid, &at, &p.Score, &p.Comments, &p.Rank); err != nil {
			return model.Story{}, nil, err
		}
		p.At = fromUnix(at)
		hist[sid] = append(hist[sid], p)
	}
	if err := rows.Err(); err != nil {
		return model.Story{}, nil, err
	}
	return ss[0], hist, nil
}

const (
	searchDefaultLimit = 100
	searchMaxLimit     = 200
	// searchHalfLife: a match's bm25 relevance is divided by
	// 1 + age/searchHalfLife, so a story this old needs twice the relevance
	// of a brand new one to rank level with it.
	searchHalfLife = 48 * time.Hour
)

// Search finds stories whose title or domain match q.Text, over the whole
// database. Ranking: bm25 with the title weighted 2:1 over the domain,
// decayed by age (see searchHalfLife); ties go to the newest. q.Sources
// filters stories and their sightings as in Stories.
func (db *DB) Search(ctx context.Context, q model.SearchQuery) ([]model.Story, error) {
	match := ftsQuery(q.Text)
	if match == "" {
		return nil, nil
	}
	limit := q.Limit
	if limit <= 0 {
		limit = searchDefaultLimit
	}
	limit = min(limit, searchMaxLimit)

	var srcJSON []byte
	if len(q.Sources) > 0 {
		var err error
		if srcJSON, err = json.Marshal(q.Sources); err != nil {
			return nil, err
		}
	}
	var sb strings.Builder
	sb.WriteString(`SELECT ` + storyCols + ` FROM stories_fts JOIN stories s ON s.id = stories_fts.rowid
		WHERE stories_fts MATCH ?1`)
	args := []any{match, db.opts.Now().Unix(), float64(searchHalfLife / time.Second), limit}
	if srcJSON != nil {
		sb.WriteString(` AND EXISTS (SELECT 1 FROM sightings g WHERE g.story_id = s.id
			AND g.source IN (SELECT value FROM json_each(?5)))`)
		args = append(args, string(srcJSON))
	}
	sb.WriteString(` ORDER BY bm25(stories_fts, 2.0, 1.0) / (1.0 + MAX(?2 - s.posted_at, 0) / ?3),
		s.posted_at DESC, s.id DESC LIMIT ?4`)
	stories, err := db.queryStories(ctx, sb.String(), args...)
	if err != nil {
		return nil, err
	}
	return stories, db.loadSightings(ctx, stories, srcJSON)
}

// ftsQuery turns user input into a safe FTS5 query: every run of letters and
// digits becomes a quoted phrase, the last one a prefix match, all ANDed.
// Everything else (quotes, *, -, :, parentheses, ^, +) is a separator, the
// same as for the unicode61 tokenizer, so no FTS syntax survives. Returns ""
// when nothing searchable remains.
func ftsQuery(text string) string {
	words := strings.FieldsFunc(text, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.Is(unicode.Mn, r)
	})
	const maxWords = 16
	if len(words) > maxWords {
		words = words[:maxWords]
	}
	for i, w := range words {
		words[i] = `"` + w + `"`
	}
	if len(words) == 0 {
		return ""
	}
	words[len(words)-1] += "*"
	return strings.Join(words, " AND ")
}

// Statuses reports fetch health for every source that has fetched at least
// once, ordered by source name.
func (db *DB) Statuses(ctx context.Context) ([]model.SourceStatus, error) {
	rows, err := db.r.QueryContext(ctx, `SELECT source, last_success, last_error, last_error_at, failures
		FROM source_state ORDER BY source`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.SourceStatus
	for rows.Next() {
		var s model.SourceStatus
		var succ, errAt int64
		if err := rows.Scan(&s.Source, &succ, &s.LastError, &errAt, &s.Failures); err != nil {
			return nil, err
		}
		s.LastSuccess, s.LastErrorAt = fromUnix(succ), fromUnix(errAt)
		out = append(out, s)
	}
	return out, rows.Err()
}
