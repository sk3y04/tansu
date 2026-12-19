package tui

// View-render smoke coverage and the watch-add form's settings inheritance.
// The smoke test is the cheap half of TUI coverage: every view must render
// from a default model without panicking, because a nil dereference in a view
// is a crash the user only finds by navigating there.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/sk3y04/provenance-engine/internal/ratelimit"
	"github.com/sk3y04/provenance-engine/internal/watch"
)

// writeTUIConfigFile places a TUI settings file where newConfigStore reads it.
func writeTUIConfigFile(t *testing.T, xdg, body string) error {
	t.Helper()
	dir := filepath.Join(xdg, "provenance")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "tui-config.json"), []byte(body), 0o600)
}

func TestEveryViewRendersFromDefaultModel(t *testing.T) {
	t.Setenv("PROVENANCE_SESSION_DIR", t.TempDir())
	t.Setenv("PROVENANCE_WATCH_FILE", t.TempDir()+"/watch.json")
	t.Setenv("PROVENANCE_HISTORY_FILE", t.TempDir()+"/history.json")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	cases := []struct {
		name string
		view view
		prep func(m *model)
	}{
		{"main", viewMain, nil},
		{"sessions", viewSessions, nil},
		{"session-detail", viewSessionDetail, func(m *model) { m.sessCursor = 0 }},
		{"watches", viewWatches, nil},
		{"history", viewHistory, nil},
		{"new-download", viewNewDownload, nil},
		{"scan-pick", viewScanPick, nil},
		{"runner", viewRunner, func(m *model) {
			m.runner = runnerState{title: "t", urls: []string{"https://example.com"}, startAt: m.runner.startAt}
		}},
		{"archive-search", viewArchiveSearch, nil},
		{"collections", viewCollections, nil},
		{"collection-detail", viewCollectionDetail, nil},
		{"vault", viewVault, nil},
		{"vault-revisions", viewVaultRevisions, nil},
		{"encode", viewEncode, nil},
		{"archive-menu", viewArchiveMenu, nil},
		{"archive-url", viewArchiveURL, nil},
		{"archive-session", viewArchiveSession, nil},
		{"archive-import", viewArchiveImport, nil},
		{"archive-import-pdf", viewArchiveImportPDF, nil},
		{"archive-import-git", viewArchiveImportGit, nil},
		{"archive-import-docs", viewArchiveImportDocs, nil},
		{"archive-import-openapi", viewArchiveImportOpenAPI, nil},
		{"archive-import-web", viewArchiveImportWeb, nil},
		{"manifest-show", viewManifestShow, nil},
		{"manifest-verify", viewManifestVerify, nil},
		{"torrent-queue", viewTorrentQueue, nil},
		{"torrent-add", viewTorrentAdd, nil},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			m := newModel(context.Background(), ratelimit.New())
			m.view = tc.view
			if tc.prep != nil {
				tc.prep(m)
			}
			var out tea.View
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Fatalf("View() panicked in %s: %v", tc.name, r)
					}
				}()
				out = m.View()
			}()
			if strings.TrimSpace(out.Content) == "" {
				t.Fatalf("View() rendered empty content for %s", tc.name)
			}
			if !out.AltScreen {
				t.Errorf("View() must declare AltScreen")
			}
		})
	}
}

func TestSubmitWatchAddInheritsSavedSettings(t *testing.T) {
	xdg := t.TempDir()
	if err := writeTUIConfigFile(t, xdg, `{
		"output_dir": "/from/settings",
		"concurrency": "9",
		"quality": "720"
	}`); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PROVENANCE_SESSION_DIR", t.TempDir())
	t.Setenv("PROVENANCE_WATCH_FILE", t.TempDir()+"/watch.json")
	t.Setenv("PROVENANCE_HISTORY_FILE", t.TempDir()+"/history.json")
	t.Setenv("XDG_CONFIG_HOME", xdg)

	m := newModel(context.Background(), ratelimit.New())
	m.watchAddForm = &watchAddForm{}
	m.watchAddForm.name.SetValue("artist-a")
	m.watchAddForm.url.SetValue("https://reddit.com/r/golang")

	next, _ := m.submitWatchAdd()
	mm := next.(*model)
	if mm.err != "" {
		t.Fatalf("submitWatchAdd: %v", mm.err)
	}
	subs, err := watch.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(subs) != 1 || subs[0].Name != "artist-a" {
		t.Fatalf("subscriptions = %+v", subs)
	}
	got := subs[0].Options
	if got.OutputDir != "/from/settings" || got.Quality != "720" || got.Concurrency != 9 {
		t.Fatalf("watch options = %+v, want the saved TUI settings", got)
	}
}

func TestSubmitWatchAddRejectsBadInput(t *testing.T) {
	t.Setenv("PROVENANCE_SESSION_DIR", t.TempDir())
	t.Setenv("PROVENANCE_WATCH_FILE", t.TempDir()+"/watch.json")
	t.Setenv("PROVENANCE_HISTORY_FILE", t.TempDir()+"/history.json")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	m := newModel(context.Background(), ratelimit.New())
	m.watchAddForm = &watchAddForm{}
	next, _ := m.submitWatchAdd()
	if mm := next.(*model); mm.err == "" {
		t.Fatal("an empty name must be refused")
	}

	m.watchAddForm.name.SetValue("x")
	next, _ = m.submitWatchAdd()
	if mm := next.(*model); mm.err == "" {
		t.Fatal("a non-URL must be refused")
	}
}
