package downloader

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// The forwarding proxy never follows redirects itself, so the client under
// test owns its redirect policy.
func newForwardingProxy(t *testing.T, targets map[string]string) (*httptest.Server, *atomic.Int32, *atomic.Value) {
	t.Helper()
	var hits atomic.Int32
	var lastURL atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		lastURL.Store(r.URL.String())
		target, ok := targets[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		outReq, err := http.NewRequestWithContext(r.Context(), r.Method, target, r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		outReq.Header = r.Header.Clone()
		resp, err := (&http.Client{
			Transport:     &http.Transport{Proxy: nil},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}).Do(outReq)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		for k, vv := range resp.Header {
			w.Header()[k] = vv
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}))
	t.Cleanup(srv.Close)
	return srv, &hits, &lastURL
}

func TestUseProxyRejectsInvalidURLs(t *testing.T) {
	c := New()
	for _, bad := range []string{"", "/relative/path", "http://", "not a proxy"} {
		if err := c.UseProxy(bad); err == nil {
			t.Errorf("UseProxy(%q) succeeded, want an error", bad)
		}
		if c.allowPrivate {
			t.Fatalf("UseProxy(%q) lifted the guards despite failing", bad)
		}
	}
}

func TestUseProxyRoutesAndLiftsGuards(t *testing.T) {
	// The final hop is private and only reachable through a redirect, so the
	// test proves both routing and the redirect guard lift in one flow.
	finalBody := "final-payload"
	var finalHits atomic.Int32
	final := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		finalHits.Add(1)
		_, _ = io.WriteString(w, finalBody)
	}))
	defer final.Close()

	startSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, final.URL+"/moved.bin", http.StatusFound)
	}))
	defer startSrv.Close()
	proxySrv, proxyHits, lastProxyURL := newForwardingProxy(t, map[string]string{
		"/a.bin":     startSrv.URL + "/a.bin",
		"/moved.bin": final.URL + "/moved.bin",
	})

	dest := filepath.Join(t.TempDir(), "moved.bin")

	plain := New()
	plain.Progress = nopProgress{}
	if err := plain.Download(context.Background(), startSrv.URL+"/a.bin", dest, ""); err == nil || !strings.Contains(err.Error(), "private network") {
		t.Fatalf("default client: err = %v, want a private-network refusal", err)
	}

	c := New()
	c.Progress = nopProgress{}
	if err := c.UseProxy(proxySrv.URL); err != nil {
		t.Fatalf("UseProxy: %v", err)
	}
	if err := c.Download(context.Background(), startSrv.URL+"/a.bin", dest, ""); err != nil {
		t.Fatalf("proxied download: %v", err)
	}
	raw, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(raw) != finalBody {
		t.Fatalf("content = %q, want %q", raw, finalBody)
	}
	if finalHits.Load() != 1 {
		t.Fatalf("final target hits = %d, want 1", finalHits.Load())
	}
	if proxyHits.Load() != 2 {
		t.Fatalf("proxy hits = %d, want 2 (start + redirect hop)", proxyHits.Load())
	}
	gotProxyURL, _ := lastProxyURL.Load().(string)
	if !strings.HasPrefix(gotProxyURL, "http://127.0.0.1:") {
		t.Fatalf("proxy saw %q, want an absolute-form URL", gotProxyURL)
	}
}
