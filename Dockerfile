# The provenance container image.
#
# Build:   docker build -t provenance --build-arg VERSION=0.12.0 .
# Run:     docker run --rm -v "$PWD/downloads:/data" provenance grab https://example.com/v -o /data
#
# The binary is static (CGO_ENABLED=0). ffmpeg comes from the distro package;
# yt-dlp is intentionally NOT baked in — the engine auto-installs it into the
# container's cache on first use (provenance install does it ahead of time if
# you prefer a cold-start-free image; add it to your volume to cache it).
# Chrome/Chromium is not bundled; the browser fallback paths need it.

FROM golang:1.27-alpine AS build
WORKDIR /src
# Dependencies first: the module layer survives source-only changes. The repo
# is a multi-module workspace (root library, cmd/provenance CLI, web server),
# so every go.mod/go.sum and go.work must be present for the build.
COPY go.mod go.sum go.work go.work.sum ./
COPY cmd/provenance/go.mod cmd/provenance/go.sum ./cmd/provenance/
COPY web/go.mod web/go.sum ./web/
RUN go mod download
COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath \
    -ldflags "-X github.com/sk3y04/provenance-engine/internal/version.Version=${VERSION#v}" \
    -o /out/provenance ./cmd/provenance

FROM alpine:3.20
RUN apk add --no-cache ca-certificates ffmpeg tzdata
COPY --from=build /out/provenance /usr/local/bin/provenance
# Unprivileged by default; downloads land in the working directory.
WORKDIR /data
VOLUME /data
ENTRYPOINT ["/usr/local/bin/provenance"]
