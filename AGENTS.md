# Agent Rules — Provenance Engine (Go)

These rules are non-negotiable for every change in this repository.

## Go Style

- Follow [Effective Go](https://go.dev/doc/effective_go) and the [Go Code Review Comments](https://github.com/golang/go/wiki/CodeReviewComments).
- Format with `gofmt -s` and `goimports` (standard library, third-party, then local `github.com/sk3y04/provenance-engine` imports).
- Keep functions shallow: prefer early returns; remove `else` after `return`/`continue`.
- Remove dead code, unused parameters, pointless wrappers, and unnecessary single-implementation interfaces when safe.
- Preserve exported API compatibility unless a breaking change is explicitly requested.
- Prefer the standard library and existing package patterns over new dependencies.

## Comments

- Write concise, idiomatic godoc comments for exported packages, types, functions, methods, constants, and vars; start with the symbol name.
- Inline and internal comments explain **why** (invariants, trade-offs, workarounds, security/concurrency constraints, compatibility reasons), never **what** the code plainly does.
- Zero AI narration: no `// Step 1: ...`, no restating code, no section-divider banners, no filler docstrings on obvious unexported helpers, and no comments that merely echo a field or flag name.
- Preserve all compiler/tool directives (`//go:build`, `//go:embed`, `//go:generate`, `// +build`, cgo) and license headers.
- Do not add `//nolint` directives unless a lint finding is genuinely unavoidable (for example, an exported API signature fixed by compatibility). Every `//nolint` must name the linter and include a short justification: `//nolint:gocritic // reason`.

## Definition of Done

- A task is not complete until `make check` passes with zero errors and zero warnings.
- `make check` runs the formatting check, `go vet ./...`, `golangci-lint run`, and `go test -race ./...` across the workspace modules (`.`, `./cmd/provenance`, `./web`).
- Do not weaken linters, exclude files, or introduce unjustified `//nolint` directives to make a change pass.
- Run commands from the repository root; the repository uses `go.work` across its modules.
