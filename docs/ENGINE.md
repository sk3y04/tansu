# Engine API

[`github.com/sk3y04/tansu/engine`](https://pkg.go.dev/github.com/sk3y04/tansu/engine)
is the stable, importable facade over the tansu. It exists so a
server-side worker (or any Go program) can resolve and download supported public
sources **in-process** without invoking the CLI, initializing the TUI, or
touching a terminal.

The CLI and TUI are adapters over the same internals. The facade wraps
`internal/*`; it does not copy extractors.

## Scope

The facade exposes these surfaces:

| Surface | Entry points | Purpose |
|-----------|--------------|---------|
| Core download | `Engine.Resolve`, `Engine.Download` | Discover a source and write artifacts under `Config.WorkDir`. |
| Torrent | `InspectTorrent`, `FetchTorrent` | Inspect metadata or fetch explicitly selected files. |
| Vault | `VaultBrowse`, `VaultSearch` | Read collections, revisions, and capture manifests from disk. |
| Encode | `EncodeCapabilities`, `Encode` | Probe AV1 backends and transcode local video files. |
| Soulseek | `CheckSoulseek`, `SoulseekSearch`, `SoulseekEnqueue`, `SoulseekJobs`, `SoulseekCancel`, `SoulseekPoll`, `SoulseekIngest`, `LoadSoulseekProfile`, `DefaultSoulseekProfilePath` | Talk to an external `slskd` instance and manage durable jobs. |
| Subscriptions | `Collections`, `Watches` | Read configured collection/watch summaries. |

They follow the same rules: facade-owned DTOs, typed errors, no `internal/*`
types in signatures, and no terminal requirement. Import, archive mutation,
and watch/collection editing remain CLI-local until a private consumer needs
them.

## CLI consumption

The public CLI is a consumer of this facade: a plain `tansu grab` (http(s)
or X/Twitter hashtag sources, without `--dry-run`, `--filename-template`,
`--batch`, or `--session`) calls `Engine.Download` via
`cmd/tansu/engine_adapter.go` and renders its structured events to stderr
with a typed summary. Options the facade intentionally omits, and the richer
`scan` manifest/JSON contract, remain on the legacy internal path. See
[`ENGINE_REFACTOR.md`](ENGINE_REFACTOR.md) for the transitional boundary.

## Example

```go
eng, err := engine.New(engine.Config{
    WorkDir:     "/var/lib/tansu/jobs/42",
    Quality:     "720",
    Concurrency: 2,
    MaxItems:    50,
    Timeout:     10 * time.Minute,
})
if err != nil {
    return err
}

src, err := eng.Resolve(ctx, engine.ResolveRequest{URL: raw, Limit: 25}, sink)
if err != nil {
    return err
}

res, err := eng.Download(ctx, engine.DownloadRequest{URL: raw}, sink)
if err != nil {
    switch engine.ErrorKindOf(err) {
    case engine.ErrorAuthRequired, engine.ErrorRateLimited, engine.ErrorTemporary:
        // retryable
    case engine.ErrorCanceled:
        // stop
    default:
        // permanent for this request
    }
}
```

Runnable compile-only examples are in [`engine/example_test.go`](../engine/example_test.go)
and on the package documentation page.

## Configuration

`New` validates `Config` and applies defaults; `WorkDir` is required. Defaults:
`Quality` `"best"`, `Concurrency` `4`, `MaxItems` `1000`. `MaxItems` is the hard
upper bound applied to a request's `Limit`, so a hosted caller always gets
bounded work even if a client sends an unbounded request.

`Config` covers the supported facade options: `CookiesFile` (a Netscape
cookie file or directory of per-site cookie files), `CookiesFromBrowser`,
`Quality`, `AudioOnly`, `Concurrency`, `SpeedLimit`,
`MaxItems`, `Timeout`, `NoArchive`, `OutputLayout`, `ChromePath`, `ProxyURL`,
`WriteSubs`, `SubLangs`, `RetryAttempts`, `OnSuccess`, `AutoInstall`,
`IsolatedWorkspace`, and `DisableHistory`. `ProxyURL`, when set, must be an
absolute `scheme://host[:port]` URL, routes downloads through that proxy, and
lifts private-network guards because an explicit proxy is operator intent.
`RetryAttempts` must not be negative; zero keeps the product default (three
attempts for transient failures), one disables retrying. Setting `OnSuccess`
runs a shell command after a successful operation with `TANSU_URL`,
`TANSU_OUTPUT_DIR`, and `TANSU_SITE` in the environment.

`ResolveRequest` and `DownloadRequest` accept `Limit`, `Filter`, and the
post-capture switches `IncludePosts`, `IncludeComments`, and `CommentLimit`
(comments apply to native extractors that support them).

The facade deliberately does **not** expose raw yt-dlp arguments, output
templates, or arbitrary headers.

`AutoInstall` is false by default: a hosted operation must not mutate the
filesystem, so a missing tool is reported as an `external_tool` failure. The CLI
sets it to preserve its historical behavior. `IsolatedWorkspace` gives each
operation its own subdirectory under `WorkDir`; a long-lived agent or worker
sharing one work directory should set it. `DisableHistory` suppresses the CLI
history entry an embedded caller would otherwise append to the user's history
file.

## Lifecycle and concurrency

- Construct one `Engine` with `New` and reuse it. It holds no package globals
  and is safe for concurrent use.
- Each `Resolve`/`Download` call is independent; a shared per-host rate limiter
  is the only cross-call state, by design.
- `Config.WorkDir` is engine-owned scratch for the duration of a call. A hosted
  caller should use a fresh, dedicated directory per operation, or set
  `IsolatedWorkspace`, so concurrent jobs cannot mix.
- Mutable per-engine state (the X/Twitter query-ID cache and tool paths) lives on
  an engine-owned `Deps`, not on package globals. The transport stays a package
  level immutable, concurrency-safe shared service.

## Cancellation

Every call accepts a `context.Context`. A context that is already done before
the call starts, or that becomes done during it, yields an error whose category
is `ErrorCanceled` wrapping the context error. `Config.Timeout`, when positive,
bounds each call.

## Events

Progress is reported through an `EventSink` as structured, presentation-neutral
events (kind, stage, URL, item id, byte counts, attempt, stable reason codes).
Terminal formatting lives only in the CLI/TUI adapters. A nil sink is safe: the
engine substitutes a discarding sink and never falls back to terminal output on
the converted execution paths.

Sinks must be best-effort, must not block the engine for long periods, and must
not influence or cancel the operation. The engine delivers events through an
internal bounded, panic-recovering notifier, so a slow or misbehaving sink drops
events rather than stalling extraction.

Every path reachable from `Resolve`/`Download` is event-driven: Instagram,
X/Twitter, hashtag search, Reddit, Album, the browser fallback, and the batch and
worker-pool paths. Legacy CLI narration is preserved byte-for-byte only when no
sink is supplied.

Event `Reason` values are stable machine-readable codes registered in
`internal/event/reasons.go`. `Detail` is a redacted, bounded human hint: raw
response bodies, cookies, authorization headers, tokens, and URL query strings
never reach an event. `KindInfo` carries operation facts that are neither a
warning nor a terminal item outcome.

The sink may be carried on the operation context (`event.WithSink`), which is how
nested extractor helpers emit without a sink parameter in every signature.

## Artifacts

`Download` reports only the files **created by that operation** as an `Artifact`.
The operation records what already existed before it started, so a reused work
directory can never leak another job's artifacts. Engine bookkeeping directories
(`_tansu_cache`, `.tansu`) and in-progress `.part`/`.ytdl` files are
never reported. `Path` is absolute;
`SHA256`, `Size`, and `MIMEType` are computed for the caller. The caller owns
the files after the call returns (typically: upload, then delete).

A streaming `ArtifactSink` that avoids a shared filesystem is deferred to a
later phase.

## Errors

All failures are returned as `*engine.Error` with a stable `ErrorKind`,
reachable with `engine.ErrorKindOf` or `engine.IsErrorKind` and
`errors.As`/`errors.Is`. Categories: `validation`, `authentication_required`,
`unsupported_source`, `rate_limited`, `temporary`, `canceled`, `external_tool`,
and `permanent`. Cancellation is never re-categorized. Unknown causes map to
`temporary` (retryable by default).

## External tools

The generic download path requires the yt-dlp executable; audio-only extraction
and stream merging require ffmpeg; browser fallback requires Chrome/Chromium.
Hosted deployments should provision these tools ahead of time.

`Engine.Capabilities(ctx)` reports which tools are reachable (`ToolStatus` with
name, required flag, availability, and resolved path). The probe is read-only: it
never installs a tool, never downloads anything, and never mutates the
filesystem, so a health check has no side effects. Auto-install happens only when
`Config.AutoInstall` is explicitly set.

## Verifying the public surface

```bash
go doc github.com/sk3y04/tansu/engine
make check            # formatting, vet, lint, and race tests
make engine-example   # compiles a standalone external-consumer module
```

The generated reference is published at
<https://pkg.go.dev/github.com/sk3y04/tansu/engine>; pkg.go.dev
updates after a tagged release is pushed.
