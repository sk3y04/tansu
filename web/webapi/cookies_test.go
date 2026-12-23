package webapi

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func authedMultipartRequest(t *testing.T, target, fileName, content string, fields map[string]string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	if fileName != "" {
		fw, err := mw.CreateFormFile("file", fileName)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	} else if content != "" {
		if err := mw.WriteField("content", content); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, target, &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	r.Header.Set("Authorization", "Bearer test-token")
	return r
}

func authedPost(s *Server, target, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, target, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer test-token")
	return do(s, r)
}

func TestCookieDirectoryImportAndScopedJars(t *testing.T) {
	s, _, _ := newLibTestServer(t)
	dir := filepath.Join(t.TempDir(), "cookies")
	s.cfg.SessionConfig.CookiesFile = dir

	jar := decode[cookieJarDTO](t, get(s, "/v1/cookies"))
	if jar.Total != 0 || len(jar.Jars) != 0 {
		t.Fatalf("empty jar = %+v", jar)
	}

	redditBody := "# Netscape HTTP Cookie File\n.reddit.com\tTRUE\t/\tTRUE\t9999999999\treddit_session\tredsecret\n"
	w := do(s, authedMultipartRequest(t, "/v1/cookies/import", "reddit-cookies.txt", redditBody, nil))
	if w.Code != http.StatusCreated {
		t.Fatalf("import reddit: got %d body=%s", w.Code, w.Body.String())
	}
	jar = decode[cookieJarDTO](t, w)
	if jar.Total != 1 || len(jar.Jars) != 1 {
		t.Fatalf("jar after reddit import = %+v", jar)
	}
	if jar.Jars[0].Name != "reddit-cookies.txt" || jar.Jars[0].Site != "reddit" {
		t.Errorf("reddit jar = %+v", jar.Jars[0])
	}
	if strings.Contains(w.Body.String(), "redsecret") {
		t.Errorf("cookie value leaked in import response: %s", w.Body.String())
	}

	igBody := ".instagram.com\tTRUE\t/\tTRUE\t9999999999\tsessionid\tigsecret\n"
	w = do(s, authedMultipartRequest(t, "/v1/cookies/import", "instagram.txt", igBody, nil))
	if w.Code != http.StatusCreated {
		t.Fatalf("import instagram: got %d body=%s", w.Code, w.Body.String())
	}
	jar = decode[cookieJarDTO](t, w)
	if jar.Total != 2 || len(jar.Jars) != 2 {
		t.Fatalf("jar after instagram import = %+v", jar)
	}

	// Arbitrary filename with explicit site scope is persisted via a header.
	otherBody := ".reddit.com\tTRUE\t/\tFALSE\t0\tother\tv\n"
	w = do(s, authedMultipartRequest(t, "/v1/cookies/import", "my-export.txt", otherBody, map[string]string{"site": "reddit"}))
	if w.Code != http.StatusCreated {
		t.Fatalf("import custom name/site: got %d body=%s", w.Code, w.Body.String())
	}
	written, err := os.ReadFile(filepath.Join(dir, "my-export.txt"))
	if err != nil {
		t.Fatalf("custom jar not written: %v", err)
	}
	if !strings.Contains(string(written), "# tansu-site: reddit") {
		t.Errorf("explicit site header missing: %s", written)
	}
	jar = decode[cookieJarDTO](t, w)
	found := false
	for _, j := range jar.Jars {
		if j.Name == "my-export.txt" && j.Site == "reddit" {
			found = true
		}
	}
	if !found {
		t.Errorf("custom scoped jar missing from response: %+v", jar.Jars)
	}

	// POST multipart to /v1/cookies is accepted as an alias.
	w = do(s, authedMultipartRequest(t, "/v1/cookies", "youtube-cookies.txt", ".youtube.com\tTRUE\t/\tFALSE\t0\tSID\tyt\n", nil))
	if w.Code != http.StatusCreated {
		t.Fatalf("alias import: got %d body=%s", w.Code, w.Body.String())
	}

	// Single-cookie JSON create can target a named jar in directory mode.
	w = authedPost(s, "/v1/cookies", `{"domain":".reddit.com","name":"manual","value":"x","jar":"manual.txt"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("set cookie in jar: got %d body=%s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "manual.txt")); err != nil {
		t.Errorf("named jar not created: %v", err)
	}

	// Remove one cookie from a named jar.
	w = del(s, "/v1/cookies?jar=manual.txt&domain=.reddit.com&name=manual")
	if w.Code != http.StatusOK {
		t.Fatalf("delete cookie in jar: got %d body=%s", w.Code, w.Body.String())
	}

	// Remove a whole jar file.
	w = del(s, "/v1/cookies/jars/reddit-cookies.txt")
	if w.Code != http.StatusOK {
		t.Fatalf("delete jar: got %d body=%s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "reddit-cookies.txt")); !os.IsNotExist(err) {
		t.Errorf("jar file still exists: %v", err)
	}
	w = del(s, "/v1/cookies/jars/reddit-cookies.txt")
	if w.Code != http.StatusNotFound {
		t.Errorf("delete missing jar: got %d want 404", w.Code)
	}
}

func TestCookieImportPasteAndJSON(t *testing.T) {
	s, _, _ := newLibTestServer(t)
	dir := filepath.Join(t.TempDir(), "cookies")
	s.cfg.SessionConfig.CookiesFile = dir

	content := ".reddit.com\tTRUE\t/\tFALSE\t0\treddit_session\tv\n"
	w := do(s, authedMultipartRequest(t, "/v1/cookies/import", "", content,
		map[string]string{"name": "reddit.txt", "site": "reddit"}))
	if w.Code != http.StatusCreated {
		t.Fatalf("paste import: got %d body=%s", w.Code, w.Body.String())
	}
	jar := decode[cookieJarDTO](t, w)
	if jar.Total != 1 || len(jar.Jars) != 1 || jar.Jars[0].Name != "reddit.txt" {
		t.Fatalf("jar = %+v", jar)
	}

	req := httptest.NewRequest(http.MethodPost, "/v1/cookies/import",
		strings.NewReader(`{"name":"custom.txt","content":".instagram.com\tTRUE\t/\tFALSE\t0\tsessionid\tv\n"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer test-token")
	w = do(s, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("json import: got %d body=%s", w.Code, w.Body.String())
	}
	jar = decode[cookieJarDTO](t, w)
	if jar.Total != 2 {
		t.Errorf("jar total = %d, want 2", jar.Total)
	}
}

func TestCookieImportRejectsBadInputs(t *testing.T) {
	s, _, _ := newLibTestServer(t)
	dir := filepath.Join(t.TempDir(), "cookies")
	s.cfg.SessionConfig.CookiesFile = dir

	w := do(s, authedMultipartRequest(t, "/v1/cookies/import", "bad.txt", "not a cookie export", nil))
	if w.Code != http.StatusBadRequest {
		t.Errorf("invalid export: got %d want 400", w.Code)
	}
	w = do(s, authedMultipartRequest(t, "/v1/cookies/import", "x.txt", ".reddit.com\tTRUE\t/\tFALSE\t0\ta\tb\n", map[string]string{"name": "../../evil.txt"}))
	if w.Code != http.StatusBadRequest {
		t.Errorf("path traversal name: got %d want 400", w.Code)
	}
	w = do(s, authedMultipartRequest(t, "/v1/cookies/import", "x.txt", ".reddit.com\tTRUE\t/\tFALSE\t0\ta\tb\n", map[string]string{"site": "bad site/"}))
	if w.Code != http.StatusBadRequest {
		t.Errorf("invalid site: got %d want 400", w.Code)
	}
	// No cookie store configured still fails validation.
	s.cfg.SessionConfig.CookiesFile = ""
	w = do(s, authedMultipartRequest(t, "/v1/cookies/import", "x.txt", ".reddit.com\tTRUE\t/\tFALSE\t0\ta\tb\n", nil))
	if w.Code != http.StatusBadRequest {
		t.Errorf("unconfigured store: got %d want 400", w.Code)
	}
}

func TestCookieResponseDoesNotLeakValues(t *testing.T) {
	s, _, _ := newLibTestServer(t)
	dir := filepath.Join(t.TempDir(), "cookies")
	s.cfg.SessionConfig.CookiesFile = dir
	w := do(s, authedMultipartRequest(t, "/v1/cookies/import", "reddit.txt", ".reddit.com\tTRUE\t/\tFALSE\t0\tsecret\tLEAKME\n", nil))
	if w.Code != http.StatusCreated {
		t.Fatalf("import: got %d", w.Code)
	}
	var decoded map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &decoded); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(w.Body.String(), "LEAKME") {
		t.Fatalf("cookie value leaked: %s", w.Body.String())
	}
}
