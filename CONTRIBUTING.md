# Contributing

## Prerequisites

- **Go 1.27** or later
- **Chrome/Chromium** (for browser extractor tests - not required for unit tests)
- **yt-dlp** auto-installed on first build (no manual setup needed)

## Build

```bash
go build -o provenance ./cmd/provenance
```

To install globally:

```bash
go install ./cmd/provenance
```

## Test

```bash
make test        # go test -race -count=1 ./...
```

The suite is hermetic by default: HTTP tests use `httptest` servers, binaries
(ffmpeg, yt-dlp, Chrome) are probed and skipped when absent, and the
PostgreSQL catalog tests skip unless `PROVENANCE_TEST_PG_URL` points at a
disposable database:

```bash
docker run --rm -d -e POSTGRES_PASSWORD=test -e POSTGRES_DB=provit \
  -p 127.0.0.1::5432 --name prov-pg-it postgres:18-alpine
PROVENANCE_TEST_PG_URL="postgres://postgres:test@127.0.0.1:$(docker port prov-pg-it 5432 | cut -d: -f2)/provit?sslmode=disable" \
  go test ./internal/catalog/ -run TestPg -v
```

CI runs that service container, the macOS and Windows matrices, `golangci-lint`,
`govulncheck` and an external-consumer compile of the `engine` facade. Tests use
`t.Setenv()` to isolate filesystem state.

### Where tests live

Every package carries its tests beside the code (`foo_test.go` /
`foo_internal_test.go` for unexported helpers). The heaviest suites are
`internal/torrentqueue` and `internal/transfer/bittorrent` (loopback seeders,
real clients, interrupt/resume labs); `engine/` pins the public facade contract
including no-terminal behavior; `cmd/provenance/compat_baseline_test.go` locks
exit codes, stream separation and `--json` shapes. `engine/externaltest` is a
separate module that compile-verifies the facade for outside consumers
(`make engine-example`).

### Coverage

```
go test -cover ./...
```

CI uploads the coverage profile as a workflow artifact and prints the total in
the job summary.

## Code conventions

### Package structure

- `cmd/provenance/` - single `main` package, cobra CLI entry point
- `internal/` - all application packages (not importable from outside this module)
  - One concern per package
  - Package name = directory name
  - Test files in same package

### Naming

- Exported types: `PascalCase` (`Snapshot`, `HTTPClient`)
- Exported functions: `PascalCase` (`ParseURL`, `NewPool`)
- Unexported: `camelCase` (`parseURL`, `normalizeHost`)
- Interface names: `-er` suffix for single-method interfaces (`Reporter`, `ProgressReporter`)

### Comments

Package-level doc comments describe every exported type and function. Inside
packages, comments explain *why* — invariants, non-obvious trade-offs, and the
reason a piece of code exists — rather than narrating what the code does. The
torrentqueue and bittorrent packages are the style reference for this.

### Dependencies

- Add dependencies sparingly - the tool compiles to a single binary
- Prefer the standard library where possible
- External deps: cobra (CLI), Bubble Tea (TUI), lipgloss (styling), chromedp (browser), go-ytdlp, anacrolix/torrent (BitTorrent), pgx (optional PostgreSQL catalog), uTLS, progressbar, beeep, `golang.org/x/time/rate`

## Adding a new extractor

1. Create `internal/extractor/newsite.go`
2. Implement:
   ```go
   func DownloadSite(ctx context.Context, rawURL, outputDir, cookiesFile string, opts SiteOptions, dryRun bool) error
   func ScanSite(ctx context.Context, rawURL, outputDir, cookiesFile string, opts SiteOptions) (manifest.Manifest, error)
   func ScanSiteResolved(ctx context.Context, rawURL, outputDir, cookiesFile string, opts SiteOptions) (resolve.Source, error)
   func SiteToItem(nativeType) resolve.Item
   ```
3. Add site constant in `internal/dispatcher/dispatcher.go`:
   ```go
   const SiteNew Site = iota + 1  // (must be unique, after existing values)
   func (s Site) String() string { ... }
   ```
4. Add hostname matching in `Classify()`:
   ```go
   case strings.Contains(host, "newsite.com"):
       return SiteNew, nil
   ```
5. Add `case` arms in `Dispatch()` and `Scan()`:
   ```go
   case SiteNew:
       return extractor.DownloadSite(ctx, rawURL, outputDir, cookiesFile, opts, dryRun)
   ```
6. Add rate limits in `internal/ratelimit/ratelimit.go`:
   ```go
   case strings.Contains(host, "newsite"):
       return rate.Limit(2), 2
   ```
7. If the site uses a worker pool for parallel media downloads, follow the pattern in `twitter.go` or `reddit.go` (submit media URLs to `worker.Pool`, use `downloader.Client` for HTTP downloads).

### Extractor patterns

- **Scan returns manifest before downloading**: Build `manifest.Item` list, apply filters, return for preview. Same items are then downloaded.
- **Worker pool for media**: Individual media files use `worker.Pool` with `SubmitWithHooks` for lifecycle callbacks.
- **Rate limiter**: Call `rl.GetLimiter(host).Wait(ctx)` before each API request.
- **Progress reporting**: Pass `opts.Progress` to `downloader.Client.Progress` for per-file progress bars.
- **Dry run**: Check `dryRun` flag and skip `client.Download()` calls, but still run the API calls and print what would happen.

## Lint

```bash
make fmt        # format with gofmt -s and goimports
make fmt-check  # fail when formatting differs
make vet        # go vet ./...
make lint       # golangci-lint run ./...
make check      # fmt-check + vet + lint + go test -race ./...
```

## Commit style

Follow existing convention:
- Prefix with package/feature: `twitter: fix ...`, `tui: add ...`, `reddit: support ...`
- Lowercase first word after colon
- No trailing period

Examples from history:
```
add --include-posts flag to download tweet/reddit post text as markdown
reddit: route external videos through yt-dlp
fix: index out of range in viewNewDownload when advanced options visible
tui: add advanced options, watch add, session export, cookie file picker
refactor: architecture overhaul
```

## Project layout conventions

- `cmd/` - one directory per binary, each with `main.go`
- `internal/` - application code not for external import
- `internal/app/` - top-level coordination (thin, delegates to dispatcher)
- `internal/config/` - shared, serializable configuration types
- `internal/dispatcher/` - URL routing, batch orchestration, archives
- `internal/extractor/` - site-specific download and scan implementations
- `internal/downloader/` - HTTP-level operations
- `internal/tui/` - terminal UI (no business logic, only presentation)
- `internal/worker/` - generic concurrency primitives
- `internal/manifest/` - data types shared between scan and download
- `internal/session/`, `internal/watch/`, `internal/history/` - persistence
- `internal/ratelimit/`, `internal/diagnose/` - cross-cutting utilities
- `docs/` - documentation
