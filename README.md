# tansu

[![CI](https://github.com/sk3y04/tansu/actions/workflows/ci.yml/badge.svg)](https://github.com/sk3y04/tansu/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/sk3y04/tansu/engine.svg)](https://pkg.go.dev/github.com/sk3y04/tansu/engine)
[![Release](https://img.shields.io/github/v/release/sk3y04/tansu)](https://github.com/sk3y04/tansu/releases)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

> One binary, three interfaces — media collector, source archive, and knowledge vault.

Tansu downloads media from thousands of sites (YouTube, Twitter/X, Reddit, Instagram, TikTok, and more), supports incremental collection sync, and optionally archives content into a searchable, citable vault. One `tansu` binary is the CLI, the TUI, and the always-on Web UI + runner.

## One binary, three interfaces

| Interface | Command | Best for | Deployment |
|---|---|---|---|
| **CLI** | `tansu grab`, `tansu torrent ...`, `tansu status` | Scripts, cron jobs, one-shot downloads, automation | Ephemeral native binary |
| **TUI** | `tansu tui` | Interactive local or SSH sessions; browsing sessions, queues, vault | Native binary (also via `docker exec -it`) |
| **Web UI + Runner** | `tansu serve` | Always-on homelab/server daemon with embedded SPA, REST + SSE API | Primarily Docker Compose; native binary/systemd also supported |

The Web UI production bundle is embedded into the binary with `go:embed`; no Node or Python runtime is needed at deploy time. The binary is still one artifact: the same image can run `serve` by default and spawn `tui`/`status` with `docker exec`.

## Quickstart: Local CLI / TUI (native binary)

Install with Go, or download a release archive from
[GitHub Releases](https://github.com/sk3y04/tansu/releases)
(`linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64`, `windows/amd64`):

```bash
go install github.com/sk3y04/tansu/cmd/tansu@latest
# or build from a clone (rebuilds the embedded SPA first)
make build
tansu grab https://www.youtube.com/watch?v=dQw4w9WgXcQ
tansu tui
```

`tansu install` pre-warms `yt-dlp` + `ffmpeg` into the local cache. State lives under your config/cache directories unless you pass `--output`, `--vault`, or the `TANSU_*_DIR/FILE` environment overrides (see [docs/CONFIGURATION.md](docs/CONFIGURATION.md)).

## Quickstart: Always-on server / homelab (Docker Compose)

```bash
cp deploy/.env.example .env    # optional: PUID/PGID; set TANSU_WEB_TOKEN only for token mode
docker compose up -d --build
# open http://localhost:8791 (local single-user mode: no token needed)
```

The compose file bind-mounts downloads to `./downloads` on the host (set `TANSU_HOST_DOWNLOAD_DIR` to change it) and persists the vault, generated config/token, and runner state in named volumes under `/data`. It publishes the port on host `127.0.0.1` only and runs local auth, so the UI opens with no token or env var. To reach it from another machine, change the published address beyond loopback and set `TANSU_WEB_TOKEN` (which switches Compose to token mode). To align file ownership with your host user, set `PUID`/`PGID` in `.env` before the first build (default `10001:10001`), or `chown -R <uid>:<gid>` any bind-mounted directories and run with a matching `user:`.

Inspect or debug the running container with the same binary:

```bash
docker exec -it tansu tansu tui
docker exec -it tansu tansu status <session>
docker exec -it tansu tansu doctor
docker exec -it tansu tansu grab --output /data/downloads <URL>
```

Docker health checks hit `GET /healthz` (public, unauthenticated); the versioned API is under `/api/v1/...` with `GET /api/v1/health` as its public health route.

## CLI cookbook

```bash
# Grab a video
tansu grab https://www.youtube.com/watch?v=dQw4w9WgXcQ

# Grab an Instagram profile (cookies required)
tansu grab --cookies cookies.txt https://www.instagram.com/user/

# Grab an Instagram story highlight (cookies required)
tansu grab --cookies cookies.txt https://www.instagram.com/stories/highlights/17850787287566382/

# Grab a Reddit subreddit, limit to 20 posts, include post text
tansu grab --cookies cookies.txt https://www.reddit.com/r/wallpapers --limit 20 --include-posts

# Grab a Twitter/X profile (cookies required)
tansu grab --cookies cookies.txt https://x.com/user --limit 100 --include-posts

# Grab media from an X hashtag search (cookies required; quote bare #tags)
tansu grab --cookies cookies.txt 'x:#golang' --limit 500

# Subscribe to a source and sync only what's new
tansu collect add wallpapers "https://reddit.com/r/wallpapers" --cookies cookies.txt --limit 500
tansu collect sync wallpapers

# Archive downloaded content into a searchable vault
tansu collect sync wallpapers --record
tansu archive collection wallpapers --collection saved-media

# Import a web page directly to vault (no grab/collect needed)
tansu archive import-web https://docs.docker.com/compose/ --collection docker-docs

# Transcode a whole library to hardware-accelerated AV1 (Intel QuickSync)
tansu encode --dir ~/Movies --encoder qsv
# Transcode one file, quiet quality, with a custom output suffix
tansu encode --file ~/Movies/clip.mp4 --quality 22 --suffix hq
# Preview the exact ffmpeg commands without encoding anything
tansu encode --dir ~/Movies --dry-run

# Fetch selected files from a torrent and queue the work durably
tansu torrent inspect release.torrent
tansu torrent queue add release.torrent --select "release/track.flac"
tansu torrent queue start queued-000001-0e3dafa5
tansu torrent queue run --watch

# Search and download from Soulseek through an external slskd (>= 0.26.0)
tansu soulseek settings set --base-url http://127.0.0.1:5030 --api-key <key> \
  --slskd-downloads-root /downloads --downloads-mount /srv/media/downloads --enable
tansu soulseek search "beethoven symphony flac" --limit 10
tansu soulseek download "beethoven symphony" --peer someuser
tansu soulseek watch --vault /srv/vault
```

Soulseek support is an integration over an external, unmodified
[slskd](https://github.com/slskd/slskd) instance: Tansu never stores
Soulseek credentials, never writes slskd's configuration, and never modifies the
upstream binary. See [docs/SOULSEEK.md](docs/SOULSEEK.md).

Single binary. No Python, Node, or runtime dependencies beyond [yt-dlp](https://github.com/yt-dlp/yt-dlp) + ffmpeg (auto-installed on first run).

## Install

```bash
# from a clone (rebuilds web/dist and embeds it; needs Node 22)
make build
# or, if web/dist is already built
go build -o tansu ./cmd/tansu

# install the module directly (CLI cmd module is tagged with the release)
go install github.com/sk3y04/tansu/cmd/tansu@latest
```

The repository/module is `github.com/sk3y04/tansu`; the installed
binary and command remain `tansu`.

Pre-warm tools into cache:

```bash
tansu install
```

## Go library

The public facade is the importable package
`github.com/sk3y04/tansu/engine`. See
[`docs/ENGINE.md`](docs/ENGINE.md) for scope, configuration, and examples, and
the generated API reference on
[pkg.go.dev](https://pkg.go.dev/github.com/sk3y04/tansu/engine).

## Web UI

`tansu serve` runs the REST API, SSE event streams, and the embedded SPA
from one process and drives the engine facade in-process (no Python, no Node at
runtime). See [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) for package
boundaries and the planned `--remote` client path.

```bash
tansu serve   # local single-user mode: open http://127.0.0.1:8791, no token needed
```

Loopback binds require no token or env var: the server accepts only requests
whose `Host` is loopback and rejects cross-site browser writes via
`Origin`/`Referer` checks. Containers published on host loopback use the same
mode explicitly (`--web-auth local --web-public-port <host-port>`). Binding
beyond loopback (LAN, public) requires the shared bearer token instead.

With Docker Compose (the root `docker-compose.yml` and `deploy/docker-compose.yml`
are the production examples; the image is published multi-arch to
`ghcr.io/sk3y04/tansu`):

```bash
cp deploy/.env.example .env   # optional: PUID/PGID; set TANSU_WEB_TOKEN only for token mode
docker compose up -d --build
# open http://localhost:8791 (no token needed by default)
```

### serve flags and environment

| Flag | Environment | Default | Purpose |
|------|-------------|---------|---------|
| `--host` | `TANSU_HOST` | `127.0.0.1` | Listen host (`0.0.0.0` in Docker) |
| `--port` | `TANSU_PORT` | `8791` | Listen port |
| `--web-listen` | `TANSU_WEB_LISTEN` | | Full `host:port` override (wins over `--host/--port`) |
| `--data-dir` | `TANSU_DATA_DIR` | | Base dir for `downloads/`, `vault/`, `config/`, `state/` |
| `--state-dir` | `TANSU_STATE_DIR` | | Session/history/watch/collection/runner-lock state dir |
| `--web-auth` | | `auto` | Auth mode: `auto` (loopback local trust, non-loopback token), `local` (trust loopback Host/Origin; publish on loopback only), `token` (always bearer token) |
| `--web-public-port` | | listen port | Browser-facing host port for `--web-auth=local` behind port mapping |
| `--web-token` | `TANSU_WEB_TOKEN` | loopback/local: not needed; token mode: generated + persisted | Shared bearer token; explicit flag/env always enables token mode |
| `--output` | | `<data-dir>/downloads` or `./downloads` | Default download root (shown as **Downloads** in the folder picker) |
| `--download-root` | `TANSU_DOWNLOAD_ROOTS` | | Additional named download roots `NAME=PATH` (repeatable flag; comma/newline-separated env), selectable across Capture, Library, and Encode |
| `--roots-dir` | `TANSU_ROOTS_DIR` | `/data/roots` in Docker | Directory whose immediate subdirectories are auto-registered as named roots |
| `--host-fs` | `TANSU_HOST_FS` | `auto` | Expose host filesystem roots (**Home** and **Host**): `auto` (on in local auth, off in token auth), `true`, or `false` |
| `--host-fs-root` | `TANSU_HOST_FS_ROOT` | `/` + `$HOME` natively (`/host` in Docker) | Directory backing the **Host** root when `--host-fs` is active |
| `--vault` | | `<data-dir>/vault` or `./tansu-vault` | Vault root for archive, verify, backup |
| `--collection` | | `default` | Vault collection archive tasks write into |
| `--cookies` | | `<data-dir>/cookies/` | Cookie file or directory of per-site cookie files backing the cookie-jar endpoints |

Capture settings (quality, concurrency, subtitle handling, output layout) are
surfaced and editable from the UI's Settings view; per-job overrides are
available at capture time. Download jobs can also choose a destination folder
from the Capture view's folder browser, creating subfolders as needed. The
Capture view can also pick a specific extractor (X/Twitter, Reddit, Instagram,
Album) to expose its options, while General keeps URL-routed yt-dlp/native
capture. `serve` drains HTTP, cancels background jobs and stops runners/locks
cleanly on `SIGINT`/`SIGTERM`.

### Choosing host folders from Docker

A container can only see directories mounted into it. Tansu maps each mounted
directory to an opaque named root selectable across **Capture**, **Library**,
and **Encode**:

- **Full host filesystem overlay:** Layer `docker-compose.host.yml` (mounts
  `${TANSU_HOST_FS_DIR:-/}` at `/host` as the **Host** root; set `PUID`/`PGID`
  to your host user so writes succeed):

```bash
docker compose -f docker-compose.yml -f docker-compose.gpu.yml -f docker-compose.host.yml up -d --build
```

- **Individual host folders:** Any directory bind-mounted under `/data/roots/<NAME>`
  is auto-registered as a root (because the image sets `TANSU_ROOTS_DIR=/data/roots`),
  or you can pass explicit `TANSU_DOWNLOAD_ROOTS` mappings:

```yaml
services:
  tansu:
    volumes:
      - ./downloads:/data/downloads
      - /home/me/Videos:/data/roots/videos
```

Native `tansu serve` automatically exposes **Home** and **Host** (`/`) in local
loopback mode (opt-in via `--host-fs=true` in token mode, disable with
`--host-fs=false`) alongside any `--download-root NAME=PATH` flags.

### Hardware AV1 encoding in Docker (Linux)

The default Compose file stays portable across Linux, macOS, and headless hosts
without a GPU. On a Linux host with Intel QSV or AMD VA-API hardware under
`/dev/dri`, layer the GPU overlay (the `linux/amd64` image bundles
`intel-media-driver` and `onevpl-intel-gpu` alongside `ffmpeg`):

```bash
docker compose -f docker-compose.yml -f docker-compose.gpu.yml up -d --build
```

To apply it automatically on plain `docker compose up -d --build`, set
`COMPOSE_FILE=docker-compose.yml:docker-compose.gpu.yml` in `.env`. If
`/dev/dri/renderD*` is group-restricted on your host (for example `0660 root:render`),
also set `RENDER_GID` in `.env` to `stat -c '%g' /dev/dri/renderD128`.

### Reverse proxy

The API and the SPA share one origin, so a reverse proxy only needs to
forward everything. Two caveats:

- **SSE buffering.** The job and encode streams are Server-Sent Events.
  Proxies that buffer responses by default (nginx most notably) will stall
  them — set `X-Accel-Buffering: no` (nginx) or disable proxy buffering for
  `/api/v1/` so events flow as they happen.
- **Host/Origin.** Local-auth mode accepts only loopback `Host` values and
  same-origin browser writes. A reverse proxy on the same machine must
  therefore run `serve` in token mode (`--web-auth token`, `--web-token` or
  `TANSU_WEB_TOKEN`) and do the public host allowlisting at the proxy.

### Security posture

- **Loopback by default** — `serve` binds to `127.0.0.1` unless told
  otherwise, so it is not internet-facing out of the box. On loopback (and in
  Compose, whose port is published on host loopback only) it trusts local
  single-user requests without a token, guarded by an exact loopback `Host`
  allowlist and same-origin checks on browser writes.
- **Bearer token when exposed** — non-loopback binds, token mode, or an
  explicit `--web-token`/`TANSU_WEB_TOKEN` require one shared bearer token. It
  is never logged, never echoed by the API, and never embedded in the SPA
  bundle. When unset in token mode it is generated once, persisted to the
  config directory, and printed a single time.
- **No server paths or secrets in responses** — the API carries opaque IDs,
  not filesystem paths; cookie values and API keys are write-only (redacted
  on read).
- **Runs unprivileged** — the Docker image and the bundled systemd units run
  as a dedicated non-root user with a writable data volume.

See [`deploy/`](deploy/) for the Docker Compose stack and the systemd units.

## Four levels

| Level | Command | What it does |
|-------|---------|-------------|
| **grab** | `tansu grab URL` | Instant one-shot download. One URL or thousands. |
| **collect** | `tansu collect add NAME URL` | Subscribe to a source. Incremental sync — only new items each run. |
| **archive** | `tansu archive collection NAME --collection X` | Vault your downloads. SHA-256 verified, searchable, citable. |
| **import** | `tansu archive import-web|import-pdf|...` | Download AND vault in one step. No grab/collect needed. |

See [`docs/CLI.md`](docs/CLI.md) for the full command reference and every flag.

## Extractors

| Source | Engine |
|--------|--------|
| YouTube, TikTok, Twitch, Vimeo, SoundCloud, Patreon, Facebook & 1000+ sites | [`yt-dlp`](https://github.com/yt-dlp/yt-dlp) (auto-installed) |
| **Twitter / X** profiles & hashtag media search | Native GraphQL client |
| **Reddit** user profiles & subreddits | Native JSON API client |
| **Instagram** profiles, posts, reels, stories, story highlights | Native REST API v1 client |
| JS-heavy sites yt-dlp can't handle | Headless Chrome via `chromedp` |

Deep dive: [`docs/EXTRACTORS.md`](docs/EXTRACTORS.md)

## Documentation

| File | Contents |
|---|---|
| [`docs/ENGINE.md`](docs/ENGINE.md) | Go engine facade — scope, configuration, events, errors, and [pkg.go.dev reference](https://pkg.go.dev/github.com/sk3y04/tansu/engine) |
| [`docs/CLI.md`](docs/CLI.md) | Full CLI reference — every command, flag, default, exit code |
| [`docs/EXAMPLES.md`](docs/EXAMPLES.md) | Cookbook — Twitter, Reddit, YouTube, Instagram, Patreon, batch, cron |
| [`docs/EXTRACTORS.md`](docs/EXTRACTORS.md) | Per-extractor internals — yt-dlp, Twitter GraphQL, Reddit JSON, Instagram REST, chromedp |
| [`docs/CONFIGURATION.md`](docs/CONFIGURATION.md) | Every config field, flag mapping, env var, filter semantics |
| [`docs/TROUBLESHOOTING.md`](docs/TROUBLESHOOTING.md) | Common issues — auth, rate limits, Docker, Chrome sandbox |
| [`docs/COOKIES.md`](docs/COOKIES.md) | Authentication — Netscape format, browser cookies, OAuth2, per-site requirements |
| [`docs/TUI.md`](docs/TUI.md) | Terminal UI — views, key bindings, state model |
| [`docs/SESSIONS.md`](docs/SESSIONS.md) | Session lifecycle, resume, optimistic concurrency |
| [`docs/WATCHES.md`](docs/WATCHES.md) | Recurring download subscriptions |
| [`docs/TORRENT.md`](docs/TORRENT.md) | Selective BitTorrent — pinned library, advisory review, safety model, durable queue, resume |
| [`docs/SOULSEEK.md`](docs/SOULSEEK.md) | Soulseek via an external `slskd` — profile, health states, jobs, import, curated shares, uploads |
| [`docs/SLSKD-CHECKPOINTS.md`](docs/SLSKD-CHECKPOINTS.md) | Soulseek integration record — contract evidence, review findings, verified vs inferred |
| [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) | Package boundaries, durable state model, local/`--remote` evolution, package reference |
| [`docs/RELEASING.md`](docs/RELEASING.md) | Release checklist — GoReleaser artifacts, checksums, GHCR multi-arch image |
| [`TREEVIEW.md`](TREEVIEW.md) | File-level reference — every source file |
| [`CONTRIBUTING.md`](CONTRIBUTING.md) | Build, test, conventions |
| [`CHANGELOG.md`](CHANGELOG.md) | Version history |

## License

[MIT](LICENSE)
