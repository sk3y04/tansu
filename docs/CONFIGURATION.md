# Configuration Reference

Every `config.Config` field, its corresponding CLI flag, environment variable, and semantics.

## Config struct

```go
type Config struct {
    OutputDir          string                     // Base output directory
    CookiesFile        string                     // Netscape cookie file or cookie directory path
    Concurrency        int                        // Max parallel downloads
    Quality            string                     // Video quality selector
    AudioOnly          bool                       // Extract audio only
    NoArchive          bool                       // Disable URL + yt-dlp archives
    Filter             manifest.FilterOptions     // Include/exclude/size/title filters
    PostLimit          int                        // Twitter/Reddit/Instagram post limit
    IncludePosts       bool                       // Download post markdown
    IncludeComments    bool                       // Download post comments/replies (Reddit)
    CommentLimit       int                        // Max comments per post (Reddit)
    CookiesFromBrowser string                     // Browser name for yt-dlp cookie extraction
    OutputLayout       string                     // Output layout preset
    OutputTemplate     string                     // Advanced yt-dlp output template
    SpeedLimit         int64                      // Bytes per second limit
    ChromePath         string                     // Chrome/Chromium binary for browser fallback
    ProxyURL           string                     // Explicit proxy for downloads and yt-dlp
    WriteSubs          bool                       // Download subtitle sidecars
    SubLangs           string                     // Subtitle language selection
    RetryAttempts      int                        // Per-URL attempts for transient failures
    OnSuccess          string                     // Shell command run after each successful URL
}
```

This struct is serialized as JSON in session files, watch subscriptions, and history records.

## Flag defaults file

The CLI keeps operator defaults in a JSON file: `$XDG_CONFIG_HOME/tansu/config.json`
(fallback `~/.config/tansu/config.json`), overridable per run with `--config`. Keys are
long flag names, values are the strings the flag would take:

```json
{
  "output": "~/Downloads",
  "quality": "720",
  "concurrency": "8",
  "on-success": "notify-send 'tansu' 'download finished'"
}
```

Precedence is command line > file > built-in default: a flag set on the command line always
wins (`cobra`'s `Changed` mark), and a file key no flag of the running command has is ignored.
A rejected value warns on stderr and keeps the built-in default; a missing default file is
silently fine, while an explicit `--config` that does not exist is an error. Booleans and
numbers in the file are normalized to flag text (`true`, `8`).

---

## Field Reference

### `OutputDir`

| Property | Value |
|----------|-------|
| CLI flag | `-o`, `--output` |
| Default | `./downloads` |
| Env var | none |

Base output directory for all downloaded files. Created if it doesn't exist. Each extractor organizes files into subdirectories:

| Source | Subdirectory |
|--------|-------------|
| yt-dlp (generic) | `{OutputDir}/{extractor}/{uploader}/` (or per layout preset) |
| Twitter | `{OutputDir}/twitter/{username}/images/`, `.../videos/`, `.../posts/` |
| Twitter hashtag search | `{OutputDir}/twitter/hashtags/{tag-slug}/images/`, `.../videos/`, `.../posts/` |
| Reddit | `{OutputDir}/reddit/{creator}/`, `.../posts/` |
| Instagram | `{OutputDir}/instagram/{username}/images/`, `.../videos/`, `.../posts/` |
| Browser crawl links | Per-URL via yt-dlp |

### `CookiesFile`

| Property | Value |
|----------|-------|
| CLI flag | `-c`, `--cookies` |
| Default | (empty) |
| Env var | none |

Path to a Netscape-format cookie file, or a directory containing multiple
cookie files with arbitrary filenames (for example `reddit.txt`,
`instagram-cookies.txt`, `x.com.txt`, and an unscoped `cookies.txt`). Used by:

- **yt-dlp**: passed via `--cookies` (per-request scoped jars are merged into a temporary file when several apply)
- **Twitter extractor**: loaded directly, `auth_token` cookie required; cookies are filtered to X/Twitter hosts
- **Reddit extractor**: loaded directly (optional); cookies are filtered to Reddit hosts
- **Instagram extractor**: loaded directly, `sessionid` cookie required; cookies are filtered to Instagram hosts
- **Browser extractor (chromedp)**: injected via `network.SetCookie`

In directory mode a file's filename infers its site scope (`reddit.txt`,
`instagram-cookies.txt`, `ig.txt`, `x.com_cookies.txt`, ...), or a
`# tansu-site: <site>` comment sets it explicitly; `# tansu-site: all` (or an
unrecognised filename) applies to all sites. Domain matching is still enforced
for every cookie. See [`docs/COOKIES.md`](COOKIES.md).

### `Concurrency`

| Property | Value |
|----------|-------|
| CLI flag | `--concurrency` |
| Default | `4` |
| Env var | none |

Maximum parallel HTTP downloads. Applies to:

- yt-dlp worker pool in batch dispatch
- Twitter/Reddit internal media download worker pool
- Browser crawl link download worker pool

Individual URL dispatch is always sequential (each extractor handles its own parallelism).

### `Quality`

| Property | Value |
|----------|-------|
| CLI flag | `--quality` |
| Default | `best` |
| Env var | none |

Video quality selector for yt-dlp. Valid values: `best`, `1080`, `720`, `480`.

Behavior depends on ffmpeg availability:

| Quality | ffmpeg present | ffmpeg missing |
|---------|---------------|----------------|
| `best` | `bestvideo+bestaudio/best` → merge to mp4 | `best[ext=mp4]/best` (pre-muxed) |
| `1080` | `bestvideo[height<=1080]+bestaudio/best[height<=1080]` | same, ext=mp4 variant |
| `720` | Same, height ≤720 | Same |
| `480` | Same, height ≤480 | Same |

When ffmpeg is available, yt-dlp merges video+audio streams to mp4 and embeds thumbnails. Without ffmpeg, it selects pre-muxed mp4 files only. The Twitter/Reddit extractors use their native quality selection, not this field.

### `AudioOnly`

| Property | Value |
|----------|-------|
| CLI flag | `--audio-only` |
| Default | `false` |
| Env var | none |

When true, yt-dlp extracts audio only (`-x --audio-format mp3 --audio-quality 0`). Requires ffmpeg. Produces MP3 files at VBR V0 (~245 kb/s average, variable — not CBR 320). Twitter/Reddit extractors are unaffected (they download media files as-is).

### `NoArchive`

| Property | Value |
|----------|-------|
| CLI flag | `--no-archive` |
| Default | `false` |
| Env var | none |

Disables both URL archives and yt-dlp's `--download-archive`. Without archives, every URL is re-attempted on every run (no skipping of previously successful downloads).

**URL archive**: `<output>/_tansu_cache/archive.txt` - tracks `ok:<url>` and `perm-fail:<url>` entries.

**yt-dlp archive**: `<output>/_tansu_cache/ytdlp_archive.txt` - passed as `--download-archive` to yt-dlp.

### `Filter` (manifest.FilterOptions)

| Field | CLI flag | Default | Description |
|-------|----------|---------|-------------|
| `IncludeExt` | `--include` | (empty) | Include only these extensions: `mp4,jpg,zip` |
| `ExcludeExt` | `--exclude` | (empty) | Exclude these extensions: `psd,zip` |
| `MinSize` | `--min-size` | `0` | Minimum known file size: `10MB` |
| `MaxSize` | `--max-size` | `0` | Maximum known file size: `2GB` |
| `TitleMatch` | `--title-match` | (empty) | Regex: include items matching title/filename/URL |
| `TitleReject` | `--title-exclude` | (empty) | Regex: exclude items matching title/filename/URL |

**Include/Exclude logic:**
1. If `IncludeExt` is set, items with extensions NOT in the set are dropped.
2. Items with extensions in `ExcludeExt` are dropped.
3. Items with known size below `MinSize` or above `MaxSize` are dropped.
4. Items whose title+filename+URL concatenation doesn't match `TitleMatch` regex are dropped.
5. Items whose title+filename+URL concatenation matches `TitleReject` regex are dropped.

**Size format:** Number with optional suffix: `B`, `KB`/`K`, `MB`/`M`, `GB`/`G`. Case-insensitive. Examples: `10MB` = 10485760, `1GB` = 1073741824.

### `PostLimit`

| Property | Value |
|----------|-------|
| CLI flag | `--limit` |
| Default | `0` (unlimited) |
| Env var | none |

Maximum number of posts to fetch from Twitter/X, Reddit, or Instagram. Applied after scanning, before downloading. Set to 0 for unlimited.

**Twitter**: API page size is 20 tweets. The extractor stops fetching when the limit is reached. For Twitter/X **hashtag search**, the limit caps the number of discovered search posts (deduplicated by post ID); it does not cap how many times the same post's media appears.  
**Reddit**: API page size is 100 posts. Same behavior.  
**Instagram**: API page size is ~33 posts. Same behavior.

### `IncludePosts`

| Property | Value |
|----------|-------|
| CLI flag | `--include-posts` |
| Default | `false` |
| Env var | none |

When true, saves a `.md` file for each tweet, Reddit post, or Instagram post alongside media files.

**Twitter posts:** Post text, author, timestamp, external links, source URL.  
**Reddit posts:** Title, subreddit, author, timestamp, self-text, link, source URL.  
**Instagram posts:** Username, full name, timestamp, caption, source URL.

Files are written to `{output}/(twitter|reddit|instagram)/{creator}/posts/{id}.md`.

### `IncludeComments`

| Property | Value |
|----------|-------|
| CLI flag | `--include-comments` |
| Default | `false` |
| Env var | none |

When true, the Reddit extractor also downloads post comments/replies as markdown. Other sources are unaffected. Bounded by `CommentLimit` per post.

### `CommentLimit`

| Property | Value |
|----------|-------|
| CLI flag | `--max-comments` |
| Default | `100` |
| Env var | none |

Maximum number of comments downloaded per Reddit post when `IncludeComments` is true.

### `CookiesFromBrowser`

| Property | Value |
|----------|-------|
| CLI flag | `--cookies-from-browser` |
| Default | (empty) |
| Env var | none |

Browser name for yt-dlp's built-in cookie extraction. Valid values: `chrome`, `edge`, `firefox`, `brave`, `opera`, `vivaldi`, `chromium`. Passed to yt-dlp as `--cookies-from-browser <name>`.

This is a **yt-dlp-only** feature. Native Twitter/Reddit extracts and the browser sniffer still use `--cookies` (Netscape file).

### `OutputLayout`

| Property | Value |
|----------|-------|
| CLI flag | `--layout` |
| Default | `creator` |
| Env var | none |

Output layout preset for yt-dlp downloads. Determines the directory structure.

| Value | yt-dlp template | Example output |
|-------|----------------|----------------|
| `creator` | `%(extractor)s/%(uploader)s/%(title)s.%(ext)s` | `youtube/ChannelName/Video Title.mp4` |
| `site` | `%(extractor)s/%(title)s.%(ext)s` | `youtube/Video Title.mp4` |
| `flat` | `%(title)s.%(ext)s` | `Video Title.mp4` |
| `date` | `%(upload_date>%Y-%m)s/%(title)s.%(ext)s` | `2025-07/Video Title.mp4` |

The final template is constructed as: `{OutputDir}/{layout-template}`.

Twitter, Reddit, and Instagram extractors ignore this field (they always use `{output}/{source}/{username}/`).

### `OutputTemplate`

| Property | Value |
|----------|-------|
| CLI flag | `--filename-template` |
| Default | (empty) |
| Env var | none |

Advanced yt-dlp output template. When set, overrides `--layout`. Supports all [yt-dlp output template variables](https://github.com/yt-dlp/yt-dlp#output-template).

If the template is an absolute path, `--output` is ignored. If relative, it's joined with `--output`.

Example: `--filename-template "%(extractor)s/%(uploader)s/%(upload_date>%Y-%m-%d)s - %(title)s.%(ext)s"`

### `SpeedLimit`

| Property | Value |
|----------|-------|
| CLI flag | `--speed-limit` |
| Default | `0` (unlimited) |
| Env var | none |

Download speed limit in bytes per second. Accepts human-readable format: `5MB`, `500KB`, `1G`.

Applied at two levels:
1. Passed to yt-dlp as `--limit-rate <bytes>`
2. Set on `downloader.Client.SpeedLimit` for native HTTP downloads (Twitter/Reddit media files)

### `ChromePath`

| Property | Value |
|----------|-------|
| CLI flag | `--chrome-path` (persistent) |
| Default | (empty — auto-detected) |
| Env var | `CHROME_PATH` |

Path to the Chrome/Chromium executable for the browser fallback path and `import web`. When empty, the `CHROME_PATH` environment variable wins; if that is also unset, candidates are probed on `PATH` (`google-chrome-stable`, `chromium`, `brave-browser`, `microsoft-edge`, …). `tansu doctor` reports which binary was found.

### `ProxyURL`

| Property | Value |
|----------|-------|
| CLI flag | `--proxy` |
| Default | (empty — environment proxies) |
| Env var | none (`HTTP_PROXY`/`HTTPS_PROXY` remain the default behavior) |

Explicit proxy for native HTTP downloads and yt-dlp (`scheme://host[:port]`). Must be absolute; a relative value is rejected at option building and at `engine.New`. Setting it also lifts the private-network guards for that operation — an operator who configures a proxy has declared local and internal destinations intentional — so local testing and same-machine proxy endpoints work.

### `WriteSubs`

| Property | Value |
|----------|-------|
| CLI flag | `--write-subs` |
| Default | `false` |
| Env var | none |

Asks yt-dlp to download subtitle sidecars alongside the media. They land in the metadata directory (`_metadata` by default; `--filename-template`-style metadata paths apply), and the archive sidecar writer copies them into captures.

### `SubLangs`

| Property | Value |
|----------|-------|
| CLI flag | `--sub-langs` |
| Default | (empty — every available language) |
| Env var | none |

Comma-separated subtitle language selection in yt-dlp's `--sub-langs` syntax (`en,ja`, regexes, or `all,-live_chat`). Only meaningful with `WriteSubs`.

### `RetryAttempts`

| Property | Value |
|----------|-------|
| CLI flag | `--retries` |
| Default | `3` |
| Env var | none |

Attempts per dispatched URL. Transient, rate-limited and uncategorized failures retry with doubling backoff (1s, 2s, …); Permanent, Validation, UnsupportedSource and cancellation never retry, and `1` disables retrying. Zero (unset in an older persisted session/watch/collection) keeps the product default. Batch media files inside one URL have always retried three times via the worker pool; this extends the same budget to the URL itself.

### `OnSuccess`

| Property | Value |
|----------|-------|
| CLI flag | `--on-success` |
| Default | (empty — no hook) |
| Env var | none |

A shell command run after each successfully dispatched URL (`sh -c` on unix, `cmd /C` on
windows), bounded by a 60s timeout. The environment carries `TANSU_URL`,
`TANSU_OUTPUT_DIR` and `TANSU_SITE` on top of the process environment. Never runs for
`--dry-run`; a failing or timing-out hook prints a warning and leaves the run's outcome intact.
Persisted in sessions, watches and collections, so scheduled syncs keep their hook.

---

## Environment Variables

### Session / Watch / History paths

| Variable | Default | Purpose |
|----------|---------|---------|
| `TANSU_SESSION_DIR` | `~/.cache/tansu/sessions/` | Custom directory for session JSON files |
| `TANSU_WATCH_FILE` | `~/.cache/tansu/watch.json` | Custom path for watch subscriptions JSON |
| `TANSU_HISTORY_FILE` | `~/.cache/tansu/history.json` | Custom path for history JSON |
| `TANSU_COLLECTION_FILE` | `~/.cache/tansu/collections.json` | Custom path for collection definitions JSON |
| `TANSU_DATABASE_URL` |  -  | PostgreSQL connection string for vault/search (`postgres://user:pass@localhost/dbname`) |

### Twitter/X API

| Variable | Purpose |
|----------|---------|
| `TWITTER_BEARER_TOKEN` | Override the guest bearer token. Auto-refreshed from X.com web client JS at runtime. Accepts the full `Bearer <token>` string or just the token. |
| `TWITTER_QUERY_USER_BY_SCREEN_NAME` | Override `UserByScreenName` query ID |
| `TWITTER_QUERY_USER_MEDIA` | Override `UserMedia` query ID |
| `TWITTER_QUERY_USER_TWEETS` | Override `UserTweets` query ID |
| `TWITTER_QUERY_SEARCH_TIMELINE` | Override the `SearchTimeline` (hashtag search) query ID. Useful when web-client JS discovery is unavailable; there is no hard-coded fallback for this operation. |
| `TWITTER_QUERY_TWEET_RESULT_BY_REST_ID` | Override the `TweetResultByRestId` (single post) query ID. Useful when web-client JS discovery is unavailable; there is no hard-coded fallback for this operation. |

Query IDs are normally auto-refreshed from X.com's web client JS. These env vars skip the refresh. The `TWITTER_BEARER_TOKEN` env var accepts the full `Bearer <token>` string or just the token itself.

### Reddit API

| Variable | Purpose |
|----------|---------|
| `REDDIT_CLIENT_ID` + `REDDIT_CLIENT_SECRET` | OAuth2 Basic auth for higher rate limits (10 req/min → 60 req/min) |
| `REDDIT_OAUTH_TOKEN` | Pre-fetched OAuth token. Takes precedence over client credentials. |

---

## Server (`tansu serve`) configuration

`serve` runs the always-on Web UI + runner. It shares the download flags above
and adds:

| Flag | Env | Default | Notes |
|------|-----|---------|-------|
| `--host` | `TANSU_HOST` (or `TANSU_WEB_HOST`) | `127.0.0.1` | Docker Compose uses `0.0.0.0` with `--web-auth local` and a loopback-only published port |
| `--port` | `TANSU_PORT` (or `TANSU_WEB_PORT`) | `8791` | |
| `--web-listen` | `TANSU_WEB_LISTEN` | | Full `host:port` override; wins over `--host/--port` |
| `--data-dir` | `TANSU_DATA_DIR` | | Base dir: `downloads/`, `vault/`, `config/`, `state/`, `cache/`. When set and `--output`/`--vault` are unset, they default under this dir; `XDG_CONFIG_HOME`/`XDG_CACHE_HOME` also default here |
| `--state-dir` | `TANSU_STATE_DIR` | `<data-dir>/state` or XDG cache | `TANSU_SESSION_DIR`, `TANSU_HISTORY_FILE`, `TANSU_WATCH_FILE`, `TANSU_COLLECTION_FILE` default here unless already set |
| `--web-auth` | | `auto` | `auto` trusts loopback binds locally and uses tokens elsewhere; `local` trusts loopback `Host`/same-origin requests regardless of bind (publish on loopback only); `token` always requires a bearer token |
| `--web-public-port` | | listen port | Browser-facing host port for `--web-auth=local` behind port mapping (e.g. Compose `${TANSU_PORT}`); the listen port remains accepted for health probes |
| `--web-token` | `TANSU_WEB_TOKEN` | local modes: not needed; token mode: generated + persisted | Shared bearer token; an explicit flag/env always enables token mode. `/healthz` and `/api/v1/health` are public |
| `--output` | | `<data-dir>/downloads` or `./downloads` | Default download root, shown as **Downloads** in Capture, Library, and Encode |
| `--download-root` | `TANSU_DOWNLOAD_ROOTS` | | Additional named roots `NAME=PATH` (repeatable flag; comma/newline-separated env) |
| `--roots-dir` | `TANSU_ROOTS_DIR` | `/data/roots` in Docker | Directory whose immediate subdirectories are auto-registered as named roots |
| `--host-fs` | `TANSU_HOST_FS` | `auto` | Expose host filesystem roots (**Home** and **Host**): `auto` (on in local auth, off in token auth), `true`, or `false` |
| `--host-fs-root` | `TANSU_HOST_FS_ROOT` | `/` + `$HOME` natively (`/host` in Docker) | Directory backing the **Host** root when `--host-fs` is active |
| `--vault` | | `<data-dir>/vault` or `./tansu-vault` | |
| `--collection` | | `default` | Vault collection for archive tasks |
| `--cookies` | | `<data-dir>/cookies/` (legacy `cookies.txt` migrated) | Cookie file or managed cookie directory backing the cookie-jar endpoints |
| `TANSU_DATABASE_URL` | | | Optional PostgreSQL for FTS/search |

The Docker image sets `TANSU_DATA_DIR=/data`, `TANSU_ROOTS_DIR=/data/roots`,
and `TANSU_HOST_FS_ROOT=/host`. Compose bind-mounts downloads to
`${TANSU_HOST_DOWNLOAD_DIR:-./downloads}` and mounts separate volumes for vault,
config, state, and tool cache. Any host folder mounted under `/data/roots/<NAME>`
is auto-registered as a root across Capture, Library, and Encode; to browse the
entire host tree (or a chosen subtree via `TANSU_HOST_FS_DIR`) from Docker,
layer `docker-compose.host.yml`:

```bash
docker compose -f docker-compose.yml -f docker-compose.gpu.yml -f docker-compose.host.yml up -d --build
```

Native `tansu serve` exposes **Home** and **Host** (`/`) automatically in local
mode (`--host-fs=auto`), and still accepts `--output DIR` and repeatable
`--download-root NAME=DIR` flags. `serve` handles
`SIGINT`/`SIGTERM` by draining HTTP, cancelling in-flight jobs, stopping the
torrent queue runner, and releasing the runner lock.
