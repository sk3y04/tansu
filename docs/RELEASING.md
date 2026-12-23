# Releasing `provenance-engine`

This document describes how to prepare, verify, and publish a tagged release of
the public engine, and records the licensing questions that require owner or
legal review before the first tag.

## Module and artifacts

| Item | Value |
|------|-------|
| Go module | `github.com/sk3y04/provenance-engine` |
| Public facade | `github.com/sk3y04/provenance-engine/engine` |
| API documentation | <https://pkg.go.dev/github.com/sk3y04/provenance-engine/engine> |
| CLI binary / command | `provenance` (unchanged across the repository rename) |
| License | MIT (`LICENSE`) |
| Go version | 1.27 (see `go.mod`) |

Published release assets are the `provenance` CLI, named
`provenance_<version>_<os>_<arch>[.exe]`, plus `checksums.txt`. The Go module
itself is consumed by import path at a tagged version; it has no build step.

## Quality gate

Run from a clean checkout before tagging:

```bash
make check                 # fmt-check, vet, lint, go test -race across modules
go build -o provenance ./cmd/provenance
make engine-example        # external-consumer module compiles
make release-dry-run       # cross-compiles + checksums into dist/
```

`make release-dry-run` mirrors `.github/workflows/release.yml`. Both build the
`provenance` CLI for linux/darwin/windows on amd64/arm64 with `CGO_ENABLED=0`
and `-trimpath`, then write `dist/checksums.txt`.

## Exported API surface

Release review covers every exported identifier in `engine/`. The current
surface is intentional and includes:

- core: `Engine`, `New`, `Config`, and the `Resolve`/`Download` methods;
- request/result types: `ResolveRequest`, `DownloadRequest`, `FilterOptions`,
  `Source`, `Item`, `MediaAsset`, `TextContent`, `Artifact`, `Counts`,
  `Result`, and their kind string types;
- events and errors: `Event`, `EventKind`, `Stage`, `EventSink`, `NopSink`,
  `SinkFunc`, `Error`, `ErrorKind`, `ErrorKindOf`, `IsErrorKind`;
- Torrent: `InspectTorrent`, `FetchTorrent`, and their options/result types;
- Vault: `VaultBrowse`, `VaultSearch`, and overview/capture/collection DTOs;
- Encode: `EncodeCapabilities`, `Encode`, and request/options/progress types;
- Soulseek: `CheckSoulseek`, `SoulseekSearch`, `SoulseekEnqueue`,
  `SoulseekJobs`, `SoulseekCancel`, `SoulseekPoll`, `SoulseekIngest`,
  `LoadSoulseekProfile`, `DefaultSoulseekProfilePath`, and their DTOs;
- Subscriptions: `Collections`, `Watches`, and summary DTOs;
- the documented default and bound constants.

`make check` and `make engine-example` verify the exported surface compiles for
an external consumer. After tagging, confirm the generated reference at
<https://pkg.go.dev/github.com/sk3y04/provenance-engine/engine> reflects the
new version.

`internal/*` packages are not importable outside the module. No SQL, HTTP,
queue, object-storage, billing, or other private-product concern appears in the
public signatures. Audit with:

```bash
go doc github.com/sk3y04/provenance-engine/engine
go list -f '{{.ImportPath}}' ./engine/...
```

## External-consumer verification

`engine/externaltest` is a separate Go module that imports only the facade using
exported identifiers. It is compiled by `make engine-example` and by the
`External consumer` CI job. It now covers every exported surface: the core
Resolve/Download pair plus Torrent, Vault, Encode, Soulseek and Subscriptions.

The repository root carries a `go.work` workspace that provides the parent module
to `engine/externaltest`. This avoids a `replace` directive and, more
importantly, a pinned `require`: a pinned tag would compile the consumer against
the last release instead of the working tree, defeating the point of verifying
unreleased facade changes at HEAD. Tags v0.7.0-v0.12.0 are published; a real
consumer depends on a tag directly with no workspace:

```bash
go get github.com/sk3y04/provenance-engine@v0.12.0
```

Because the workspace is the only provider of the parent module, the external
test carries no pinned require and must not be tidied on its own. Once a
facade change is released, the pinned-tag example above works without the
workspace.

## Versioning

- Follow [Semantic Versioning](https://semver.org/). The module path has no
  `/vN` suffix, so breaking exported-API changes require a major tag and, when
  major > 1, a module-path change.
- The CHANGELOG already consumed `0.1.0` through `0.6.1` and the CLI reports
  `0.7.0`, so the first engine release is **`v0.7.0`**, continuing the existing
  sequence rather than restarting at `v0.1.0`.
- The CLI's `--version` comes from `internal/version.Version` (default
  `0.12.0`). Release builds stamp it via `-ldflags -X …version.Version=<tag
  without the leading v>` — both `.github/workflows/release.yml` and `make
  release-dry-run` do this, and `make build` stamps `git describe` output.
  Bump the default in `internal/version/version.go` in step with each release
  tag so unstamp builds still report the right release.
- The rename from `github.com/sk3y04/provenance` is a breaking import-path
  change; it is recorded in `CHANGELOG` and `docs/MIGRATION.md` and must be
  called out in the release notes.
- The module was also relicensed from GPL-3.0 to MIT in the same release; the
  release notes must state this.

## Licensing and third-party notices

- The repository is licensed **MIT** (`LICENSE`). It was relicensed from
  GPL-3.0 for the `v0.7.0` release so the private product can embed the engine
  without copyleft obligations. Only the copyright holder can relicense; the
  change was made by the repository owner.
- There is **no `NOTICE` or third-party-license file**. Go dependencies are
  declared in `go.mod`/`go.sum`; a transitive license audit has not been
  performed.
- Release artifacts contain only the statically linked `provenance` binary.
  `yt-dlp`, `ffmpeg`/`ffprobe`, and Chrome/Chromium are **not** bundled; the
  engine invokes them if present and can auto-install `yt-dlp` at runtime.

### Questions requiring owner/legal review

These are recorded as open questions; no legal conclusion is drawn here.

1. **Bundled vs. runtime-fetched tools.** If a future release bundles `yt-dlp`
   or `ffmpeg` rather than fetching them at runtime, their licenses (for
   example, ffmpeg builds may be LGPL or GPL depending on configuration) must be
   reviewed and a third-party notice added.
2. **Transitive Go dependency licenses.** A tool such as `go-licenses` should be
   run and its output reviewed; the MIT license requires retaining third-party
   copyright notices in distributions.

## Verifying a release

Every tag publish produces four independent guarantees; consumers can check
any of them:

1. **Checksums** — `checksums.txt` covers every binary:

   ```bash
   sha256sum -c checksums.txt
   ```

2. **SLSA build provenance** — each binary carries an attestation bound to the
   workflow run that built it. With the GitHub CLI:

   ```bash
   gh attestation verify provenance_0.12.0_linux_amd64 \
     --repo sk3y04/provenance-engine
   ```

3. **cosign (keyless)** — `cosign sign-blob` wrote one self-contained
   verification bundle (`.bundle`) next to every binary and the checksums
   file, and the release attaches them. Verification pins the OIDC issuer and
   the workflow identity:

   ```bash
   cosign verify-blob \
     --bundle provenance_0.12.0_linux_amd64.bundle \
     --certificate-identity-regexp 'https://github.com/sk3y04/provenance-engine/\.github/workflows/release\.yml@' \
     --certificate-oidc-issuer 'https://token.actions.githubusercontent.com' \
     provenance_0.12.0_linux_amd64
   ```

   (cosign v3 signs blobs into the bundle format; the v2-era `.sig`/`.pem`
   pair is superseded.) Signing is best effort in the workflow (a Sigstore
   outage cannot block a release), so a missing `.bundle` is not automatically
   a broken artifact.

4. **SBOM** — `dist/sbom.cdx.json` is a CycloneDX 1.x document describing the
   Go module graph the release was built from.

## Distribution channels

- **GitHub releases** — binaries, checksums, SBOM, cosign material, notes.
- **Go module / API docs** — the tagged Go module and generated reference at
  <https://pkg.go.dev/github.com/sk3y04/provenance-engine/engine>.
- **Container image** — `ghcr.io/sk3y04/provenance-engine:<tag>` and `:latest`
  (see the Dockerfile; static binary, distro ffmpeg, yt-dlp auto-installs on
  first use, Chrome not bundled).
- **Homebrew** — no tap is automated yet. To publish one, create a
  `homebrew-tap` repository and keep `Formula/provenance.rb` in step with each
  tag (url and sha256 from `checksums.txt`):

  ```ruby
  class Provenance < Formula
    version "0.12.0"
    desc "Single-binary media collector, source archive, and knowledge vault"
    homepage "https://github.com/sk3y04/provenance-engine"
    license "MIT"
    on_macos do
      on_arm do
        url "https://github.com/sk3y04/provenance-engine/releases/download/v#{version}/provenance_#{version}_darwin_arm64.tar.gz"
        sha256 "<darwin-arm64 checksum>"
      end
    end
    on_linux do
      on_intel do
        url "https://github.com/sk3y04/provenance-engine/releases/download/v#{version}/provenance_#{version}_linux_amd64.tar.gz"
        sha256 "<linux-amd64 checksum>"
      end
    end
    def install
      bin.install "provenance"
    end
  end
  ```

  (The formula assumes tarball assets; until release artifacts are archived
  per platform, download the bare binaries and adjust `install`/`url`
  accordingly.)

## Tagging (manual, after review)

The latest published release is `v0.12.0`; `v0.11.0` was the previous
published release. (`v0.10.0` was tagged but never published — its release
gate failed on the seeding defect fixed in 0.10.1; the tag remains an
unreleased marker.)

For each new release, run `make check`; after the human review gate,
`make release-dry-run VERSION=vX.Y.Z` is the local evidence for the artifact
set. Tag and push the reviewed version:

```bash
git tag -a vX.Y.Z -m "<release summary>"
git push origin master --tags
```

The `Release` workflow builds `provenance` for every published platform and
attaches the binaries and `checksums.txt` to the GitHub release. A manual
`workflow_dispatch` run builds artifacts without publishing.