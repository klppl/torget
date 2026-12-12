-- 0001: initial schema. All times are unix seconds; 0 means unknown/never.
-- Unknown score/comments are stored as -1 (model.Unknown).

CREATE TABLE stories (
    id         INTEGER PRIMARY KEY,
    key        TEXT    NOT NULL UNIQUE,      -- canon.Key: canonical article URL or discussion URL
    url        TEXT    NOT NULL DEFAULT '',  -- link target: key for articles, discussion URL for self-posts
    title      TEXT    NOT NULL DEFAULT '',
    domain     TEXT    NOT NULL DEFAULT '',  -- '' for self-posts
    self_post  INTEGER NOT NULL DEFAULT 0,
    title_only INTEGER NOT NULL DEFAULT 0,   -- created from a TitleOnly item (Digg); may be upgraded
    tokens     TEXT    NOT NULL DEFAULT '',  -- space-joined canon.TitleTokens(title), for fuzzy matching
    posted_at  INTEGER NOT NULL DEFAULT 0,   -- earliest known sighting posted_at, else first_seen
    first_seen INTEGER NOT NULL,
    last_seen  INTEGER NOT NULL
);
CREATE INDEX stories_last_seen  ON stories(last_seen);
CREATE INDEX stories_first_seen ON stories(first_seen); -- fuzzy candidate window (any domain)
CREATE INDEX stories_posted_at  ON stories(posted_at);  -- Stories(): since filter + newest first

CREATE TABLE sightings (
    id             INTEGER PRIMARY KEY,
    story_id       INTEGER NOT NULL REFERENCES stories(id) ON DELETE CASCADE,
    source         TEXT    NOT NULL,
    external_id    TEXT    NOT NULL,
    discussion_url TEXT    NOT NULL DEFAULT '',
    score          INTEGER NOT NULL DEFAULT -1,
    comments       INTEGER NOT NULL DEFAULT -1,
    rank           INTEGER NOT NULL DEFAULT 0,
    list_size      INTEGER NOT NULL DEFAULT 0,
    posted_at      INTEGER NOT NULL DEFAULT 0,
    first_seen     INTEGER NOT NULL,
    last_seen      INTEGER NOT NULL,
    UNIQUE (source, external_id)
);
CREATE INDEX sightings_story_id  ON sightings(story_id);
CREATE INDEX sightings_last_seen ON sightings(last_seen);

CREATE TABLE source_state (
    source        TEXT PRIMARY KEY,
    etag          TEXT    NOT NULL DEFAULT '',
    last_modified TEXT    NOT NULL DEFAULT '',
    last_success  INTEGER NOT NULL DEFAULT 0,
    last_error    TEXT    NOT NULL DEFAULT '',
    last_error_at INTEGER NOT NULL DEFAULT 0,
    failures      INTEGER NOT NULL DEFAULT 0
);
