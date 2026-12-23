package main

import (
	"os"
	"testing"
)

func TestIsLoopbackListen(t *testing.T) {
	cases := []struct {
		listen string
		want   bool
	}{
		{"127.0.0.1:8791", true},
		{"127.0.0.2:8791", true},
		{"localhost:8791", true},
		{"LOCALHOST.:8791", true},
		{"[::1]:8791", true},
		{"0.0.0.0:8791", false},
		{":8791", false},
		{"[::]:8791", false},
		{"192.168.1.10:8791", false},
		{"example.com:8791", false},
		{"localhost", false},
	}
	for _, tc := range cases {
		if got := isLoopbackListen(tc.listen); got != tc.want {
			t.Errorf("isLoopbackListen(%q) = %v, want %v", tc.listen, got, tc.want)
		}
	}
}

func TestResolveWebAuth(t *testing.T) {
	oldFlag := flagWebToken
	t.Cleanup(func() { flagWebToken = oldFlag })
	flagWebToken = ""
	t.Setenv(webAuthEnv, "")

	t.Run("loopback needs no token", func(t *testing.T) {
		cfgDir := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", cfgDir)
		auth, err := resolveWebAuth("auto", true)
		if err != nil {
			t.Fatal(err)
		}
		if !auth.trustLocal || auth.token != "" || auth.source != "loopback" {
			t.Fatalf("auth = %+v", auth)
		}
		if _, err := os.Stat(cfgDir + "/tansu/" + webTokenFile); !os.IsNotExist(err) {
			t.Fatalf("loopback mode created a token file: %v", err)
		}
	})

	t.Run("non-loopback generates and persists token", func(t *testing.T) {
		cfgDir := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", cfgDir)
		auth, err := resolveWebAuth("auto", false)
		if err != nil {
			t.Fatal(err)
		}
		if auth.trustLocal || len(auth.token) != 64 || auth.source != "generated" {
			t.Fatalf("auth = %+v", auth)
		}
		path := cfgDir + "/tansu/" + webTokenFile
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != auth.token+"\n" {
			t.Fatalf("persisted token = %q want %q", data, auth.token)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("token file mode = %o want 600", perm)
		}
		again, err := resolveWebAuth("auto", false)
		if err != nil {
			t.Fatal(err)
		}
		if again.token != auth.token || again.source != "persisted" {
			t.Fatalf("again = %+v want persisted token", again)
		}
	})

	t.Run("explicit env token wins on loopback", func(t *testing.T) {
		t.Setenv(webAuthEnv, "env-token")
		auth, err := resolveWebAuth("local", true)
		if err != nil {
			t.Fatal(err)
		}
		if auth.trustLocal || auth.token != "env-token" || auth.source != "env" {
			t.Fatalf("auth = %+v", auth)
		}
	})

	t.Run("explicit flag token wins", func(t *testing.T) {
		flagWebToken = "flag-token"
		t.Cleanup(func() { flagWebToken = "" })
		auth, err := resolveWebAuth("local", true)
		if err != nil {
			t.Fatal(err)
		}
		if auth.trustLocal || auth.token != "flag-token" || auth.source != "flag" {
			t.Fatalf("auth = %+v", auth)
		}
	})

	t.Run("local mode trusts non-loopback listen for port mapping", func(t *testing.T) {
		auth, err := resolveWebAuth("local", false)
		if err != nil {
			t.Fatal(err)
		}
		if !auth.trustLocal || auth.token != "" || auth.source != "local" {
			t.Fatalf("auth = %+v", auth)
		}
	})

	t.Run("token mode forces token on loopback", func(t *testing.T) {
		cfgDir := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", cfgDir)
		auth, err := resolveWebAuth("token", true)
		if err != nil {
			t.Fatal(err)
		}
		if auth.trustLocal || len(auth.token) != 64 || auth.source != "generated" {
			t.Fatalf("auth = %+v", auth)
		}
	})

	t.Run("invalid mode rejected", func(t *testing.T) {
		if _, err := resolveWebAuth("bogus", true); err == nil {
			t.Fatal("invalid mode accepted")
		}
	})
}
