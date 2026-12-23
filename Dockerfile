# The provenance container image.
#
# Build:   docker build -t provenance --build-arg VERSION=0.12.0 .
# Run:     docker run --rm -p 8791:8791 -v "$PWD/downloads:/data" provenance serve
#
# Multi-stage on purpose: a node stage builds the SPA into web/dist, then the Go
# workspace build embeds it, so one static binary serves both the API and the
# UI. ffmpeg comes from the distro package; yt-dlp is intentionally NOT baked
# in - the engine auto-installs it into the container's cache on first use (run
# `provenance install` ahead of time for a cold-start-free image, or mount a
# volume to cache it). Chrome/Chromium is not bundled; the browser fallback
# paths need it.

# Stage 1 - build the SPA. npm ci runs against the committed lockfile so the
# dependency layer stays cached and reproducible, without lifecycle scripts.
FROM node:22-alpine AS webbuild
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci --ignore-scripts
COPY web/ ./
RUN npm run build

# Stage 2 - build the binary. The repo is a multi-module workspace (root
# library, cmd/provenance CLI, web server), so every go.mod/go.sum and go.work
# must be present for the workspace-aware build. The freshly built web/dist is
# copied in first so //go:embed ships the SPA inside the binary.
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum go.work go.work.sum ./
COPY cmd/provenance/go.mod cmd/provenance/go.sum ./cmd/provenance/
COPY web/go.mod web/go.sum ./web/
COPY engine/externaltest/go.mod ./engine/externaltest/
RUN go mod download
COPY . .
COPY --from=webbuild /web/dist ./web/dist
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath \
    -ldflags "-X github.com/sk3y04/provenance-engine/internal/version.Version=${VERSION#v}" \
    -o /out/provenance ./cmd/provenance

# Stage 3 - runtime. Unprivileged (loopback + 8791, no privileged ports);
# downloads land in the /data volume.
FROM alpine:3.20
RUN apk add --no-cache ca-certificates ffmpeg tzdata && \
    addgroup -S -g 10001 provenance && \
    adduser -S -D -H -u 10001 -h /home/provenance -s /sbin/nologin -G provenance provenance && \
    mkdir -p /data && \
    chown provenance:provenance /data
COPY --from=build /out/provenance /usr/local/bin/provenance
USER provenance
WORKDIR /data
VOLUME /data
EXPOSE 8791
ENTRYPOINT ["/usr/local/bin/provenance"]