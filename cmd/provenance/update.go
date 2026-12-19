package main

// update-check compares the running binary against the latest published GitHub
// release. It never installs anything; it reports, and lets the caller decide.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/sk3y04/provenance-engine/internal/version"
)

// latestReleaseEndpoint is the GitHub API locator for the newest release of
// this repository. A variable so tests can point it at a local server.
var latestReleaseEndpoint = "https://api.github.com/repos/sk3y04/provenance-engine/releases/latest"

func updateCheckCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "update-check",
		Short: "Compare the installed version against the latest GitHub release",
		Long: "Queries the GitHub releases API for the newest provenance release and\n" +
			"compares it with this binary's version. Reports, never installs:\n" +
			"a newer release prints its download URL. Exits zero either way; a\n" +
			"failed lookup is an error.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := context.WithTimeout(cmd.Context(), 15*time.Second)
			defer cancel()
			tag, err := fetchLatestTag(ctx, latestReleaseEndpoint)
			if err != nil {
				return err
			}
			latest := strings.TrimPrefix(tag, "v")
			current := strings.TrimPrefix(version.Version, "v")
			if isNewer(latest, current) {
				fmt.Printf("update available: %s (current %s)\n", tag, version.Version)
				fmt.Printf("download: https://github.com/sk3y04/provenance-engine/releases/tag/%s\n", tag)
				return nil
			}
			fmt.Printf("up to date: %s\n", version.Version)
			return nil
		},
	}
}

// fetchLatestTag reads the tag_name of the latest release from a GitHub-style
// releases API endpoint.
func fetchLatestTag(ctx context.Context, endpoint string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", fmt.Errorf("build release request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "provenance/"+version.Version)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("check latest release: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("check latest release: GitHub API returned %s", resp.Status)
	}
	var doc struct {
		TagName string `json:"tag_name"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return "", fmt.Errorf("decode latest release: %w", err)
	}
	tag := strings.TrimSpace(doc.TagName)
	if tag == "" {
		return "", fmt.Errorf("latest release carries no tag_name")
	}
	return tag, nil
}

// versionSegments splits a version into its numeric segments and any
// pre-release suffix. Unparseable segments compare as zero.
func versionSegments(v string) (nums []int, pre string) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	main, suffix, _ := strings.Cut(v, "-")
	pre = suffix
	for _, seg := range strings.Split(strings.TrimSpace(main), ".") {
		n, err := strconv.Atoi(seg)
		if err != nil {
			n = 0
		}
		nums = append(nums, n)
	}
	return nums, pre
}

// isNewer reports whether latest is strictly newer than current: dotted
// segments compare numerically (missing segments are zero), a pre-release
// suffix ("rc1") is older than the bare release at equal numbers, and two
// pre-releases compare lexicographically. Unparseable versions compare as
// equal, so no update is ever claimed on garbage input.
func isNewer(latest, current string) bool {
	ln, lpre := versionSegments(latest)
	cn, cpre := versionSegments(current)
	n := len(ln)
	if len(cn) > n {
		n = len(cn)
	}
	for i := 0; i < n; i++ {
		var l, c int
		if i < len(ln) {
			l = ln[i]
		}
		if i < len(cn) {
			c = cn[i]
		}
		if l != c {
			return l > c
		}
	}
	// Equal numbers: a pre-release is older than the bare release.
	if lpre == cpre {
		return false
	}
	if cpre == "" {
		return false
	}
	if lpre == "" {
		return true
	}
	return lpre > cpre
}
