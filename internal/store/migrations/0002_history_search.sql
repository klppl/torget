-- 0002: score history per sighting, and full-text search over stories.

-- One row per observed change of a sighting's numbers (SaveFetch only inserts
-- a point when score, comments or rank differ from the previous point).
CREATE TABLE sighting_history (
    sighting_id INTEGER NOT NULL REFERENCES sightings(id) ON DELETE CASCADE,
    at          INTEGER NOT NULL, -- unix seconds
    score       INTEGER NOT NULL, -- or -1 (unknown)
    comments    INTEGER NOT NULL, -- or -1 (unknown)
    rank        INTEGER NOT NULL,
    PRIMARY KEY (sighting_id, at)
) WITHOUT ROWID;

INSERT INTO sighting_history (sighting_id, at, score, comments, rank)
    SELECT id, last_seen, score, comments, rank FROM sightings;

-- External-content FTS5 index on stories(title, domain), kept in sync by
-- triggers. Chosen over a contentless table kept in sync from Go because the
-- triggers cover every write path (inserts, title-only upgrades, prunes)
-- inside the same transaction, the text is not stored twice, and 'rebuild'
-- works for backfilling. remove_diacritics 2 folds å/ä/ö etc., so
-- "räksmörgås" and "raksmorgas" match each other.
CREATE VIRTUAL TABLE stories_fts USING fts5(
    title, domain,
    content = 'stories', content_rowid = 'id',
    tokenize = 'unicode61 remove_diacritics 2'
);

CREATE TRIGGER stories_fts_ai AFTER INSERT ON stories BEGIN
    INSERT INTO stories_fts (rowid, title, domain) VALUES (new.id, new.title, new.domain);
END;
CREATE TRIGGER stories_fts_ad AFTER DELETE ON stories BEGIN
    INSERT INTO stories_fts (stories_fts, rowid, title, domain) VALUES ('delete', old.id, old.title, old.domain);
END;
CREATE TRIGGER stories_fts_au AFTER UPDATE OF title, domain ON stories BEGIN
    INSERT INTO stories_fts (stories_fts, rowid, title, domain) VALUES ('delete', old.id, old.title, old.domain);
    INSERT INTO stories_fts (rowid, title, domain) VALUES (new.id, new.title, new.domain);
END;

INSERT INTO stories_fts (stories_fts) VALUES ('rebuild');
