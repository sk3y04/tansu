package webapi

import (
	"net/http"
	"testing"
	"time"

	"github.com/sk3y04/tansu/internal/app"
)

func TestExtractorCatalogEndpoint(t *testing.T) {
	s := newTestServerWithEngine(t, &fakeEngine{})
	w := get(s, "/api/v1/extractors")
	if w.Code != http.StatusOK {
		t.Fatalf("extractors: got %d body=%s", w.Code, w.Body.String())
	}
	list := decode[app.ExtractorListDTO](t, w)
	if len(list.Extractors) != 5 {
		t.Fatalf("extractors = %d, want 5", len(list.Extractors))
	}
	seen := map[string]bool{}
	for _, ext := range list.Extractors {
		seen[ext.ID] = true
		if ext.Label == "" || ext.URLPlaceholder == "" {
			t.Errorf("extractor %q missing label/placeholder", ext.ID)
		}
	}
	for _, id := range []string{
		app.ExtractorGeneral, app.ExtractorTwitter, app.ExtractorReddit,
		app.ExtractorInstagram, app.ExtractorAlbum,
	} {
		if !seen[id] {
			t.Errorf("missing extractor %q", id)
		}
	}
}

func TestCaptureExtractorValidation(t *testing.T) {
	s := newTestServerWithEngine(t, &fakeEngine{})

	cases := []struct {
		name string
		path string
		body string
	}{
		{
			name: "unknown extractor",
			path: "/v1/jobs",
			body: `{"urls":["https://x.com/user"],"extractor":"nope"}`,
		},
		{
			name: "twitter extractor rejects reddit url",
			path: "/v1/jobs",
			body: `{"urls":["https://www.reddit.com/r/golang"],"extractor":"twitter"}`,
		},
		{
			name: "resolve rejects mismatched extractor",
			path: "/v1/resolve",
			body: `{"url":"https://www.reddit.com/r/golang","extractor":"instagram"}`,
		},
		{
			name: "archive rejects mismatched extractor",
			path: "/v1/archive/url",
			body: `{"url":"https://www.reddit.com/r/golang","extractor":"twitter"}`,
		},
		{
			name: "negative max items",
			path: "/v1/jobs",
			body: `{"urls":["https://x.com/user"],"extractor":"twitter","maxItems":-1}`,
		},
	}
	for _, tc := range cases {
		w := post(s, tc.path, tc.body)
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: got %d want 400 body=%s", tc.name, w.Code, w.Body.String())
		}
	}
}

func TestResolvePassesExtractorOptions(t *testing.T) {
	fe := &fakeEngine{}
	s := newTestServerWithEngine(t, fe)

	w := post(s, "/api/v1/resolve", `{"url":"https://www.reddit.com/r/golang","extractor":"reddit","limit":7,"includePosts":true}`)
	if w.Code != http.StatusOK {
		t.Fatalf("resolve: got %d body=%s", w.Code, w.Body.String())
	}
	fe.mu.Lock()
	defer fe.mu.Unlock()
	if len(fe.resolveRequests) != 1 {
		t.Fatalf("resolve requests = %d, want 1", len(fe.resolveRequests))
	}
	req := fe.resolveRequests[0]
	if req.Limit != 7 || !req.IncludePosts {
		t.Errorf("resolve request = %+v, want limit=7 includePosts=true", req)
	}
}

func TestJobPassesExtractorOptions(t *testing.T) {
	fe := &fakeEngine{}
	s := newTestServerWithEngine(t, fe)

	w := post(s, "/api/v1/jobs", `{"urls":["https://x.com/user"],"extractor":"twitter","maxItems":5,"includePosts":true}`)
	if w.Code != http.StatusAccepted {
		t.Fatalf("create job: got %d body=%s", w.Code, w.Body.String())
	}
	ref := decode[jobRefDTO](t, w)
	waitFor(t, 5*time.Second, func() bool {
		w := get(s, "/v1/jobs/"+ref.JobID)
		if w.Code != http.StatusOK {
			return false
		}
		job := decode[JobDTO](t, w)
		return job.Status == JobCompleted || job.Status == JobFailed
	})

	fe.mu.Lock()
	defer fe.mu.Unlock()
	if len(fe.downloadRequests) != 1 {
		t.Fatalf("download requests = %d, want 1", len(fe.downloadRequests))
	}
	req := fe.downloadRequests[0]
	if req.Limit != 5 || !req.IncludePosts {
		t.Errorf("download request = %+v, want limit=5 includePosts=true", req)
	}
	if req.URL != "https://x.com/user" {
		t.Errorf("download url = %q", req.URL)
	}
}
