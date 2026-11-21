package engine

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

const torrentFixture = "../internal/transfer/bittorrent/testdata/hybrid-torrenttools.torrent"

// TestInspectTorrentReadsALocalMetainfoFile proves the facade parses a .torrent
// without any network work: the file layout, the total size and the sanitised
// source all come back, and no client is built (a local file needs none).
func TestInspectTorrentReadsALocalMetainfoFile(t *testing.T) {
	abs, err := filepath.Abs(torrentFixture)
	if err != nil {
		t.Fatalf("abs: %v", err)
	}

	info, err := InspectTorrent(context.Background(), abs, TorrentInspectOptions{})
	if err != nil {
		t.Fatalf("InspectTorrent: %v", err)
	}
	if info.Name == "" {
		t.Error("name is empty")
	}
	if info.InfoHash == "" {
		t.Error("infohash is empty")
	}
	if len(info.Files) == 0 {
		t.Fatal("no files reported")
	}
	var sum int64
	for _, file := range info.Files {
		if file.Path == "" {
			t.Error("a file has an empty path")
		}
		if file.SizeBytes <= 0 {
			t.Errorf("file %q has size %d", file.Path, file.SizeBytes)
		}
		sum += file.SizeBytes
	}
	if info.TotalBytes != sum {
		t.Errorf("total = %d, want the file sum %d", info.TotalBytes, sum)
	}
	// The source is the sanitised reference, never the caller's raw path.
	if info.Source == abs {
		t.Errorf("source echoed the caller's path: %q", info.Source)
	}
}

// TestInspectTorrentRejectsNonTorrentSources proves the source validator runs
// before any network work: neither a bare URL nor an empty string can reach the
// client.
func TestInspectTorrentRejectsNonTorrentSources(t *testing.T) {
	for _, source := range []string{"", "   ", "https://example.com/a.mp4", "ftp://x/y.torrent", "magnet:?xt=urn:sha1:abc"} {
		if _, err := InspectTorrent(context.Background(), source, TorrentInspectOptions{}); !errors.Is(err, ErrTorrentSource) {
			t.Errorf("source %q: err = %v, want ErrTorrentSource", source, err)
		}
	}
}

// TestInspectTorrentRejectsUnknownDiscovery proves an unknown profile is a
// configuration error, never a silent fallback to public discovery.
func TestInspectTorrentRejectsUnknownDiscovery(t *testing.T) {
	if _, err := InspectTorrent(context.Background(), torrentFixture, TorrentInspectOptions{Discovery: "lan"}); !errors.Is(err, ErrTorrentDiscovery) {
		t.Fatalf("err = %v, want ErrTorrentDiscovery", err)
	}
}

// TestInspectTorrentValidatesPeers proves the explicit peer list is bounded and
// shape-checked. A private swarm needs a few host:port addresses, not a blob.
func TestInspectTorrentValidatesPeers(t *testing.T) {
	cases := map[string][]string{
		"missing port":   {"10.0.0.1"},
		"empty host":     {":6881"},
		"not an address": {"not a peer"},
	}
	for name, peers := range cases {
		if _, err := InspectTorrent(context.Background(), torrentFixture, TorrentInspectOptions{Peers: peers}); !errors.Is(err, ErrTorrentPeers) {
			t.Errorf("%s: err = %v, want ErrTorrentPeers", name, err)
		}
	}

	tooMany := make([]string, maxTorrentPeers+1)
	for i := range tooMany {
		tooMany[i] = "127.0.0.1:6881"
	}
	if _, err := InspectTorrent(context.Background(), torrentFixture, TorrentInspectOptions{Peers: tooMany}); !errors.Is(err, ErrTorrentPeers) {
		t.Errorf("over-long peer list: err = %v, want ErrTorrentPeers", err)
	}

	// A valid list is accepted with the direct profile; the fixture is parsed in
	// memory, so no connection is attempted and no client is built.
	if _, err := InspectTorrent(context.Background(), torrentFixture, TorrentInspectOptions{
		Discovery: TorrentDiscoveryDirect,
		Peers:     []string{"127.0.0.1:6881"},
		Timeout:   time.Second,
	}); err != nil {
		t.Errorf("valid peer list rejected: %v", err)
	}
}

// TestInspectTorrentClampsTheTimeout proves a caller cannot ask for an unbounded
// metadata wait: the clamp is applied before the internal package sees it.
func TestInspectTorrentClampsTheTimeout(t *testing.T) {
	cfg, err := inspectConfig(TorrentInspectOptions{Timeout: time.Hour})
	if err != nil {
		t.Fatalf("inspectConfig: %v", err)
	}
	if cfg.MetadataTimeout != maxTorrentInspectTimeout {
		t.Errorf("timeout = %s, want the %s cap", cfg.MetadataTimeout, maxTorrentInspectTimeout)
	}

	cfg, err = inspectConfig(TorrentInspectOptions{})
	if err != nil {
		t.Fatalf("inspectConfig: %v", err)
	}
	if cfg.MetadataTimeout != defaultTorrentInspectTimeout {
		t.Errorf("default timeout = %s, want %s", cfg.MetadataTimeout, defaultTorrentInspectTimeout)
	}
}

// TestFetchTorrentValidatesBeforeTouchingTheSwarm proves every rejection the
// facade owns happens before the client is opened: a relative staging root, an
// empty selection, an unsafe path and an unknown profile all fail closed.
func TestFetchTorrentValidatesBeforeTouchingTheSwarm(t *testing.T) {
	source := "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567"
	abs := t.TempDir()

	if _, err := FetchTorrent(context.Background(), "relative/dir", source, TorrentFetchOptions{Selection: []string{"a.bin"}}); !errors.Is(err, ErrTorrentStaging) {
		t.Errorf("relative staging: err = %v, want ErrTorrentStaging", err)
	}
	if _, err := FetchTorrent(context.Background(), abs, source, TorrentFetchOptions{}); !errors.Is(err, ErrTorrentSelection) {
		t.Errorf("empty selection: err = %v, want ErrTorrentSelection", err)
	}
	for _, bad := range []string{"/absolute.bin", "../escape.bin", "a//b.bin", "trailing/", "back\\slash.bin"} {
		if _, err := FetchTorrent(context.Background(), abs, source, TorrentFetchOptions{Selection: []string{bad}}); !errors.Is(err, ErrTorrentSelection) {
			t.Errorf("selection %q: err = %v, want ErrTorrentSelection", bad, err)
		}
	}
	if _, err := FetchTorrent(context.Background(), abs, source, TorrentFetchOptions{
		Selection: []string{"a.bin"},
		Discovery: "lan",
	}); !errors.Is(err, ErrTorrentDiscovery) {
		t.Errorf("unknown discovery: err = %v, want ErrTorrentDiscovery", err)
	}
	if _, err := FetchTorrent(context.Background(), abs, "https://example.com/x", TorrentFetchOptions{Selection: []string{"a.bin"}}); !errors.Is(err, ErrTorrentSource) {
		t.Errorf("bad source: err = %v, want ErrTorrentSource", err)
	}
}

// TestNormalizeTorrentSelectionDedupesAndPreservesOrder pins the selection rules:
// duplicates collapse, order is kept, and the result is what the caller passed.
func TestNormalizeTorrentSelectionDedupesAndPreservesOrder(t *testing.T) {
	got, err := normalizeTorrentSelection([]string{"b/2.bin", " a/1.bin ", "b/2.bin", "c/3.bin"})
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	want := []string{"b/2.bin", "a/1.bin", "c/3.bin"}
	if len(got) != len(want) {
		t.Fatalf("selection = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("selection = %v, want %v", got, want)
		}
	}
}

// TestNormalizeFetchTimeout pins the fetch's own bounds: a zero value is bounded
// by the default (the client treats zero as no deadline), a long one is clamped,
// and a negative one is refused rather than silently defaulted.
func TestNormalizeFetchTimeout(t *testing.T) {
	cases := []struct {
		in      time.Duration
		want    time.Duration
		wantErr bool
	}{
		{0, defaultTorrentFetchTimeout, false},
		{15 * time.Minute, 15 * time.Minute, false},
		{3 * time.Hour, maxTorrentFetchTimeout, false},
		{-time.Second, 0, true},
	}
	for _, tc := range cases {
		got, err := normalizeFetchTimeout(tc.in)
		if tc.wantErr {
			if !errors.Is(err, ErrTorrentFetchOptions) {
				t.Errorf("%s: err = %v, want ErrTorrentFetchOptions", tc.in, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("%s: got %s, want %s", tc.in, got, tc.want)
		}
	}
	if defaultTorrentFetchTimeout > maxTorrentFetchTimeout {
		t.Fatal("default exceeds the cap")
	}
}
