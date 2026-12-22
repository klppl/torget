# Torget

*Torget* (Swedish, "the square") is a small self-hosted news aggregator. It polls
the front pages of several tech and discussion sites, merges the same article
submitted to several of them into one story, and shows a single clean list.
Each story keeps a badge per site with its points and comments, linking to
that site's discussion.

Sources: Hacker News, Lobsters, tilde.news, Tildes, LessWrong and Feber.

- One static Go binary (`CGO_ENABLED=0`), ~13 MB stripped, ~25 MB RSS when idle.
- SQLite via the pure-Go `modernc.org/sqlite` driver, in WAL mode.
- Server-rendered HTML, embedded CSS, no JavaScript, dark/light theme via
  `prefers-color-scheme`.
- Polite fetching: clear User-Agent, per-source intervals, conditional GET,
  timeouts, exponential backoff, a global concurrency limit, and one failing
  source never affects the others.

## Run it

```sh
make build          # or: CGO_ENABLED=0 go build -o torget ./cmd/torget
./torget            # no config needed; listens on :8080, writes torget.db
```

Open http://localhost:8080. First fetches start within 30 seconds.

With a config file:

```sh
cp torget.example.toml torget.toml   # edit as needed
./torget                             # reads ./torget.toml; -config <path>, -debug
./torget -healthcheck                # exit 0 if the running server's /healthz is OK
```

Upgrading from the Sålla name: if `torget.toml` / `torget.db` don't exist but
`salla.toml` / `salla.db` do, they are used (with a warning). Nothing is
renamed for you.

Docker (distroless, non-root, data in `/data`):

```sh
make docker
docker run -d -p 8080:8080 -v torget-data:/data torget:<version>
```

The container works in `/data`, so `torget.db` lands in the volume and an
optional `torget.toml` placed there is picked up automatically. The image has
a `HEALTHCHECK` (`/torget -healthcheck`), is ~27 MB, and the container uses
~10 MiB of memory.

Other targets: `make test` (race tests), `make check` (gofmt, build, vet,
tests).

## Pages

| Path | What |
|---|---|
| `/` | Hot: ranked, deduplicated stories |
| `/rising` | Stories gaining points fastest right now, compared within each site |
| `/new` | Newest first |
| `/top` | Best-placed stories in the window, no age penalty |
| `/search?q=` | Full-text search over titles and domains, all retained days (plain words, prefix match on the last word, diacritics ignored) |
| `/s/{id}` | Story page: every sighting with points, comments, rank, gain/hour and sparklines of score and rank over time, plus the merge key. Linked from each story's age |
| `/feed.xml` | Atom feed of the hot list (top 50); takes `?t=` and `?hide=` |
| `/api/v1/…` | JSON API, see below |
| `/healthz` | JSON health: database and per-source last success / failures; 503 if the DB is down |

List views take a time window, `?t=24h`, `48h` or `7d` (default 48h; Top 24h),
shown as chips next to the nav.

Hide sources under **Sources**, or with `?hide=feber,tildes`. The choice is
stored in a cookie; `?hide=` clears it. No accounts.

**New since your last visit**: stories first seen after your previous visit
get a dot and the header shows how many. A visit ends after 30 minutes
without a page view. "Mark all read" (`/visit/reset`) clears them. Stored in
the `torget_visit` cookie.

**Display** changes the look with one click per setting (stored in a cookie,
no JavaScript): density (dense / compact / comfortable), 1–5 columns
(newspaper flow, fewer on narrow screens), layout (rows / cards / newspaper),
theme (auto / light / dark / sepia / terminal), font (sans / serif / mono),
badges (full / labels / dots), story numbers, and Show: all /
cross-posted only / links only (hides self-posts). New
options are one entry in `prefDefs` (`internal/web/prefs.go`) plus a
`.<key>-<value>` rule in `style.css`.

## JSON API

Read-only, no authentication, no cookies. Made for the [iOS app](ios/README.md). Feber is never
included: it is left out before ranking, so it affects neither order nor
cross-posting.

| Path | Returns |
|---|---|
| `/api/v1/sources` | `{"sources": [{name, label, short}]}` |
| `/api/v1/stories` | `{"stories": […]}` in ranked order. `view=hot\|rising\|new\|top` (default hot), `t=24h\|48h\|7d`, `show=all\|multi\|links`, `hide=hn,tildes` |
| `/api/v1/search?q=` | `{"stories": […]}`, best match first; takes `show` and `hide` |
| `/api/v1/stories/{id}` | One story, with its `key` and up to 120 `history` points per sighting, oldest first |

Unknown numbers and times are `null`; times are RFC 3339 UTC in whole seconds.
Errors are `{"error": "…"}`: 400 for an invalid `view`, `t` or `show`, 404 for
an unknown story. Unknown names in `hide` are ignored. Responses carry an
`ETag` for conditional requests.

## Configuration

Everything is optional. See [`torget.example.toml`](torget.example.toml).

| Key | Default | Meaning |
|---|---|---|
| `listen` | `:8080` | HTTP listen address |
| `db` | `torget.db` | SQLite file |
| `user_agent` | `Torget/0.1 (+https://github.com/klppl/torget)` | Sent on every request. Put your own contact URL here |
| `base_url` | `""` | Public URL, e.g. `https://news.example.se`. Makes Atom feed links absolute and adds `rel=canonical` |
| `retention_days` | `14` | Stories not seen for this long are pruned |
| `prune_interval` | `1h` | How often pruning runs |
| `default_interval` | `12m` | Poll interval for sources without their own (minimum `1m`) |
| `fetch_timeout` | `20s` | Per-request timeout |
| `max_concurrency` | `3` | Simultaneous fetches |
| `fuzzy` | `true` | Also group items with very similar titles (see below) |

Sources are `[[source]]` tables. If you list any, only those run; with none,
all built-in sources run.

| Key | Meaning |
|---|---|
| `name` | Unique name, used in badges, filters and the DB (default: `kind`) |
| `kind` | Adapter: `hn`, `lobsters`, `tildes`, `lesswrong`, `feber` |
| `url` | Base URL override (e.g. `https://tilde.news` for a Lobsters-kind site) |
| `interval` | Poll interval, e.g. `"15m"` |
| `enabled` | `false` to keep it configured but off |
| `limit` | Max items per fetch (adapter default otherwise) |
| `label`, `short` | Display name and badge text |
| `weight` | Rank weight, `(0, 10]`, default 1. Feber defaults to 0.5: it is an editorial, newest-first feed, so its "#1" is just its latest post |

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

Every fetch honours `Retry-After` on 429/503 (capped at 6 h) on top of the
exponential backoff.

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
4. **Fuzzy** (on by default): a new item with no URL match joins a story from
   the last 48 h on the same domain whose title tokens have Jaccard similarity
   ≥ 0.65 (or, for title-only items without an article URL, any story at
   ≥ 0.75).

### Ranking

`internal/rank`, small functions with named constants.

- **Hot**: each sighting is worth `0.4 × position + 0.6 × votes`. Position is
  its place in its source's current list (#1 = 1.0). Votes is its points as a
  percentile among that source's stories in the current window, so 330 points
  on HN and 15 on tilde.news can both be top-decile; a post still on 1 point
  (only the submitter's vote) gets 0, and a source without usable scores
  (Feber, or fewer than 5 scored stories) counts as average (0.5). Each
  sighting is multiplied by its source `weight` and halved if it has dropped
  off that front page. The sum is multiplied by `1 + (sources − 1)` (×3 for
  three sites) and divided by `(age_hours + 6)^1.2`.
- **Top**: the same without the age term.
- **Rising**: points gained per hour over the last ~2 h (from the score
  history), normalized within each site (`log2(1 + gain / that site's median
  gain)`), weighted, boosted for multiple sources, divided by
  `(age_hours + 6)^0.5`.

Every change in a sighting's points, comments or rank is recorded
(`sighting_history`) for Rising and the story-page sparklines, and pruned
with the rest.

### Layout

```
cmd/torget         main: config, wiring, graceful shutdown, -healthcheck
internal/config    TOML config + defaults
internal/source    adapter interface, registry, one file per site, fixtures in testdata/
internal/canon     URL canonicalization and title similarity
internal/store     SQLite schema (embedded migrations), grouping, history, FTS5 search, pruning
internal/fetch     HTTP client, scheduler with backoff, pruner
internal/rank      Hot / Top / Rising scores
internal/web       handlers, templates, CSS, Atom feed, JSON API, display prefs, visits, page cache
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
