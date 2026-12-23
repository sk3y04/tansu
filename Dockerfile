# syntax=docker/dockerfile:1
#
# provenance container image: always-on Web UI + runner (CLI/TUI remain
# reachable through `docker exec`).
#
# Build:
#   docker build -t provenance:local .
#   docker build --build-arg VERSION=0.12.0 --build-arg COMMIT="$(git rev-parse --short HEAD)" \
#     --build-arg BUILD_DATE="$(date -u +%Y-%m-%dT%H:%M:%SZ)" -t provenance:local .
#
# Run:
#   docker run --rm -p 8791:8791 -v provenance-data:/data provenance:local
#   docker run --rm provenance:local --help
#   docker run --rm provenance:local status <session>
#
# Multi-stage on purpose: a node stage builds the SPA into web/dist, then the
# Go workspace build embeds it, so one static binary serves both the API/UI
# and the CLI/TUI. ffmpeg comes from the distro package; yt-dlp auto-installs
# into the persistent cache on first use (`provenance install` pre-warms it),
# and Chrome/Chromium is intentionally not bundled in the minimal image.

ARG VERSION=dev
ARG COMMIT=unknown
ARG BUILD_DATE=unknown

# Stage 1 - build the SPA. npm ci uses the committed lockfile for a
# reproducible layer; the output is platform independent.
FROM --platform=$BUILDPLATFORM node:22-alpine AS webbuild
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci --ignore-scripts
COPY web/ ./
RUN npm run build

# Stage 2 - cross-compile the stripped static binary with the embedded SPA.
# The repo is a multi-module workspace (root library, cmd/provenance CLI, web
# server), so every go.mod/go.sum and go.work must be present for the
# workspace-aware build.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
WORKDIR /src
ARG TARGETOS=linux
ARG TARGETARCH=amd64
ARG VERSION
ARG COMMIT
ARG BUILD_DATE
ENV CGO_ENABLED=0
COPY go.mod go.sum go.work go.work.sum ./
COPY cmd/provenance/go.mod cmd/provenance/go.sum ./cmd/provenance/
COPY web/go.mod web/go.sum ./web/
COPY engine/externaltest/go.mod ./engine/externaltest/
RUN go mod download
COPY . .
COPY --from=webbuild /web/dist ./web/dist
RUN GOOS="${TARGETOS}" GOARCH="${TARGETARCH}" go build -trimpath -buildvcs=false \
    -ldflags "-s -w \
      -X github.com/sk3y04/provenance-engine/internal/version.Version=${VERSION#v} \
      -X github.com/sk3y04/provenance-engine/internal/version.Commit=${COMMIT} \
      -X github.com/sk3y04/provenance-engine/internal/version.BuildDate=${BUILD_DATE}" \
    -o /out/provenance ./cmd/provenance

# Stage 3 - minimal runtime. Non-root UID/GID default to 10001; compose/build
# args can align them with the host operator (see docker-compose.yml). All
# durable state lives under /data: downloads, vault, config and runner state.
FROM alpine:3.22 AS runtime
ARG UID=10001
ARG GID=10001
ARG VERSION
ARG COMMIT
ARG BUILD_DATE
LABEL org.opencontainers.image.title="provenance" \
      org.opencontainers.image.description="Single-binary provenance Web UI + runner with embedded SPA" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${COMMIT}" \
      org.opencontainers.image.created="${BUILD_DATE}"
RUN apk add --no-cache ca-certificates ffmpeg tzdata && \
    addgroup -S -g "${GID}" provenance && \
    adduser -S -D -H -u "${UID}" -h /home/provenance -s /sbin/nologin -G provenance provenance && \
    mkdir -p /data/downloads /data/vault /data/config /data/state /data/cache /home/provenance && \
    chown -R provenance:provenance /data /home/provenance
COPY --from=build /out/provenance /usr/local/bin/provenance
ENV HOME=/home/provenance \
    PROVENANCE_DATA_DIR=/data
USER provenance
WORKDIR /data
VOLUME /data
EXPOSE 8791
HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
    CMD wget -q -O /dev/null http://127.0.0.1:8791/healthz || exit 1
ENTRYPOINT ["/usr/local/bin/provenance"]
CMD ["serve", "--host", "0.0.0.0"]
