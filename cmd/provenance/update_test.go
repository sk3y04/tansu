package main

// update-check unit tests: the release lookup against a local server and the
// version comparison that decides what "up to date" means.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFetchLatestTag(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "application/vnd.github+json" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name":"v9.9.9","name":"release"}`))
	}))
	defer srv.Close()

	tag, err := fetchLatestTag(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("fetchLatestTag: %v", err)
	}
	if tag != "v9.9.9" {
		t.Fatalf("tag = %q, want v9.9.9", tag)
	}
}

func TestFetchLatestTagFailures(t *testing.T) {
	cases := map[string]http.HandlerFunc{
		"status": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		},
		"malformed": func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{not json`))
		},
		"empty tag": func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"tag_name":"  "}`))
		},
	}
	for name, handler := range cases {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(handler)
			defer srv.Close()
			if _, err := fetchLatestTag(context.Background(), srv.URL); err == nil {
				t.Fatal("want an error")
			}
		})
	}
}

func TestFetchLatestTagCancellation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := fetchLatestTag(ctx, srv.URL); err == nil {
		t.Fatal("a cancelled context must fail the lookup")
	}
}

func TestIsNewer(t *testing.T) {
	cases := []struct {
		latest, current string
		want            bool
	}{
		{"0.12.0", "0.11.0", true},
		{"0.11.0", "0.11.0", false},
		{"0.10.0", "0.11.0", false},
		{"1.0.0", "0.99.99", true},
		{"0.11", "0.11.0", false},   // missing segment is zero
		{"0.11.1", "0.11", true},    // numeric, not lexicographic: 10 > 9 must hold too
		{"0.11.10", "0.11.9", true}, // the classic lexicographic trap
		{"0.11.0-rc1", "0.11.0", false},
		{"0.11.0", "0.11.0-rc1", true},
		{"0.11.0-rc2", "0.11.0-rc1", true},
		{"0.11.0-rc1", "0.11.0-rc2", false},
		{"v1.2.0", "1.1.0", true}, // a leading v is trimmed from both sides
		{"garbage", "garbage", false},
		{"", "", false},
	}
	for _, tc := range cases {
		if got := isNewer(tc.latest, tc.current); got != tc.want {
			t.Errorf("isNewer(%q, %q) = %v, want %v", tc.latest, tc.current, got, tc.want)
		}
	}
}
