# syntax=docker/dockerfile:1
#
# tansu container image: always-on Web UI + runner (CLI/TUI remain
# reachable through `docker exec`).
#
# Build:
#   docker build -t tansu:local .
#   docker build --build-arg VERSION=0.14.0 --build-arg COMMIT="$(git rev-parse --short HEAD)" \
#     --build-arg BUILD_DATE="$(date -u +%Y-%m-%dT%H:%M:%SZ)" -t tansu:local .
#
# Run:
#   docker run --rm -p 8791:8791 -v tansu-data:/data tansu:local
#   docker run --rm -p 8791:8791 --device /dev/dri:/dev/dri -v tansu-data:/data tansu:local
#   docker run --rm tansu:local --help
#   docker run --rm tansu:local status <session>
#
# Multi-stage on purpose: a node stage builds the SPA into web/dist, then the
# Go workspace build embeds it, so one static binary serves both the API/UI
# and the CLI/TUI. ffmpeg (plus Intel VA-API/oneVPL QSV runtime drivers on
# x86_64) comes from the distro packages; yt-dlp auto-installs into the
# persistent cache on first use (`tansu install` pre-warms it), and
# Chrome/Chromium is intentionally not bundled in the minimal image.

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
# The repo is a multi-module workspace (root library, cmd/tansu CLI, web
# server), so every go.mod/go.sum and go.work must be present for the
# workspace-aware build.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
# git enables the GOPROXY direct fallback when a fresh tag has not yet reached
# the module proxy.
RUN apk add --no-cache ca-certificates git
WORKDIR /src
ARG TARGETOS=linux
ARG TARGETARCH=amd64
ARG VERSION
ARG COMMIT
ARG BUILD_DATE
ENV CGO_ENABLED=0
COPY go.mod go.sum go.work go.work.sum ./
COPY cmd/tansu/go.mod cmd/tansu/go.sum ./cmd/tansu/
COPY web/go.mod web/go.sum ./web/
COPY engine/externaltest/go.mod ./engine/externaltest/
RUN go mod download
COPY . .
COPY --from=webbuild /web/dist ./web/dist
RUN GOOS="${TARGETOS}" GOARCH="${TARGETARCH}" go build -trimpath -buildvcs=false \
    -ldflags "-s -w \
      -X github.com/sk3y04/tansu/internal/version.Version=${VERSION#v} \
      -X github.com/sk3y04/tansu/internal/version.Commit=${COMMIT} \
      -X github.com/sk3y04/tansu/internal/version.BuildDate=${BUILD_DATE}" \
    -o /out/tansu ./cmd/tansu

# Stage 3 - minimal runtime. Non-root UID/GID default to 10001; compose/build
# args can align them with the host operator (see docker-compose.yml). All
# durable state lives under /data: downloads, vault, config and runner state.
FROM alpine:3.25 AS runtime
ARG UID=10001
ARG GID=10001
ARG VERSION
ARG COMMIT
ARG BUILD_DATE
LABEL org.opencontainers.image.title="tansu" \
      org.opencontainers.image.description="Single-binary tansu Web UI + runner with embedded SPA" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${COMMIT}" \
      org.opencontainers.image.created="${BUILD_DATE}"
RUN apk add --no-cache ca-certificates ffmpeg tzdata && \
    if [ "$(uname -m)" = "x86_64" ]; then \
      apk add --no-cache intel-media-driver onevpl-intel-gpu; \
    fi && \
    addgroup -S -g "${GID}" tansu && \
    adduser -S -D -H -u "${UID}" -h /home/tansu -s /sbin/nologin -G tansu tansu && \
    mkdir -p /data/downloads /data/roots /data/vault /data/config /data/state /data/cache /data/cookies /home/tansu && \
    chown -R tansu:tansu /data /home/tansu
COPY --from=build /out/tansu /usr/local/bin/tansu
ENV HOME=/home/tansu \
    TANSU_DATA_DIR=/data \
    TANSU_ROOTS_DIR=/data/roots \
    TANSU_HOST_FS_ROOT=/host
USER tansu
WORKDIR /data
VOLUME /data
EXPOSE 8791
HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
    CMD wget -q -O /dev/null http://127.0.0.1:8791/healthz || exit 1
ENTRYPOINT ["/usr/local/bin/tansu"]
CMD ["serve", "--host", "0.0.0.0"]
