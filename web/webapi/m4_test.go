package webapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/sk3y04/provenance-engine/internal/collection"
	"github.com/sk3y04/provenance-engine/internal/config"
	"github.com/sk3y04/provenance-engine/internal/manifest"
	"github.com/sk3y04/provenance-engine/internal/torrentqueue"
)

// syntheticMagnet is a valid v1 magnet with a fixed 40-hex infohash. Admit
// parses it offline, so queue CRUD needs no network.
const syntheticMagnet = "magnet:?xt=urn:btih:abababababababababababababababababababab"

// ---------------------------------------------------------------------------
// Torrent queue
// ---------------------------------------------------------------------------

func TestTorrentQueueCRUD(t *testing.T) {
	s, _, _ := newLibTestServer(t)

	// add, explicitly paused, with a vault import target.
	w := post(s, "/v1/torrents/queue", `{"source":"`+syntheticMagnet+`","selection":["payload.bin"],"paused":true,"importTarget":{"kind":"vault"}}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("add: got %d body=%s", w.Code, w.Body.String())
	}
	added := decode[torrentEntryDTO](t, w)
	if added.Desired != "paused" {
		t.Errorf("new entry desired = %q, want paused", added.Desired)
	}
	if added.ImportTarget == nil || added.ImportTarget.Kind != "vault" {
		t.Errorf("import target = %+v", added.ImportTarget)
	}
	id := added.ID

	// list shows it.
	w = get(s, "/v1/torrents/queue")
	q := decode[torrentQueueDTO](t, w)
	if len(q.Entries) != 1 || q.Entries[0].ID != id {
		t.Fatalf("queue = %+v", q.Entries)
	}

	// start → desired active.
	w = post(s, "/v1/torrents/queue/"+id+"/start", "")
	if w.Code != http.StatusOK {
		t.Fatalf("start: got %d", w.Code)
	}
	if d := decode[torrentEntryDTO](t, w); d.Desired != "active" {
		t.Errorf("after start desired = %q", d.Desired)
	}
	// pause → desired paused.
	w = post(s, "/v1/torrents/queue/"+id+"/pause", "")
	if d := decode[torrentEntryDTO](t, w); d.Desired != "paused" {
		t.Errorf("after pause desired = %q", d.Desired)
	}
	// cancel → terminal.
	w = post(s, "/v1/torrents/queue/"+id+"/cancel", "")
	if d := decode[torrentEntryDTO](t, w); d.Desired != "cancelled" || d.Phase != "cancelled" {
		t.Errorf("after cancel = %+v", d)
	}
	// retry reopens it.
	w = post(s, "/v1/torrents/queue/"+id+"/retry", "")
	if w.Code != http.StatusOK {
		t.Fatalf("retry: got %d body=%s", w.Code, w.Body.String())
	}

	// import-target PUT.
	w = put(s, "/v1/torrents/queue/"+id+"/import-target", `{"kind":"vault","target":"torrents"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("import-target: got %d", w.Code)
	}
	if it := decode[torrentEntryDTO](t, w); it.ImportTarget == nil || it.ImportTarget.Target != "torrents" {
		t.Errorf("import target after PUT = %+v", it.ImportTarget)
	}

	// unknown id → 404.
	w = post(s, "/v1/torrents/queue/nope/start", "")
	if w.Code != http.StatusNotFound {
		t.Errorf("start unknown: got %d want 404", w.Code)
	}
	// missing selection → 400.
	w = post(s, "/v1/torrents/queue", `{"source":"`+syntheticMagnet+`"}`)
	if w.Code != http.StatusBadRequest {
		t.Errorf("add without selection: got %d want 400", w.Code)
	}
}

// scriptedTransfer commits a minimal capture so the runner can complete an entry
// and hand the capture to the vault without any network.
type scriptedTransfer struct {
	err error
}

func (f *scriptedTransfer) Run(_ context.Context, req torrentqueue.Request) (torrentqueue.Outcome, error) {
	if f.err != nil {
		return torrentqueue.Outcome{}, f.err
	}
	// The workspace reference is relative to the job root and must live under
	// .provenance/torrent/jobs, with its base matching the job id.
	wsRel := filepath.ToSlash(filepath.Join(".provenance", "torrent", "jobs", "bt-fixture"))
	ws := filepath.Join(req.Root, filepath.FromSlash(wsRel))
	if err := os.MkdirAll(ws, 0o755); err != nil {
		return torrentqueue.Outcome{}, err
	}
	if err := os.WriteFile(filepath.Join(ws, "payload.bin"), []byte("fixture-bytes"), 0o644); err != nil {
		return torrentqueue.Outcome{}, err
	}
	item := manifest.Item{URL: "fixture://payload", Filename: "payload.bin", Title: "payload", Kind: "other", Source: "generic", ID: "fx"}
	runPath, _, err := collection.RecordCaptures(ws, "fixture://payload", "generic", config.Config{}, "torrent-sess", map[string]manifest.Item{"fixture://payload": item})
	if err != nil {
		return torrentqueue.Outcome{}, err
	}
	rel, rerr := filepath.Rel(ws, runPath)
	if rerr != nil {
		return torrentqueue.Outcome{}, rerr
	}
	return torrentqueue.Outcome{
		JobID:        "bt-fixture",
		Workspace:    wsRel,
		CaptureKey:   "fixture-key",
		ManifestPath: filepath.ToSlash(rel),
	}, nil
}

func (f *scriptedTransfer) Adopt(_, _ string, _ []string) (torrentqueue.CaptureRef, bool) {
	return torrentqueue.CaptureRef{}, false
}

func TestTorrentScriptedRunCompletesAndImports(t *testing.T) {
	s, _, vaultRoot := newLibTestServer(t)

	w := post(s, "/v1/torrents/queue", `{"source":"`+syntheticMagnet+`","selection":["payload.bin"],"importTarget":{"kind":"vault"}}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("add: got %d", w.Code)
	}
	id := decode[torrentEntryDTO](t, w).ID
	if w := post(s, "/v1/torrents/queue/"+id+"/start", ""); w.Code != http.StatusOK {
		t.Fatalf("start: got %d", w.Code)
	}

	// Run the queue with the scripted transfer (no network).
	runner := torrentqueue.NewRunner(s.torrentStore, &scriptedTransfer{}, torrentqueue.Options{MaxActive: 1, PollInterval: 5 * time.Millisecond})
	sum, err := runner.Run(context.Background())
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if sum.Completed != 1 {
		t.Fatalf("summary = %+v, want 1 completed", sum)
	}

	// The entry completed and the capture was handed to the vault.
	w = get(s, "/v1/torrents/queue")
	q := decode[torrentQueueDTO](t, w)
	if len(q.Entries) != 1 || q.Entries[0].Phase != "completed" {
		t.Fatalf("entry = %+v", q.Entries)
	}
	// A revision landed in the vault (import-to-vault handoff).
	waitFor(t, 10*time.Second, func() bool {
		revs, rerr := catalogListRevisions(vaultRoot)
		return rerr == nil && len(revs) >= 1
	})
	revs, _ := catalogListRevisions(vaultRoot)
	if len(revs) == 0 {
		t.Errorf("no revision after import handoff")
	}
}

// writeTestTorrent builds a real single-file .torrent so inspect runs offline.
func writeTestTorrent(t *testing.T, dir, name string, content []byte) string {
	t.Helper()
	fileDir := filepath.Join(dir, name)
	if err := os.MkdirAll(fileDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fileDir, "payload.bin"), content, 0o644); err != nil {
		t.Fatal(err)
	}
	info := metainfo.Info{PieceLength: 16 << 10, Name: name}
	if err := info.BuildFromFilePath(fileDir); err != nil {
		t.Fatal(err)
	}
	mi := &metainfo.MetaInfo{InfoBytes: bencode.MustMarshal(info)}
	data, err := bencode.Marshal(mi)
	if err != nil {
		t.Fatal(err)
	}
	torrentPath := filepath.Join(dir, name+".torrent")
	if err := os.WriteFile(torrentPath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return torrentPath
}

func TestTorrentInspect(t *testing.T) {
	s, _, _ := newLibTestServer(t)
	dir := t.TempDir()
	torrentPath := writeTestTorrent(t, dir, "fixture", []byte("hello torrent payload"))

	w := post(s, "/v1/torrents/inspect?source="+torrentPath, "")
	if w.Code != http.StatusOK {
		t.Fatalf("inspect: got %d body=%s", w.Code, w.Body.String())
	}
	info := decode[torrentInspectDTO](t, w)
	if info.InfoHash == "" || info.Name != "fixture" || len(info.Files) != 1 {
		t.Errorf("inspect = %+v", info)
	}
	if !strings.HasSuffix(info.Files[0].Path, "payload.bin") || info.Files[0].Bytes != int64(len("hello torrent payload")) {
		t.Errorf("files = %+v", info.Files)
	}

	// missing source → 400.
	w = post(s, "/v1/torrents/inspect", `{"magnet":""}`)
	if w.Code != http.StatusBadRequest {
		t.Errorf("inspect missing source: got %d want 400", w.Code)
	}
}

// ---------------------------------------------------------------------------
// Soulseek
// ---------------------------------------------------------------------------

// fakeSlskd stands in for slskd. mode selects the health outcome.
func fakeSlskd(t *testing.T, mode string, searchDelay time.Duration) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v0/application/version", func(w http.ResponseWriter, _ *http.Request) {
		if mode == "auth" {
			_, _ = w.Write([]byte(`"not-a-version"`))
			return
		}
		_, _ = w.Write([]byte(`"0.27.0"`))
	})
	mux.HandleFunc("/api/v0/server", func(w http.ResponseWriter, _ *http.Request) {
		if mode == "disconnected" {
			_, _ = w.Write([]byte(`{"state":"Disconnected","isConnected":false,"isLoggedIn":false}`))
			return
		}
		_, _ = w.Write([]byte(`{"state":"Connected","isConnected":true,"isLoggedIn":true}`))
	})
	mux.HandleFunc("/api/v0/searches", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && searchDelay > 0 {
			time.Sleep(searchDelay)
		}
		_, _ = w.Write([]byte(`{"id":"search-1","searchText":"q","state":"Completed","isComplete":true,"fileCount":0,"responseCount":0}`))
	})
	mux.HandleFunc("/api/v0/searches/", func(w http.ResponseWriter, _ *http.Request) {
		if searchDelay > 0 {
			time.Sleep(searchDelay)
		}
		_, _ = w.Write([]byte(`{"id":"search-1","searchText":"q","state":"Completed","isComplete":true,"fileCount":0,"responseCount":0,"responses":[]}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func putSoulseekSettings(t *testing.T, s *Server, baseURL string) {
	t.Helper()
	body := `{"apiKey":"***","baseUrl":"` + baseURL + `","enabled":true}`
	if w := put(s, "/v1/soulseek/settings", body); w.Code != http.StatusOK {
		t.Fatalf("put settings: got %d body=%s", w.Code, w.Body.String())
	}
}

func TestSoulseekHealthStates(t *testing.T) {
	s, _, _ := newLibTestServer(t)

	cases := []struct {
		mode string
		want string
	}{
		{"healthy", "reachable"},
		{"disconnected", "disconnected"},
		{"auth", "auth_error"},
	}
	for _, tc := range cases {
		fake := fakeSlskd(t, tc.mode, 0)
		putSoulseekSettings(t, s, fake.URL)
		w := get(s, "/v1/soulseek/health")
		if w.Code != http.StatusOK {
			t.Fatalf("%s: health got %d", tc.mode, w.Code)
		}
		h := decode[soulseekHealthDTO](t, w)
		if h.State != tc.want {
			t.Errorf("%s: state = %q, want %q", tc.mode, h.State, tc.want)
		}
	}

	// unreachable: point at a closed port.
	closed := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	closedURL := closed.URL
	closed.Close()
	putSoulseekSettings(t, s, closedURL)
	w := get(s, "/v1/soulseek/health")
	h := decode[soulseekHealthDTO](t, w)
	if h.State != "unreachable" {
		t.Errorf("unreachable: state = %q", h.State)
	}
}

func TestSoulseekSettingsKeyRedaction(t *testing.T) {
	s, _, _ := newLibTestServer(t)

	// PUT a key; the response reports it configured but never echoes it.
	w := put(s, "/v1/soulseek/settings", `{"baseUrl":"http://127.0.0.1:5030","enabled":true,"apiKey":"***"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("put: got %d body=%s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if !strings.Contains(body, `"apiKeyConfigured":true`) {
		t.Errorf("settings = %s", body)
	}
	if strings.Contains(body, "supersecret") {
		t.Errorf("PUT response leaked the key: %s", body)
	}
	// GET also never echoes the key.
	g := get(s, "/v1/soulseek/settings")
	got := decode[soulseekSettingsDTO](t, g)
	if !got.APIKeyConfigured || strings.Contains(g.Body.String(), "supersecret") {
		t.Errorf("GET settings leaked or missed the key: %s", g.Body.String())
	}
	// A null/absent apiKey keeps the stored key (still configured).
	p := put(s, "/v1/soulseek/settings", `{"baseUrl":"http://127.0.0.1:5030","enabled":true}`)
	pd := decode[soulseekSettingsDTO](t, p)
	if !pd.APIKeyConfigured {
		t.Errorf("apiKey omitted should keep the stored key: %+v", pd)
	}
}

func TestSoulseekSearchCoalescing(t *testing.T) {
	s, _, _ := newLibTestServer(t)
	fake := fakeSlskd(t, "healthy", 150*time.Millisecond)
	putSoulseekSettings(t, s, fake.URL)

	// Fire several identical queries concurrently; they must coalesce into one
	// slskd search, so at least one response is flagged coalesced.
	var mu sync.Mutex
	coalesced := 0
	done := make(chan struct{}, 4)
	for i := 0; i < 4; i++ {
		go func() {
			w := post(s, "/v1/soulseek/search", `{"query":"some track"}`)
			if w.Code == http.StatusOK {
				r := decode[soulseekSearchResultsDTO](t, w)
				mu.Lock()
				if r.Coalesced {
					coalesced++
				}
				mu.Unlock()
			}
			done <- struct{}{}
		}()
	}
	for i := 0; i < 4; i++ {
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("search requests timed out")
		}
	}
	if coalesced == 0 {
		t.Errorf("no query was coalesced; single-flight did not engage")
	}
}

// put issues an authenticated PUT with a JSON body.
func put(s *Server, path, body string) *httptest.ResponseRecorder {
	var r *http.Request
	if body == "" {
		r = httptest.NewRequest(http.MethodPut, path, nil)
	} else {
		r = httptest.NewRequest(http.MethodPut, path, strings.NewReader(body))
	}
	r.Header.Set("Authorization", "Bearer test-token")
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.Router().ServeHTTP(w, r)
	return w
}
