package main

import (
	"os"
	"path/filepath"
	"runtime"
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
		tokenPath := filepath.Join(cfgDir, "tansu", webTokenFile)
		if _, err := os.Stat(tokenPath); !os.IsNotExist(err) {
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
		path := filepath.Join(cfgDir, "tansu", webTokenFile)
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
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
			t.Fatalf("token file mode = %o want 600", info.Mode().Perm())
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

func TestResolveDownloadRoots(t *testing.T) {
	roots, err := resolveDownloadRoots(
		[]string{"movies=/mnt/movies"},
		"photos=/mnt/photos,games=/mnt/games",
	)
	if err != nil {
		t.Fatal(err)
	}
	want := make(map[string]string, 3)
	for name, raw := range map[string]string{
		"movies": "/mnt/movies",
		"photos": "/mnt/photos",
		"games":  "/mnt/games",
	} {
		abs, err := filepath.Abs(raw)
		if err != nil {
			t.Fatal(err)
		}
		want[name] = abs
	}
	if len(roots) != len(want) {
		t.Fatalf("roots = %+v", roots)
	}
	for name, dir := range want {
		if roots[name] != dir {
			t.Errorf("root %q = %q, want %q", name, roots[name], dir)
		}
	}

	empty, err := resolveDownloadRoots(nil, "  ")
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty roots = %+v, %v", empty, err)
	}

	for _, tc := range []struct {
		name string
		flag []string
		env  string
	}{
		{"missing equals", []string{"movies"}, ""},
		{"missing path", []string{"movies="}, ""},
		{"missing name", []string{"=/mnt/movies"}, ""},
		{"bad name", []string{"my movies=/mnt/movies"}, ""},
		{"reserved name", []string{"downloads=/mnt/downloads"}, ""},
		{"duplicate flag", []string{"movies=/mnt/a", "movies=/mnt/b"}, ""},
		{"duplicate env", nil, "movies=/mnt/a,movies=/mnt/b"},
	} {
		if _, err := resolveDownloadRoots(tc.flag, tc.env); err == nil {
			t.Errorf("%s: accepted", tc.name)
		}
	}
}

func TestDefaultCookieStorePath(t *testing.T) {
	dataDir := t.TempDir()
	got := defaultCookieStorePath(dataDir)
	want := filepath.Join(dataDir, "cookies")
	if got != want {
		t.Fatalf("cookie store = %q, want %q", got, want)
	}
	if info, err := os.Stat(want); err != nil || !info.IsDir() {
		t.Fatalf("cookie directory not created: %v", err)
	}

	legacyDir := t.TempDir()
	legacy := filepath.Join(legacyDir, "cookies.txt")
	body := ".reddit.com\tTRUE\t/\tFALSE\t0\tsession\tv\n"
	if err := os.WriteFile(legacy, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	got = defaultCookieStorePath(legacyDir)
	wantDir := filepath.Join(legacyDir, "cookies")
	if got != wantDir {
		t.Fatalf("cookie store with legacy = %q, want %q", got, wantDir)
	}
	data, err := os.ReadFile(filepath.Join(wantDir, "cookies.txt"))
	if err != nil {
		t.Fatalf("migrated cookie file missing: %v", err)
	}
	if string(data) != body {
		t.Errorf("migrated content = %q, want %q", data, body)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Errorf("legacy file still present after migration: %v", err)
	}
}

func TestResolveHostFSMode(t *testing.T) {
	cases := []struct {
		raw        string
		trustLocal bool
		want       bool
		wantErr    bool
	}{
		{"", true, true, false},
		{"", false, false, false},
		{"auto", true, true, false},
		{"auto", false, false, false},
		{"true", false, true, false},
		{"1", false, true, false},
		{"false", true, false, false},
		{"0", true, false, false},
		{"maybe", true, false, true},
	}
	for _, tc := range cases {
		got, err := resolveHostFSMode(tc.raw, tc.trustLocal)
		if (err != nil) != tc.wantErr {
			t.Errorf("resolveHostFSMode(%q, %v) err = %v, wantErr=%v", tc.raw, tc.trustLocal, err, tc.wantErr)
			continue
		}
		if got != tc.want {
			t.Errorf("resolveHostFSMode(%q, %v) = %v, want %v", tc.raw, tc.trustLocal, got, tc.want)
		}
	}
}

func TestDiscoverRootsDir(t *testing.T) {
	dir := t.TempDir()
	for _, sub := range []string{"movies", "anime", ".hidden", "downloads", "bad name"} {
		if err := os.Mkdir(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "readme.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	roots := map[string]string{"movies": "/custom/movies"}
	discoverRootsDir(dir, roots)

	if roots["movies"] != "/custom/movies" {
		t.Fatalf("explicit root was overwritten: %q", roots["movies"])
	}
	if roots["anime"] != filepath.Join(dir, "anime") {
		t.Fatalf("anime root = %q, want %q", roots["anime"], filepath.Join(dir, "anime"))
	}
	for _, skipped := range []string{".hidden", "downloads", "bad name", "readme.txt"} {
		if _, ok := roots[skipped]; ok {
			t.Errorf("unexpected root %q discovered", skipped)
		}
	}
}

func TestAppendHostFSRoots(t *testing.T) {
	t.Run("native exposes home and host", func(t *testing.T) {
		home := t.TempDir()
		fs := t.TempDir()
		roots := map[string]string{}
		appendHostFSRoots(roots, "", home, fs)
		if roots["home"] != home || roots["host"] != fs {
			t.Fatalf("roots = %+v", roots)
		}
	})

	t.Run("custom host root skips missing dir and container home", func(t *testing.T) {
		home := t.TempDir()
		missing := filepath.Join(t.TempDir(), "not-mounted")
		roots := map[string]string{}
		appendHostFSRoots(roots, missing, home, "/")
		if len(roots) != 0 {
			t.Fatalf("missing custom host root should add nothing, got %+v", roots)
		}

		mounted := t.TempDir()
		appendHostFSRoots(roots, mounted, home, "/")
		if len(roots) != 1 || roots["host"] != mounted {
			t.Fatalf("mounted custom host root = %+v, want only host=%q", roots, mounted)
		}
	})

	t.Run("preserves explicit home/host overrides", func(t *testing.T) {
		home := t.TempDir()
		fs := t.TempDir()
		roots := map[string]string{"home": "/explicit/home", "host": "/explicit/host"}
		appendHostFSRoots(roots, "", home, fs)
		if roots["home"] != "/explicit/home" || roots["host"] != "/explicit/host" {
			t.Fatalf("explicit roots overwritten: %+v", roots)
		}
	})
}
