// This module is compiled only through the repository-root go.work workspace,
// which provides github.com/sk3y04/provenance-engine. It intentionally carries
// no replace directive and no pinned require: pinning a tag would compile this
// consumer against the last release instead of the working tree, defeating the
// point of verifying unreleased facade changes at HEAD. Tags v0.7.0-v0.11.0
// exist and are published; real consumers require the tagged version directly
// with no workspace. Do not run `go mod tidy` here while the workspace is the
// only provider of the parent module. See docs/RELEASING.md.
module github.com/sk3y04/provenance-engine/engine/externaltest

go 1.27.2
