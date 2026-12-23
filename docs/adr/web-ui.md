# ADR: Self-hosted web UI (`tansu serve`)

- **Status:** Accepted (Milestone 0)
- **Branch:** `feat/web-ui`
- **Starting commit:** `9d8c8b5d1719abc17c0523a3af888a70e5997692` (`master` = tag `v0.12.0`)
- **Date:** 2026-12-19
- **Spec:** `hermes_autonomous_execution_spec_tansu_selfhosted_web_ui.md` (workspace)
- **Supersedes:** the "no native HTTP API until a second client needs it" deferral in the workspace `new-features-implementation-plan.md` (PR 2). The trigger is met: this UI is that second client.

## 1. Decision

Add a third transport to the engine — `tansu serve`: a self-hosted web UI (REST + SSE + embedded SPA) that drives the engine's full feature surface **in-process**. Not SaaS (no accounts/billing/teams), not desktop (no Wails): one static binary, `CGO_ENABLED=0`, run on the user's own server or laptop and opened in a browser. The web UI is engine-native, exactly like the CLI and TUI.

## 2. Why now / deferral trigger

The workspace deferred a native HTTP API "only when a second client needs it". The private product already consumes the facade in-process; the self-hosted web UI is the second client that needs a network transport. The deferral is lifted; `tansu-agent-rules/PUBLIC-ENGINE-AGENTS.md` is amended in the same change (web transport is owned code; the "Chi API server" ban is scoped to the root library module, not the repo).

## 3. Module layout: three-module DAG in one repo

Go `internal/` visibility is **import-path-prefix based**: any package whose path is prefixed by `github.com/sk3y04/tansu/` may import that module's `internal/*`. The split therefore keeps every existing consumer working while isolating the transports:

```text
/                     module github.com/sk3y04/tansu       — engine facade + internal/* (library)
/cmd/tansu       module .../cmd/tansu                        — cobra CLI + serve wiring (composition root, main)
/web                  module .../web                                   — web/webapi server + embedded SPA + frontend source
/engine/externaltest  existing standalone facade-consumer module (untouched)
```

Dependency DAG: `cmd → core`, `cmd → web`, `web → core`. No mutual requires, no cycles. `webapi` stays an exported package inside the `web` module so `cmd` can import it (`web/internal/*` would be invisible to `cmd`). The root module keeps its published import path and tag; cobra leaves the root `go.mod` (charm stays — `internal/tui` is root). `go install github.com/sk3y04/tansu/cmd/tansu@latest` keeps working because module path = package path; releasing the CLI from the split requires tagging `cmd/tansu/vX.Y.Z` alongside the root tag (release process note, see §7).

Tied by the repo's checked-in `go.work` (`.`, `./cmd/tansu`, `./web`, `./engine/externaltest`). Published `cmd` and `web` modules carry no `replace` directives (Go rejects them for `go install pkg@version`); their requirements name the matching root release version, and `go.work` resolves the local tree during development.

Why not keep one module: a single module would force the root library `go.mod` to carry chi and the SPA toolchain for every facade consumer, and would make the "library never imports a transport" boundary a convention instead of a build graph property. Why not separate repos: the web transport and the engine ship as one binary from one release; splitting repos would fork the tag dance for no isolation gain.

## 4. Boundary rules (enforced by tests, not prose)

- `internal/archboundary` (root module): root never requires/imports `cmd/tansu` or `web`; root never imports `go-chi/chi`; `internal/*` outside `internal/tui` never imports `charm.land/*`; `internal/tui` never imports chi or `web`; `package engine` stays terminal-free (no charm, no chi, no `internal/tui`).
- `web/webapi/boundary_test.go`: `web` never imports `internal/tui` or `cmd/tansu`.
- Runs in the normal `go test ./...` pass of each module (`go list`-based, house pattern from the private repo's boundary tests).

## 5. Inventory audit — verified vs corrected

The spec's §3 inventory was verified against live code at `v0.12.0`. Confirmed as written: facade surface (`engine.New/Resolve/Download/Capabilities/Config`, package-level `VaultBrowse/VaultSearch/EncodeCapabilities/Encode`), the v0.12 `Config` additions (`ProxyURL`, `WriteSubs`, `SubLangs`, `RetryAttempts`, all validated by `New`), `engine.Event` kinds/fields, `app.Download/Scan/ScanResolved`, `collection.Add/List/Get/Remove/Sync/RecordCaptures`, `watch.Add/List/Get/Remove/MarkRun/MarkRunWithStatus/MarkInterruptedIfRunning`, `history.List/Add/Get/Delete/Clear`, `session.List/Delete/OpenOrCreate/Load` with statuses `pending/running/succeeded/failed/skipped`, `catalog.LoadCollections/SaveCollections/UpsertCollection/ListRevisions`, `torrentqueue.Store` (`Add/List/Get/Update/Start/Pause/Retry/Cancel/SetImportTarget/Remove/LockRunner` + entries JSON + `runner.lock`), `slskd.New` + client, `config`, `archive.IngestCaptureManifest/VerifyVault`, `manifest.WriteCaptureItem/VerifyCaptureDir/RunPath`, `encode.ProbeCapabilities` + facade `Encode/EncodeCapabilities`, `doctor.Run`, `diagnose.Hint`, TUI runner migrated onto `app.Download` (`internal/tui/runner.go`).

Corrections found in the audit (the spec's inventory overstates three items):

1. **No `internal/dedup` package.** Dedup is `dedupeLinks` inside `internal/dispatcher` (URL-level) plus the CLI-level `scanDuplicateGroups`/`deleteDuplicateGroups` in `cmd/tansu/dedup.go` (file-level). The web API's dedup surface, if any, must call the CLI's file-scan logic through a shared helper or duplicate it in `web`; there is no importable library package to call.
2. **No `internal/cookies` package.** Cookie handling lives in `internal/extractor` (`InspectCookies`, `loadNetscapeCookies`, `cookieHeaderForHosts`) and the Netscape file format itself. The spec's "cookie jar CRUD" maps onto `extractor.InspectCookies` for reads and file write-through for sets; there is no jar abstraction to CRUD against.
3. **No `watch.Run` function.** The watch *run* semantics live in `cmd/tansu/main.go` (`watchCmd` run path: `MarkInterruptedIfRunning` → `session.OpenOrCreate("watch-"+name)` → `app.Download` → `MarkRunWithStatus`). The serve-owned watch runner must replicate that sequence in `web` (or lift it into a shared internal package); it cannot call a `watch.Run` that does not exist.
4. Minor: `internal/slskd` has no single exported "health" function at package level — health is `engine.CheckSoulseek` over `slskd.Client`; the four-state health + warnings DTO in the API is built from that.

None of these corrections block M0; they shape M3–M5 implementation (lift shared logic into `internal/` when the second consumer appears, rather than inventing fake packages).

## 6. Contract and transport decisions (spec §1.2 defaults, adopted)

- Router: `github.com/go-chi/chi/v5` (house style from the private backend).
- API contract: hand-written `contracts/openapi.yaml` (OpenAPI 3.1) as single source of truth; TS client via `openapi-typescript` + `openapi-fetch`; Go handlers implemented against the contract with schema-validating tests. No oapi-codegen server stubs. `make web-api-gen` regenerates; CI checks the diff like `go mod tidy`.
- Job identity: reuse `internal/session` for download jobs; torrents and Soulseek keep their own durable stores. Never fork a third job state machine. Keep the ADR-004 spellings `completed`/`cancelled` (double-l) in the web DTO; map store statuses (`succeeded`, session-level) into that DTO in `web/webapi`.
- Runner ownership: `serve` owns the runners (download sessions, `torrent queue run` loop, Soulseek reconciler/watch). CLI/TUI keep today's behavior (write intent, never start a runner). If another process holds `runner.lock`, serve degrades to view-only for that subsystem (`starting`/`ready`/`view_only`/`degraded`/`error`).
- Auth: single-user, no accounts. Loopback binds, and containers explicitly run with `--web-auth local` and a loopback-only published port, are trusted locally with an exact loopback `Host` allowlist and same-origin `Origin`/`Referer` checks on browser writes (no token/paste). Non-loopback binds in auto mode or explicit `--web-auth token`/`--web-token`/`TANSU_WEB_TOKEN` use one shared bearer token (generate + persist + print once if unset), required on every route except health.
- Listen: `127.0.0.1:8791` default (`--web-listen` / `TANSU_WEB_LISTEN`); fail closed on port conflict; never silently bind another interface.
- Events: SSE with monotonic per-job `sequence`, `Last-Event-ID` resume, terminal-state stream end, heartbeat comments (house pattern from `contracts/reference/local-v1.yaml`). Frontend consumes via `fetch()` streaming (Authorization header support), not `EventSource`.
- Frontend: Vue 3.5 + Vite + TypeScript + `reka-ui` + `lucide-vue-next` + hand-rolled `Pe*` primitives. No Nuxt, no Tailwind, no Pinia, no vue-router. npm with committed lockfile. Design system: `web/DESIGN.md` — ported from tansu-private's `tansu-opencode-ui/DESIGN.md` in M1, rewritten post-M6 as the matte graphite desktop workstation system (hex token set, self-hosted Public Sans, light mirror theme); the agent-facing rule subset lives in `.agents/rules/frontend.md`.
- Embedding: `//go:embed all:dist` in `web/webapi/`; commit `web/dist/.gitkeep`; API-only JSON hint page when no `index.html`. Makefile builds `web/dist` before release; CI builds it too.
- Postgres: optional. `TANSU_DATABASE_URL` enables FTS search + vault schema; without it, fall back to `engine.VaultSearch`. Docker compose ships an optional postgres profile.
- Errors: engine typed errors map 1:1 to stable error-envelope codes (`{"error":{"code":"...","message":"..."}}`); v0.12 extended typed errors to the native extractors, so the envelope covers every failure kind without string matching. Redaction: no cookie values, no token, no raw filesystem paths in error bodies.

## 7. Release-process consequence

The root module keeps tag `vX.Y.Z` for the library. The CLI binary lives in `cmd/tansu` and the web transport in `web`, both separate modules: cutting a release tags all three together on the same commit — `vX.Y.Z` (root), `cmd/tansu/vX.Y.Z` (CLI), and `web/vX.Y.Z` (web) — so `go install github.com/sk3y04/tansu/cmd/tansu@latest` resolves. `docs/RELEASING.md` and the release workflow are updated accordingly (the release workflow builds `web/dist` before cross-compiling).

## 8. What this ADR does not decide

- Route-by-route DTO shapes: frozen in `contracts/openapi.yaml` (M0 deliverable), refined per milestone.
- LAN/public exposure hardening (Host/Origin allowlist specifics): documented reverse-proxy territory; the server fails closed to loopback by default and requires explicit allowlist config when `--web-listen` is not loopback.
- Rate limiting: optional per-subsystem later; not in MVP.