// Package app provides the top-level download and scan coordination used by
// every transport - CLI, TUI, web server, or any future interface - and the
// application service that transports delegate domain work to.
package app

import (
	"context"

	"github.com/sk3y04/provenance-engine/internal/dispatcher"
	"github.com/sk3y04/provenance-engine/internal/manifest"
	"github.com/sk3y04/provenance-engine/internal/ops"
	"github.com/sk3y04/provenance-engine/internal/resolve"
)

// Download dispatches one or more URLs for downloading. See ops.Download.
func Download(ctx context.Context, urls []string, batchPath string, opts dispatcher.Options) error {
	return ops.Download(ctx, urls, batchPath, opts)
}

// Scan discovers downloadable items for the given URLs without downloading.
func Scan(ctx context.Context, urls []string, opts dispatcher.Options) ([]manifest.Manifest, error) {
	return ops.Scan(ctx, urls, opts)
}

// ScanResolved discovers downloadable items using the shared resolve model.
func ScanResolved(ctx context.Context, urls []string, opts dispatcher.Options) ([]resolve.Source, error) {
	return ops.ScanResolved(ctx, urls, opts)
}
