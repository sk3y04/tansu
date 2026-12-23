# provenance

[![CI](https://github.com/sk3y04/provenance-engine/actions/workflows/ci.yml/badge.svg)](https://github.com/sk3y04/provenance-engine/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/sk3y04/provenance-engine/engine.svg)](https://pkg.go.dev/github.com/sk3y04/provenance-engine/engine)
[![Release](https://img.shields.io/github/v/release/sk3y04/provenance-engine)](https://github.com/sk3y04/provenance-engine/releases)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

> Single-binary media collector, source archive, and knowledge vault.

Provenance downloads media from thousands of sites (YouTube, Twitter/X, Reddit, Instagram, TikTok, and more), supports incremental collection sync, and optionally archives content into a searchable, citable vault. The same single binary can also serve a self-hosted web UI — see [Web UI](#web-ui).

## Quick start

```bash
# Grab a video
provenance grab https://www.youtube.com/watch?v=dQw4w9WgXcQ

# Grab an Instagram profile (cookies required)
provenance grab --cookies cookies.txt https://www.instagram.com/user/

# Grab an Instagram story highlight (cookies required)
provenance grab --cookies cookies.txt https://www.instagram.com/stories/highlights/17850787287566382/

# Grab a Reddit subreddit, limit to 20 posts, include post text
provenance grab --cookies cookies.txt https://www.reddit.com/r/wallpapers --limit 20 --include-posts

# Grab a Twitter/X profile (cookies required)
provenance grab --cookies cookies.txt https://x.com/user --limit 100 --include-posts

# Grab media from an X hashtag search (cookies required; quote bare #tags)
provenance grab --cookies cookies.txt 'x:#golang' --limit 500

# Subscribe to a source and sync only what's new
provenance collect add wallpapers "https://reddit.com/r/wallpapers" --cookies cookies.txt --limit 500
provenance collect sync wallpapers

# Archive downloaded content into a searchable vault
provenance collect sync wallpapers --record
provenance archive collection wallpapers --collection saved-media

# Import a web page directly to vault (no grab/collect needed)
provenance archive import-web https://docs.docker.com/compose/ --collection docker-docs

# Transcode a whole library to hardware-accelerated AV1 (Intel QuickSync)
provenance encode --dir ~/Movies --encoder qsv
# Transcode one file, quiet quality, with a custom output suffix
provenance encode --file ~/Movies/clip.mp4 --quality 22 --suffix hq
# Preview the exact ffmpeg commands without encoding anything
provenance encode --dir ~/Movies --dry-run

# Fetch selected files from a torrent and queue the work durably
provenance torrent inspect release.torrent
provenance torrent queue add release.torrent --select "release/track.flac"
provenance torrent queue start queued-000001-0e3dafa5
provenance torrent queue run --watch

# Search and download from Soulseek through an external slskd (>= 0.26.0)
provenance soulseek settings set --base-url http://127.0.0.1:5030 --api-key <key> \
  --slskd-downloads-root /downloads --downloads-mount /srv/media/downloads --enable
provenance soulseek search "beethoven symphony flac" --limit 10
provenance soulseek download "beethoven symphony" --peer someuser
provenance soulseek watch --vault /srv/vault
```

Soulseek support is an integration over an external, unmodified
[slskd](https://github.com/slskd/slskd) instance: Provenance never stores
Soulseek credentials, never writes slskd's configuration, and never modifies the
upstream binary. See [docs/SOULSEEK.md](docs/SOULSEEK.md).

Single binary. No Python, Node, or runtime dependencies beyond [yt-dlp](https://github.com/yt-dlp/yt-dlp) + ffmpeg (auto-installed on first run).

## Install

```bash
# from a clone
go build -o provenance ./cmd/provenance
# or
go install ./cmd/provenance

# or install the module directly
go install github.com/sk3y04/provenance-engine/cmd/provenance@latest
```

The repository/module is `github.com/sk3y04/provenance-engine`; the installed
binary and command remain `provenance`.

Pre-warm tools into cache:

```bash
provenance install
```

## Go library

The public facade is the importable package
`github.com/sk3y04/provenance-engine/engine`. See
[`docs/ENGINE.md`](docs/ENGINE.md) for scope, configuration, and examples, and
the generated API reference on
[pkg.go.dev](https://pkg.go.dev/github.com/sk3y04/provenance-engine/engine).

## Web UI

The same single binary can serve a self-hosted web UI: `provenance serve`
runs the REST API, SSE event streams, and the embedded SPA from one process
and drives the engine facade in-process (no Python, no Node at runtime).

```bash
provenance serve   # prints the bearer token once; open the URL and paste it in
```

Or with Docker Compose (builds the SPA and the binary into one image):

```bash
cp deploy/.env.example deploy/.env   # set PROVENANCE_WEB_TOKEN
docker compose -f deploy/docker-compose.yml up
# open http://localhost:8791
```

### serve flags and environment

| Flag | Environment | Default | Purpose |
|------|-------------|---------|---------|
| `--web-listen` | `PROVENANCE_WEB_LISTEN` | `127.0.0.1:8791` | Listen address |
| `--web-token` | `PROVENANCE_WEB_TOKEN` | generated | Shared bearer token |
| `--output` | | `./downloads` | Download output directory |
| `--vault` | | `./provenance-vault` | Vault root for archive, verify, backup |
| `--collection` | | `default` | Vault collection archive tasks write into |
| `--cookies` | | | Netscape cookies.txt backing the cookie-jar endpoints |

Capture settings (quality, concurrency, subtitle handling, output layout) are
surfaced and editable from the UI's Settings view; per-job overrides are
available at capture time.

### Reverse proxy

The API and the SPA share one origin, so a reverse proxy only needs to
forward everything. Two caveats:

- **SSE buffering.** The job and encode streams are Server-Sent Events.
  Proxies that buffer responses by default (nginx most notably) will stall
  them — set `X-Accel-Buffering: no` (nginx) or disable proxy buffering for
  `/v1/` so events flow as they happen.
- **Host/Origin.** `serve` does not enforce a Host/Origin allowlist; it
  trusts the bearer token. If you expose it beyond loopback, do the
  allowlisting at the proxy.

### Security posture

- **Loopback by default** — `serve` binds to `127.0.0.1` unless told
  otherwise, so it is not internet-facing out of the box.
- **One shared bearer token** guards the API. It is never logged, never
  echoed by the API, and never embedded in the SPA bundle. When unset it is
  generated once, persisted to the config directory, and printed a single time.
- **No server paths or secrets in responses** — the API carries opaque IDs,
  not filesystem paths; cookie values and API keys are write-only (redacted
  on read).
- **Runs unprivileged** — the Docker image and the bundled systemd units run
  as a dedicated non-root user with a writable data volume.

See [`deploy/`](deploy/) for the Docker Compose stack and the systemd units.

## Four levels

| Level | Command | What it does |
|-------|---------|-------------|
| **grab** | `provenance grab URL` | Instant one-shot download. One URL or thousands. |
| **collect** | `provenance collect add NAME URL` | Subscribe to a source. Incremental sync — only new items each run. |
| **archive** | `provenance archive collection NAME --collection X` | Vault your downloads. SHA-256 verified, searchable, citable. |
| **import** | `provenance archive import-web|import-pdf|...` | Download AND vault in one step. No grab/collect needed. |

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
| [`docs/ENGINE.md`](docs/ENGINE.md) | Go engine facade — scope, configuration, events, errors, and [pkg.go.dev reference](https://pkg.go.dev/github.com/sk3y04/provenance-engine/engine) |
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
| [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) | Architecture, data flow, design decisions, package reference |
| [`TREEVIEW.md`](TREEVIEW.md) | File-level reference — every source file |
| [`CONTRIBUTING.md`](CONTRIBUTING.md) | Build, test, conventions |
| [`CHANGELOG.md`](CHANGELOG.md) | Version history |

## License

[MIT](LICENSE)
