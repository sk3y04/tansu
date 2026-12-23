# Releasing tansu

One repository, one binary, two artifact channels: GitHub Release archives via
GoReleaser and a multi-arch container image on GHCR
(`ghcr.io/sk3y04/tansu`). Releases are cut from `v*` tags.

## Pre-flight checklist

1. **Bump version** in `internal/version/version.go` (and release metadata if
   needed) so unstamped builds match the tag.
2. **Update `CHANGELOG.md`** under a `## [X.Y.Z] - YYYY-MM-DD` section; the
   workflow extracts that section as the GitHub Release notes.
3. **Verify modules and generated client**:
   ```bash
   for m in . ./cmd/tansu ./web; do (cd "$m" && go mod tidy); done
   make web-api-gen
   git diff --exit-code
   ```
4. **Run the full gate and local artifact build** from a clean checkout:
   ```bash
   make check            # fmt-check, vet, lint, go test -race across modules
   make build            # rebuilds web/dist then embeds it into ./tansu
   make engine-example   # external-consumer module compiles
   make release-dry-run  # cross-compiles release binaries into dist/
   goreleaser check      # validates .goreleaser.yaml (if installed)
   ```
5. **Smoke the embedded binary**:
   ```bash
   ./tansu serve --host 127.0.0.1 --port 8791 --data-dir /tmp/tansu-release
   curl -fsS http://127.0.0.1:8791/healthz
   curl -fsS http://127.0.0.1:8791/api/v1/health
   ```
   Confirm `GET /` serves the SPA and `./tansu --help` lists `grab`, `tui`,
   `serve`, `torrent`, and `status`.
6. **Optionally build the image locally**:
   ```bash
   docker build -t tansu:local .
   docker run --rm tansu:local --help
   docker run --rm tansu:local serve --help
   ```

## Tag and publish

The root, CLI, and web modules are tagged together on the same commit:

```bash
git tag -a vX.Y.Z -m "vX.Y.Z"
git tag -a cmd/tansu/vX.Y.Z -m "cmd/tansu/vX.Y.Z"
git tag -a web/vX.Y.Z -m "web/vX.Y.Z"
git push origin master vX.Y.Z cmd/tansu/vX.Y.Z web/vX.Y.Z
```

The `Release` workflow (`.github/workflows/release.yml`) runs on `v*` tags and
`workflow_dispatch` (snapshot dry run):

- builds `web/dist` and runs tests/quality gates;
- runs **GoReleaser** (`.goreleaser.yaml`) to publish GitHub Release archives
  for `linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64`, and
  `windows/amd64`, with `checksums.txt` and version/commit/build-date injected
  via `-ldflags`;
- builds and pushes the multi-arch image (`linux/amd64`, `linux/arm64`) to
  `ghcr.io/sk3y04/tansu` tagged `vX.Y.Z`, `X.Y.Z`, and `latest`.

## Post-release verification

1. **GitHub Release assets**:
   ```bash
   gh release view vX.Y.Z --repo sk3y04/tansu
   gh release download vX.Y.Z --repo sk3y04/tansu --pattern checksums.txt
   sha256sum -c checksums.txt   # against the downloaded archives/binaries
   ```
   Verify all five platform archives exist and the extracted binary reports
   the expected version (`tansu --version`).
2. **Multi-arch GHCR image**:
   ```bash
   docker buildx imagetools inspect ghcr.io/sk3y04/tansu:vX.Y.Z
   # expect both linux/amd64 and linux/arm64 manifests, plus :latest
   docker run --rm ghcr.io/sk3y04/tansu:vX.Y.Z --help
   docker run --rm -d -p 8791:8791 ghcr.io/sk3y04/tansu:vX.Y.Z
   curl -fsS http://127.0.0.1:8791/healthz
   ```
3. **Go module / docs** (root, CLI, and web modules are tagged together as
   `vX.Y.Z`, `cmd/tansu/vX.Y.Z`, and `web/vX.Y.Z`): confirm
   `pkg.go.dev/github.com/sk3y04/tansu/engine` and
   `go install github.com/sk3y04/tansu/cmd/tansu@vX.Y.Z`
   resolve.

## Repository settings required once

- **Workflow permissions**: `Settings → Actions → General` must allow read/write
  workflow permissions (or rely on the job-level `permissions:` block already
  declared in `release.yml`: `contents: write`, `packages: write`,
  `id-token: write`, `attestations: write`).
- **GHCR package visibility**: the first push creates the
  `ghcr.io/sk3y04/tansu` package. Make it public under
  `Packages → tansu → Settings` if anonymous pulls are desired, and
  ensure the repository is linked to the package. `GITHUB_TOKEN` with
  `packages: write` is sufficient; no PAT is required.
- **Protected tags** (optional): restrict `v*` tag creation to maintainers.
- **Goreleaser config**: keep `.goreleaser.yaml` in sync with
  `.github/workflows/release.yml`; `workflow_dispatch` produces snapshot
  artifacts without publishing.
