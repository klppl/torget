package store

import (
	"context"
	"encoding/json"
	"strings"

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

	rows, err := db.r.QueryContext(ctx, sb.String(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var stories []model.Story
	index := map[int64]int{}
	ids := []int64{}
	for rows.Next() {
		var s model.Story
		var posted, first int64
		if err := rows.Scan(&s.ID, &s.Key, &s.URL, &s.Title, &s.Domain, &s.SelfPost, &posted, &first); err != nil {
			return nil, err
		}
		s.PostedAt, s.FirstSeen = fromUnix(posted), fromUnix(first)
		index[s.ID] = len(stories)
		ids = append(ids, s.ID)
		stories = append(stories, s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if len(stories) == 0 {
		return stories, nil
	}

	idJSON, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	sq := `SELECT g.story_id, g.source, g.external_id, g.discussion_url, g.score, g.comments,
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
		return nil, err
	}
	defer srows.Close()
	for srows.Next() {
		var g model.Sighting
		var storyID, posted, first, last int64
		if err := srows.Scan(&storyID, &g.Source, &g.ExternalID, &g.DiscussionURL, &g.Score, &g.Comments,
			&g.Rank, &g.ListSize, &posted, &first, &last, &g.OnFrontPage); err != nil {
			return nil, err
		}
		g.PostedAt, g.FirstSeen, g.LastSeen = fromUnix(posted), fromUnix(first), fromUnix(last)
		if i, ok := index[storyID]; ok {
			stories[i].Sightings = append(stories[i].Sightings, g)
		}
	}
	return stories, srows.Err()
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
