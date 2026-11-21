package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// TestSoulseekProfileMustBeAnOriginWithAKey pins the profile rules: a bare
// host:port is refused rather than guessed at, and a key is required.
func TestSoulseekProfileMustBeAnOriginWithAKey(t *testing.T) {
	cases := []struct {
		name    string
		profile SoulseekProfile
	}{
		{"empty", SoulseekProfile{APIKey: "k"}},
		{"no scheme", SoulseekProfile{BaseURL: "127.0.0.1:5030", APIKey: "k"}},
		{"wrong scheme", SoulseekProfile{BaseURL: "ftp://127.0.0.1:5030", APIKey: "k"}},
		{"no host", SoulseekProfile{BaseURL: "http://", APIKey: "k"}},
		{"no key", SoulseekProfile{BaseURL: "http://127.0.0.1:5030"}},
	}
	for _, tc := range cases {
		if _, err := CheckSoulseek(context.Background(), tc.profile); !errors.Is(err, ErrSoulseekProfile) {
			t.Errorf("%s: err = %v, want ErrSoulseekProfile", tc.name, err)
		}
	}
}

// TestSoulseekQueryBounds covers the search vocabulary, all before any request.
func TestSoulseekQueryBounds(t *testing.T) {
	profile := SoulseekProfile{BaseURL: "http://127.0.0.1:5030", APIKey: "k"}
	cases := []struct {
		name  string
		query SoulseekQuery
	}{
		{"empty", SoulseekQuery{}},
		{"whitespace", SoulseekQuery{Text: "   "}},
		{"too long", SoulseekQuery{Text: strings.Repeat("a", MaxSoulseekQueryLen+1)}},
		{"timeout too small", SoulseekQuery{Text: "x", TimeoutMS: MinSoulseekTimeoutMS - 1}},
		{"timeout too big", SoulseekQuery{Text: "x", TimeoutMS: MaxSoulseekTimeoutMS + 1}},
		{"negative wall clock", SoulseekQuery{Text: "x", WallClock: -time.Second}},
		{"wall clock too long", SoulseekQuery{Text: "x", WallClock: 3 * time.Minute}},
		{"negative speed", SoulseekQuery{Text: "x", MinPeerSpeed: -1}},
		{"too many results", SoulseekQuery{Text: "x", MaxResults: MaxSoulseekResults + 1}},
		{"too many ignores", SoulseekQuery{Text: "x", IgnorePeers: make([]string, MaxSoulseekIgnore+1)}},
		{"long peer name", SoulseekQuery{Text: "x", IgnorePeers: []string{strings.Repeat("p", 65)}}},
	}
	for _, tc := range cases {
		if _, err := SoulseekSearch(context.Background(), profile, tc.query); !errors.Is(err, ErrSoulseekQuery) {
			t.Errorf("%s: err = %v, want ErrSoulseekQuery", tc.name, err)
		}
	}
}

// TestCheckSoulseekReportsAnUnreachableInstanceAsAState proves the health probe
// never turns a stopped slskd into an error: the caller still has to render what
// it knows locally. Port 1 is closed on every normal host.
func TestCheckSoulseekReportsAnUnreachableInstanceAsAState(t *testing.T) {
	profile := SoulseekProfile{BaseURL: "http://127.0.0.1:1", APIKey: "k"}
	status, err := CheckSoulseek(context.Background(), profile)
	if err != nil {
		t.Fatalf("CheckSoulseek: %v", err)
	}
	if status.State == "" {
		t.Fatal("state is empty")
	}
	if status.State == "HEALTHY" {
		t.Fatalf("state = HEALTHY against a closed port")
	}
	if status.LiveActionsAllowed {
		t.Fatal("live actions must be refused when slskd does not answer")
	}
}
