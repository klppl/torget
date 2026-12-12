# Sålla

*Sålla* (Swedish, "to sift") is a small self-hosted news aggregator. It polls
the front pages of several tech and discussion sites, merges the same article
submitted to several of them into one story, and shows a single clean list.
Each story keeps a badge per site with its points and comments, linking to
that site's discussion.

Sources in v1: Hacker News, Lobsters, tilde.news, Tildes, LessWrong, Feber
and Digg (off by default, see below).

- One static Go binary (`CGO_ENABLED=0`), ~13 MB stripped, ~25 MB RSS when idle.
- SQLite via the pure-Go `modernc.org/sqlite` driver, in WAL mode.
- Server-rendered HTML, embedded CSS, no JavaScript, dark/light theme via
  `prefers-color-scheme`.
- Polite fetching: clear User-Agent, per-source intervals, conditional GET,
  timeouts, exponential backoff, a global concurrency limit, and one failing
  source never affects the others.

## Run it

```sh
make build          # or: CGO_ENABLED=0 go build -o salla ./cmd/salla
./salla             # no config needed; listens on :8080, writes salla.db
```

Open http://localhost:8080. First fetches start within 30 seconds.

With a config file:

```sh
cp salla.example.toml salla.toml   # edit as needed
./salla -config salla.toml         # -debug for verbose logs
```

Docker (distroless, non-root, data in `/data`):

```sh
make docker
docker run -d -p 8080:8080 -v salla-data:/data salla:<version>
```

The container works in `/data`, so `salla.db` lands in the volume and an
optional `salla.toml` placed there is picked up automatically. The image is
~27 MB and the container uses ~11 MiB of memory.

Other targets: `make test` (race tests), `make check` (gofmt, build, vet,
tests).

## Pages

| Path | What |
|---|---|
| `/` | Hot: ranked, deduplicated stories from the last 48 h |
| `/new` | The same stories, newest first |
| `/feed.xml` | Atom feed of the hot list (top 50) |
| `/healthz` | JSON health: database and per-source last success / failures; 503 if the DB is down |

Hide sources under **Sources**, or with `?hide=feber,digg`. The choice is
stored in a cookie; `?hide=` clears it. No accounts.

**Display** changes the look with one click per setting (stored in a cookie,
no JavaScript): density (dense / compact / comfortable), 1–5 columns
(newspaper flow, fewer on narrow screens), layout (rows / cards / newspaper),
theme (auto / light / dark / sepia / terminal), font (sans / serif / mono),
badges (full / labels / dots), story numbers, and "cross-posted only". New
options are one entry in `prefDefs` (`internal/web/prefs.go`) plus a
`.<key>-<value>` rule in `style.css`.

## Configuration

Everything is optional. See [`salla.example.toml`](salla.example.toml).

| Key | Default | Meaning |
|---|---|---|
| `listen` | `:8080` | HTTP listen address |
| `db` | `salla.db` | SQLite file |
| `user_agent` | `Salla/0.1 (+https://github.com/klppl/torget)` | Sent on every request. Put your own contact URL here |
| `retention_days` | `14` | Stories not seen for this long are pruned |
| `prune_interval` | `1h` | How often pruning runs |
| `default_interval` | `12m` | Poll interval for sources without their own (minimum `1m`) |
| `fetch_timeout` | `20s` | Per-request timeout |
| `max_concurrency` | `3` | Simultaneous fetches |
| `fuzzy` | `false` | Also group items with very similar titles (see below) |

Sources are `[[source]]` tables. If you list any, only those run; with none,
all built-in sources run.

| Key | Meaning |
|---|---|
| `name` | Unique name, used in badges, filters and the DB (default: `kind`) |
| `kind` | Adapter: `hn`, `lobsters`, `tildes`, `lesswrong`, `feber`, `digg` |
| `url` | Base URL override (e.g. `https://tilde.news` for a Lobsters-kind site) |
| `interval` | Poll interval, e.g. `"15m"` |
| `enabled` | `false` to keep it configured but off |
| `limit` | Max items per fetch (adapter default otherwise) |
| `label`, `short` | Display name and badge text |

Unknown keys are an error, so typos don't pass silently.

## How it works

### Sources

| Kind | Endpoint | Notes |
|---|---|---|
| `hn` | Algolia `search?tags=front_page` + Firebase `topstories.json` | Algolia gives points/comments in one call; Firebase gives the real front-page order |
| `lobsters` | `{url}/hottest.json` | Also used for tilde.news. Sends ETags |
| `tildes` | `topics.atom` | The feed is newest-first and ignores sort parameters, so the adapter ranks by the votes embedded in each entry |
| `lesswrong` | GraphQL `posts(view: "frontpage")` | The RSS feed is 720 KB with no scores; GraphQL is a few KB |
| `feber` | `/rss/` | Editorial site: no points or comments, badge shows the name only |
| `digg` | `news-sitemap.xml` | No feed or outbound article URLs exist (robots.txt disallows `/api/`). Items are *title-only* and can only join other stories through fuzzy matching, so enable it together with `fuzzy = true`. In testing, Digg's rewritten headlines rarely match. |

### Deduplication

1. **Canonical URLs** (`internal/canon`). Every article URL is normalized: https, lowercase host, no
   `www.`, no fragment, tracking parameters removed (`utm_*`, `fbclid`, `ref`,
   …), sorted query, no trailing slash, AMP caches and `/amp` paths unwrapped,
   plus per-domain rules (YouTube ids, x.com, GitHub case, arXiv versions,
   Reddit, Wikipedia mobile, news sites whose query never matters). The rule
   tables are in `internal/canon/rules.go`.
2. **Grouping**: items with the same canonical URL become one story with one
   *sighting* per source.
3. **Self-posts** (Ask HN, Tildes text topics, most LessWrong posts) are their
   own stories, keyed by their discussion URL.
4. **Fuzzy** (opt-in): a new item with no URL match joins a story from the
   last 48 h on the same domain whose title tokens have Jaccard similarity
   ≥ 0.65, or, for title-only items like Digg, any story at ≥ 0.75.

### Ranking

`internal/rank/rank.go`, one function with named constants. Each sighting
scores by its position in its source's current list (#1 = 1.0), halved if it
has dropped off that front page; sightings are summed, multiplied by
`1 + 0.5 × (sources − 1)`, and divided by `(age_hours + 2)^1.5`. Points and
comment counts are shown but not used: they aren't comparable across sites.

### Layout

```
cmd/salla          main: config, wiring, graceful shutdown
internal/config    TOML config + defaults
internal/source    adapter interface, registry, one file per site, fixtures in testdata/
internal/canon     URL canonicalization and title similarity
internal/store     SQLite schema (embedded migrations), grouping, queries, pruning
internal/fetch     HTTP client, scheduler with backoff, pruner
internal/rank      cross-source score
internal/web       handlers, templates, CSS, Atom feed, page cache
```

The rendered pages are cached in memory and invalidated after every fetch.

## Adding a source

1. Find the best machine-readable endpoint (API, JSON, RSS/Atom) and record a
   response in `internal/source/testdata/`.
2. Add `internal/source/<kind>.go` implementing:

   ```go
   type Source interface {
       Name() string
       Fetch(ctx context.Context, c *http.Client, st State) ([]model.Item, State, error)
   }
   ```

   Register it in `init()` with `source.Register("<kind>", factory)`. Use
   `source.Get` for conditional GET (it returns `source.ErrNotModified` on
   304). Fill each `model.Item`: `Title` as plain text, `URL` for the article
   (empty for self-posts), `DiscussionURL`, `Score`/`Comments` (or
   `model.Unknown`), `Rank` 1..N, `PostedAt`. Respect `cfg.URL`, `cfg.Limit`
   and `cfg.Name`.
3. Add `<kind>_test.go` serving the fixture from `httptest.Server`.
4. Optionally add a default label in `internal/config` and a badge colour
   (`.src-<name>`) in `internal/web/static/style.css`.
5. Add it to your config as a `[[source]]`.
