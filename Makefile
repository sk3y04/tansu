.PHONY: test vet lint fmt fmt-check check build engine-example release-dry-run clean all web-install web-build web-api-gen web-test generate

# Version stamped into release artifact names. Falls back to "dev" outside a
# tagged checkout; the release workflow passes the pushed tag.
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
# Binary version stamp: the same value without the leading "v", injected into
# internal/version so `provenance --version` matches the release tag.
RELEASE_VERSION := $(patsubst v%,%,$(VERSION))
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
BUILD_DATE ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ 2>/dev/null || echo unknown)
VERSION_PKG := github.com/sk3y04/provenance-engine/internal/version
LDFLAGS := -s -w -X $(VERSION_PKG).Version=$(RELEASE_VERSION) -X $(VERSION_PKG).Commit=$(COMMIT) -X $(VERSION_PKG).BuildDate=$(BUILD_DATE)
PLATFORMS := linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64
DIST := dist

# Multi-module repository (see docs/adr/web-ui.md): the root module is the
# engine library, cmd/provenance is the CLI composition root, web carries the
# self-hosted web transport. Workspace-wide gates iterate every module.
MODULES := . ./cmd/provenance ./web

test:
	@for m in $(MODULES); do (cd $$m && go test -race -count=1 ./...) || exit 1; done

vet:
	@for m in $(MODULES); do (cd $$m && go vet ./...) || exit 1; done

lint:
	@for m in $(MODULES); do (cd $$m && golangci-lint run ./...) || exit 1; done

tidy-check:
	@for m in $(MODULES); do (cd $$m && go mod tidy); done
	git diff --exit-code -- go.mod go.sum cmd/provenance/go.mod cmd/provenance/go.sum web/go.mod web/go.sum

fmt:
	@for m in $(MODULES); do (cd $$m && golangci-lint fmt) || exit 1; done

fmt-check:
	@for m in $(MODULES); do (cd $$m && golangci-lint fmt --diff) || exit 1; done

check: fmt-check vet lint test

# `build` always refreshes the embedded SPA first so a Go build never ships a
# stale or missing web/dist. `generate` is the go-generate equivalent.
build: web-build
	go build -ldflags "$(LDFLAGS)" -o provenance ./cmd/provenance/

generate: web-build

# --- web module (npm lives at web/) ---------------------------------------

web-install:
	cd web && npm ci

web-build:
	@test -d web/node_modules || (cd web && npm ci --ignore-scripts)
	cd web && npm run build
	@# vite emptyOutDir removes the committed .gitkeep; restore it (with its
	@# comment) so the tree stays tidy and a clean checkout always has an
	@# embeddable dist/.
	@test -f web/dist/.gitkeep || printf '%s\n' \
		'# Placeholder so the embed directory exists before the first SPA build;' \
		'# `//go:embed all:dist` in web/webapi requires at least one file in dist/.' \
		'# `vite build` (emptyOutDir) removes it; `make web-build` restores it.' \
		> web/dist/.gitkeep

# Regenerate the TypeScript client from contracts/openapi.yaml. CI checks the
# diff like `go mod tidy`; never hand-edit web/src/api/schema.d.ts.
web-api-gen:
	cd web && npm run api-gen

web-test:
	cd web && npm run test

# Compile the standalone external-consumer module that imports the public
# engine facade. It resolves the parent module through the repository go.work,
# so no replace directive is required (see docs/RELEASING.md).
engine-example:
	cd engine/externaltest && go build ./...

# Local approximation of the tag-triggered release build: cross-compile the
# `provenance` CLI for every published platform and write checksums. Mirrors
# .github/workflows/release.yml. Builds web/dist first so the embedded SPA
# ships in the release artifacts.
release-dry-run: web-build
	rm -rf $(DIST)
	@mkdir -p $(DIST)
	@for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; \
		ext=""; [ "$$os" = "windows" ] && ext=".exe"; \
		out="$(DIST)/provenance_$(VERSION)_$${os}_$${arch}$$ext"; \
		echo "building $$out"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags "$(LDFLAGS)" -o "$$out" ./cmd/provenance || exit 1; \
	done
	@cd $(DIST) && (sha256sum * > checksums.txt 2>/dev/null || shasum -a 256 * > checksums.txt)
	@echo "release artifacts written to $(DIST)/"

clean:
	rm -f provenance
	rm -rf $(DIST)

all: vet lint test build engine-example