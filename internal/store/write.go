package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/klppl/torget/internal/canon"
	"github.com/klppl/torget/internal/model"
	"github.com/klppl/torget/internal/source"
)

// Fuzzy thresholds; tuned in package canon next to the tokenizer.
const (
	sameDomainThreshold = canon.SameDomainThreshold // article vs article on the same domain
	titleOnlyThreshold  = canon.TitleOnlyThreshold  // either side TitleOnly: any domain
)

const maxErrLen = 500

// State returns the saved conditional-GET state for src (zero if none).
func (db *DB) State(ctx context.Context, src string) (source.State, error) {
	var st source.State
	err := db.r.QueryRowContext(ctx,
		`SELECT etag, last_modified FROM source_state WHERE source = ?`, src).
		Scan(&st.ETag, &st.LastModified)
	if errors.Is(err, sql.ErrNoRows) {
		return source.State{}, nil
	}
	return st, err
}

// SaveFetch records a successful fetch of src in one transaction.
//
// A sighting is identified by (src, ExternalID). A known sighting has its
// numbers, rank and last_seen updated and stays on its story. A new one is
// attached to the story with the same canon.Key, else (with Options.Fuzzy) to
// the best fuzzy match, else to a new story. Duplicate ExternalIDs in items
// are ignored after the first; ListSize counts unique items.
func (db *DB) SaveFetch(ctx context.Context, src string, items []model.Item, st source.State, at time.Time) error {
	now := at.Unix()
	uniq := make([]model.Item, 0, len(items))
	seen := make(map[string]bool, len(items))
	for _, it := range items {
		if seen[it.ExternalID] {
			continue
		}
		seen[it.ExternalID] = true
		if it.Source == "" {
			it.Source = src
		}
		uniq = append(uniq, it)
	}
	listSize := len(uniq)

	tx, err := db.w.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var fz *fuzzyIndex // loaded on first need
	for _, it := range uniq {
		var sightingID, storyID int64
		err := tx.QueryRowContext(ctx,
			`SELECT id, story_id FROM sightings WHERE source = ? AND external_id = ?`,
			src, it.ExternalID).Scan(&sightingID, &storyID)
		switch {
		case err == nil:
			_, err = tx.ExecContext(ctx, `UPDATE sightings SET
				discussion_url = ?, score = ?, comments = ?, rank = ?, list_size = ?,
				posted_at = CASE WHEN ? > 0 THEN ? ELSE posted_at END, last_seen = ?
				WHERE id = ?`,
				it.DiscussionURL, it.Score, it.Comments, it.Rank, listSize,
				toUnix(it.PostedAt), toUnix(it.PostedAt), now, sightingID)
		case errors.Is(err, sql.ErrNoRows):
			storyID, err = db.resolveStory(ctx, tx, src, it, now, &fz)
			if err != nil {
				return err
			}
			var res sql.Result
			res, err = tx.ExecContext(ctx, `INSERT INTO sightings
				(story_id, source, external_id, discussion_url, score, comments, rank, list_size, posted_at, first_seen, last_seen)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				storyID, src, it.ExternalID, it.DiscussionURL, it.Score, it.Comments, it.Rank, listSize,
				toUnix(it.PostedAt), now, now)
			if err == nil {
				sightingID, err = res.LastInsertId()
			}
		}
		if err != nil {
			return err
		}
		if err := recordPoint(ctx, tx, sightingID, now, it); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE stories SET
			posted_at = COALESCE((SELECT MIN(posted_at) FROM sightings WHERE story_id = ? AND posted_at > 0), first_seen),
			last_seen = MAX(last_seen, ?)
			WHERE id = ?`, storyID, now, storyID); err != nil {
			return err
		}
	}

	if _, err := tx.ExecContext(ctx, `INSERT INTO source_state
		(source, etag, last_modified, last_success, last_error, last_error_at, failures)
		VALUES (?, ?, ?, ?, '', 0, 0)
		ON CONFLICT(source) DO UPDATE SET
			etag = excluded.etag, last_modified = excluded.last_modified,
			last_success = excluded.last_success, last_error = '', last_error_at = 0, failures = 0`,
		src, st.ETag, st.LastModified, now); err != nil {
		return err
	}
	return tx.Commit()
}

// recordPoint adds a history point for a sighting unless its score, comments
// and rank equal those of its latest point. Two fetches in the same second
// keep the later values.
func recordPoint(ctx context.Context, tx *sql.Tx, sightingID, now int64, it model.Item) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO sighting_history (sighting_id, at, score, comments, rank)
		SELECT ?1, ?2, ?3, ?4, ?5 WHERE NOT EXISTS (
			SELECT 1 FROM (SELECT score, comments, rank FROM sighting_history
				WHERE sighting_id = ?1 ORDER BY at DESC LIMIT 1) p
			WHERE p.score = ?3 AND p.comments = ?4 AND p.rank = ?5)
		ON CONFLICT (sighting_id, at) DO UPDATE SET
			score = excluded.score, comments = excluded.comments, rank = excluded.rank`,
		sightingID, now, it.Score, it.Comments, it.Rank)
	return err
}

// resolveStory finds or creates the story a new sighting belongs to.
func (db *DB) resolveStory(ctx context.Context, tx *sql.Tx, src string, it model.Item, now int64, fz **fuzzyIndex) (int64, error) {
	key, self := canon.Key(it)
	var id int64
	err := tx.QueryRowContext(ctx, `SELECT id FROM stories WHERE key = ?`, key).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}

	url, domain := key, canon.Domain(key)
	if self {
		url, domain = it.DiscussionURL, ""
	}
	tokens := canon.TitleTokens(it.Title)

	if db.opts.Fuzzy {
		if *fz == nil {
			if *fz, err = loadFuzzy(ctx, tx, now-int64(db.opts.FuzzyWindow/time.Second)); err != nil {
				return 0, err
			}
		}
		if c := (*fz).match(src, it.TitleOnly, self, domain, tokens); c != nil {
			if c.titleOnly && !it.TitleOnly {
				// Upgrade: a real item replaces the title-only placeholder.
				if _, err := tx.ExecContext(ctx, `UPDATE stories SET
					key = ?, url = ?, title = ?, domain = ?, self_post = ?, title_only = 0, tokens = ?
					WHERE id = ?`,
					key, url, it.Title, domain, self, strings.Join(tokens, " "), c.id); err != nil {
					return 0, err
				}
				c.titleOnly, c.selfPost, c.domain, c.tokens = false, self, domain, tokens
			}
			c.sources[src] = true
			return c.id, nil
		}
	}

	posted := toUnix(it.PostedAt)
	if posted == 0 {
		posted = now
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO stories
		(key, url, title, domain, self_post, title_only, tokens, posted_at, first_seen, last_seen)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		key, url, it.Title, domain, self, it.TitleOnly, strings.Join(tokens, " "), posted, now, now)
	if err != nil {
		return 0, err
	}
	if id, err = res.LastInsertId(); err != nil {
		return 0, err
	}
	if *fz != nil {
		(*fz).add(&candidate{id: id, domain: domain, selfPost: self, titleOnly: it.TitleOnly,
			tokens: tokens, sources: map[string]bool{src: true}})
	}
	return id, nil
}

type candidate struct {
	id        int64
	domain    string
	selfPost  bool
	titleOnly bool
	tokens    []string
	sources   map[string]bool // sources already sighted on this story
}

// fuzzyIndex holds the stories inside the fuzzy window for one SaveFetch.
type fuzzyIndex struct{ cands []*candidate }

func loadFuzzy(ctx context.Context, tx *sql.Tx, since int64) (*fuzzyIndex, error) {
	rows, err := tx.QueryContext(ctx, `SELECT s.id, s.domain, s.self_post, s.title_only, s.tokens,
		(SELECT group_concat(DISTINCT g.source) FROM sightings g WHERE g.story_id = s.id)
		FROM stories s WHERE s.first_seen >= ?`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	fz := &fuzzyIndex{}
	for rows.Next() {
		c := &candidate{sources: map[string]bool{}}
		var tokens string
		var srcs sql.NullString
		if err := rows.Scan(&c.id, &c.domain, &c.selfPost, &c.titleOnly, &tokens, &srcs); err != nil {
			return nil, err
		}
		c.tokens = strings.Fields(tokens)
		if srcs.Valid {
			for _, s := range strings.Split(srcs.String, ",") {
				c.sources[s] = true
			}
		}
		fz.cands = append(fz.cands, c)
	}
	return fz, rows.Err()
}

func (fz *fuzzyIndex) add(c *candidate) { fz.cands = append(fz.cands, c) }

// match returns the most similar candidate story, or nil.
//
//   - Either side TitleOnly: any domain, Similarity >= titleOnlyThreshold.
//   - Otherwise self-posts never fuzzy-match (they have no shared article).
//   - Otherwise same domain, Similarity >= sameDomainThreshold.
//
// A story that already has a sighting from src is skipped: one site's list
// never holds the same story twice, so two items from it are distinct.
func (fz *fuzzyIndex) match(src string, titleOnly, self bool, domain string, tokens []string) *candidate {
	var best *candidate
	bestSim := 0.0
	for _, c := range fz.cands {
		if c.sources[src] {
			continue
		}
		var thr float64
		switch {
		case titleOnly || c.titleOnly:
			thr = titleOnlyThreshold
		case self || c.selfPost:
			continue
		case domain != "" && c.domain == domain:
			thr = sameDomainThreshold
		default:
			continue
		}
		if sim := canon.Similarity(tokens, c.tokens); sim >= thr && sim > bestSim {
			best, bestSim = c, sim
		}
	}
	return best
}

// MarkNotModified records a 304 for src: its items from the previous
// successful fetch are still on the front page.
func (db *DB) MarkNotModified(ctx context.Context, src string, at time.Time) error {
	now := at.Unix()
	tx, err := db.w.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var prev int64
	err = tx.QueryRowContext(ctx, `SELECT last_success FROM source_state WHERE source = ?`, src).Scan(&prev)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if prev > 0 && prev < now {
		if _, err := tx.ExecContext(ctx, `UPDATE stories SET last_seen = MAX(last_seen, ?)
			WHERE id IN (SELECT story_id FROM sightings WHERE source = ? AND last_seen = ?)`,
			now, src, prev); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE sightings SET last_seen = ? WHERE source = ? AND last_seen = ?`,
			now, src, prev); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO source_state (source, last_success) VALUES (?, ?)
		ON CONFLICT(source) DO UPDATE SET
			last_success = excluded.last_success, last_error = '', last_error_at = 0, failures = 0`,
		src, now); err != nil {
		return err
	}
	return tx.Commit()
}

// SaveError records a failed fetch of src.
func (db *DB) SaveError(ctx context.Context, src string, ferr error, at time.Time) error {
	msg := "unknown error"
	if ferr != nil {
		msg = ferr.Error()
	}
	if len(msg) > maxErrLen {
		msg = msg[:maxErrLen]
	}
	_, err := db.w.ExecContext(ctx, `INSERT INTO source_state (source, last_error, last_error_at, failures)
		VALUES (?, ?, ?, 1)
		ON CONFLICT(source) DO UPDATE SET
			last_error = excluded.last_error, last_error_at = excluded.last_error_at,
			failures = failures + 1`,
		src, msg, at.Unix())
	return err
}

// Prune deletes sightings last seen before `before`, then stories left
// without sightings, then history points older than `before` (points of
// deleted sightings go by cascade). A surviving sighting keeps its latest
// point even if older, as the baseline for change detection and Gain.
// It returns the number of stories deleted.
func (db *DB) Prune(ctx context.Context, before time.Time) (int, error) {
	tx, err := db.w.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM sightings WHERE last_seen < ?`, before.Unix()); err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx,
		`DELETE FROM stories WHERE NOT EXISTS (SELECT 1 FROM sightings WHERE story_id = stories.id)`)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sighting_history WHERE at < ?1
		AND at < (SELECT MAX(h.at) FROM sighting_history h WHERE h.sighting_id = sighting_history.sighting_id)`,
		before.Unix()); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	// Cheap; lets SQLite refresh planner statistics where useful.
	if _, err := db.w.ExecContext(ctx, `PRAGMA optimize`); err != nil {
		return int(n), err
	}
	return int(n), nil
}
