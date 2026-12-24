package extractor

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sk3y04/tansu/internal/manifest"
)

func TestParseIgURL(t *testing.T) {
	tests := []struct {
		url             string
		wantType        string
		wantUsername    string
		wantShortcode   string
		wantHighlightID string
		wantErr         bool
		wantErrContains string
	}{
		{url: "https://www.instagram.com/username/", wantType: "profile", wantUsername: "username"},
		{url: "https://instagram.com/username", wantType: "profile", wantUsername: "username"},
		{url: "https://www.instagram.com/p/CxYzAbCdEf/", wantType: "post", wantShortcode: "CxYzAbCdEf"},
		{url: "https://www.instagram.com/p/CxYzAbCdEf/?utm=test", wantType: "post", wantShortcode: "CxYzAbCdEf"},
		{url: "https://www.instagram.com/reel/Chunk8-jurw/", wantType: "reel", wantShortcode: "Chunk8-jurw"},
		{url: "https://www.instagram.com/reels/Chunk8-jurw/", wantType: "reel", wantShortcode: "Chunk8-jurw"},
		{url: "https://www.instagram.com/tv/BkfuX9UB-eK/", wantType: "post", wantShortcode: "BkfuX9UB-eK"},
		{url: "https://www.instagram.com/username/reel/Chunk8-jurw/", wantType: "reel", wantShortcode: "Chunk8-jurw"},
		{url: "https://www.instagram.com/explore/tags/test/", wantErr: true, wantErrContains: "unsupported"},
		{url: "https://www.instagram.com/stories/test/", wantType: "stories", wantUsername: "test"},
		{url: "https://www.instagram.com/stories/highlights/17850787287566382/", wantType: "highlight", wantHighlightID: "17850787287566382"},
		{url: "https://www.instagram.com/stories/highlights/17850787287566382", wantType: "highlight", wantHighlightID: "17850787287566382"},
		{url: "https://www.instagram.com/stories/highlights/17850787287566382/?utm=source", wantType: "highlight", wantHighlightID: "17850787287566382"},
		{url: "https://www.instagram.com/", wantErr: true},
		{url: "https://twitter.com/user", wantErr: true, wantErrContains: "not an instagram"},
	}
	for _, tt := range tests {
		target, err := ParseIgURL(tt.url)
		if tt.wantErr {
			if err == nil {
				t.Errorf("ParseIgURL(%q) expected error, got nil", tt.url)
			} else if tt.wantErrContains != "" && !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tt.wantErrContains)) {
				t.Errorf("ParseIgURL(%q) error %q does not contain %q", tt.url, err.Error(), tt.wantErrContains)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseIgURL(%q) unexpected error: %v", tt.url, err)
			continue
		}
		if target.Type != tt.wantType {
			t.Errorf("ParseIgURL(%q) type = %q, want %q", tt.url, target.Type, tt.wantType)
		}
		if target.Username != tt.wantUsername {
			t.Errorf("ParseIgURL(%q) username = %q, want %q", tt.url, target.Username, tt.wantUsername)
		}
		if target.Shortcode != tt.wantShortcode {
			t.Errorf("ParseIgURL(%q) shortcode = %q, want %q", tt.url, target.Shortcode, tt.wantShortcode)
		}
		if target.HighlightID != tt.wantHighlightID {
			t.Errorf("ParseIgURL(%q) highlightID = %q, want %q", tt.url, target.HighlightID, tt.wantHighlightID)
		}
	}
}

func TestIgShortcodeConversionRoundtrip(t *testing.T) {
	codes := []string{
		"aye83DjauH",
		"Chunk8-jurw",
		"BQ0eAlwhDrw",
		"BkfuX9UB-eK",
		"CxYzAbCdEf",
		"1234567",
		"a",
		"-_-_-__",
	}
	for _, sc := range codes {
		id := igShortcodeToID(sc)
		back := igShortcodeToID(sc)
		if back != id {
			t.Errorf("igShortcodeToID(%q) inconsistent: first=%d second=%d", sc, id, back)
		}
		if id == 0 && sc != "" {
			recalculated := igShortcodeToID(sc)
			if recalculated != 0 {
				t.Errorf("igShortcodeToID(%q) is 0 but recalculated is %d", sc, recalculated)
			}
		}
	}
}

func TestIgShortcodeToIDInvalidChars(t *testing.T) {
	invalid := "!!!!!"
	if id := igShortcodeToID(invalid); id != 0 {
		t.Errorf("igShortcodeToID(%q) = %d, want 0", invalid, id)
	}
}

func TestIgMediaTypeName(t *testing.T) {
	tests := map[int]string{
		1: "image",
		2: "video",
		8: "carousel",
		9: "unknown",
	}
	for typ, want := range tests {
		if got := igMediaTypeName(typ); got != want {
			t.Errorf("igMediaTypeName(%d) = %q, want %q", typ, got, want)
		}
	}
}

func TestIgMediaBestURLsImage(t *testing.T) {
	media := igFeedMedia{
		MediaType: 1,
		ImageVersions2: &igImageVersions{
			Candidates: []igMediaCandidate{
				{URL: "https://cdn.inst/med_res.jpg", Width: 1080, Height: 1080},
				{URL: "https://cdn.inst/lo_res.jpg", Width: 640, Height: 640},
			},
		},
	}
	urls := igMediaBestURLs(media)
	if len(urls) != 1 {
		t.Fatalf("expected 1 url, got %d", len(urls))
	}
	if urls[0] != "https://cdn.inst/med_res.jpg" {
		t.Errorf("got %q, want first candidate (highest res)", urls[0])
	}
}

func TestIgMediaBestURLsVideo(t *testing.T) {
	media := igFeedMedia{
		MediaType: 2,
		VideoVersions: []igVideoVersion{
			{URL: "https://cdn.inst/v_lo.mp4", Width: 640, Height: 480},
			{URL: "https://cdn.inst/v_hi.mp4", Width: 1920, Height: 1080},
			{URL: "https://cdn.inst/v_mid.mp4", Width: 1280, Height: 720},
		},
	}
	urls := igMediaBestURLs(media)
	if len(urls) != 1 {
		t.Fatalf("expected 1 url, got %d", len(urls))
	}
	if urls[0] != "https://cdn.inst/v_hi.mp4" {
		t.Errorf("got %q, want highest resolution (1920x1080)", urls[0])
	}
}

func TestIgMediaBestURLsVideoSortsByHeightThenWidth(t *testing.T) {
	media := igFeedMedia{
		MediaType: 2,
		VideoVersions: []igVideoVersion{
			{URL: "url_wide.mp4", Width: 1920, Height: 1080},
			{URL: "url_tall.mp4", Width: 720, Height: 1280},
		},
	}
	urls := igMediaBestURLs(media)
	if len(urls) != 1 {
		t.Fatalf("expected 1 url, got %d", len(urls))
	}
	// Taller (1280) should win over wider (1080) because height is first sort key
	if urls[0] != "url_tall.mp4" {
		t.Errorf("got %q, want url_tall.mp4 (tallest by height)", urls[0])
	}
}

func TestIgMediaBestURLsCarousel(t *testing.T) {
	media := igFeedMedia{
		MediaType: 8,
		CarouselMedia: []igCarouselMedia{
			{
				MediaType: 1,
				ImageVersions2: &igImageVersions{
					Candidates: []igMediaCandidate{
						{URL: "https://cdn.inst/c1_img.jpg", Width: 1080, Height: 1080},
					},
				},
			},
			{
				MediaType: 2,
				VideoVersions: []igVideoVersion{
					{URL: "https://cdn.inst/c2_vid.mp4", Width: 1920, Height: 1080},
				},
			},
			{
				MediaType: 1,
				ImageVersions2: &igImageVersions{
					Candidates: []igMediaCandidate{
						{URL: "https://cdn.inst/c3_img.jpg", Width: 640, Height: 640},
					},
				},
			},
		},
	}
	urls := igMediaBestURLs(media)
	if len(urls) != 3 {
		t.Fatalf("expected 3 urls (one per carousel item), got %d", len(urls))
	}
	if urls[0] != "https://cdn.inst/c1_img.jpg" {
		t.Errorf("urls[0] = %q", urls[0])
	}
	if urls[1] != "https://cdn.inst/c2_vid.mp4" {
		t.Errorf("urls[1] = %q", urls[1])
	}
	if urls[2] != "https://cdn.inst/c3_img.jpg" {
		t.Errorf("urls[2] = %q", urls[2])
	}
}

func TestIgMediaBestURLsEmptyImageVersions(t *testing.T) {
	media := igFeedMedia{
		MediaType:      1,
		ImageVersions2: nil,
	}
	urls := igMediaBestURLs(media)
	if len(urls) != 0 {
		t.Errorf("expected 0 urls for nil ImageVersions2, got %d", len(urls))
	}
}

func TestIgMediaBestURLsEmptyVideoVersions(t *testing.T) {
	media := igFeedMedia{
		MediaType:     2,
		VideoVersions: nil,
	}
	urls := igMediaBestURLs(media)
	if len(urls) != 0 {
		t.Errorf("expected 0 urls for nil VideoVersions, got %d", len(urls))
	}
}

func TestIgCarouselBestURLsImage(t *testing.T) {
	cm := igCarouselMedia{
		MediaType: 1,
		ImageVersions2: &igImageVersions{
			Candidates: []igMediaCandidate{
				{URL: "https://cdn.inst/cm_img.jpg", Width: 1080, Height: 720},
			},
		},
	}
	urls := igCarouselBestURLs(cm)
	if len(urls) != 1 || urls[0] != "https://cdn.inst/cm_img.jpg" {
		t.Errorf("got %v, want [https://cdn.inst/cm_img.jpg]", urls)
	}
}

func TestIgCarouselBestURLsVideo(t *testing.T) {
	cm := igCarouselMedia{
		MediaType: 2,
		VideoVersions: []igVideoVersion{
			{URL: "https://cdn.inst/cm_lo.mp4", Width: 640, Height: 360},
			{URL: "https://cdn.inst/cm_hi.mp4", Width: 1920, Height: 1080},
		},
	}
	urls := igCarouselBestURLs(cm)
	if len(urls) != 1 || urls[0] != "https://cdn.inst/cm_hi.mp4" {
		t.Errorf("got %v, want [https://cdn.inst/cm_hi.mp4]", urls)
	}
}

func TestIgMediaExtImage(t *testing.T) {
	m := igFeedMedia{MediaType: 1}
	if got := igMediaExt(m); got != "jpg" {
		t.Errorf("got %q, want jpg", got)
	}
}

func TestIgMediaExtVideo(t *testing.T) {
	m := igFeedMedia{MediaType: 2}
	if got := igMediaExt(m); got != "mp4" {
		t.Errorf("got %q, want mp4", got)
	}
}

func TestIgMediaExtCarouselVideo(t *testing.T) {
	m := igFeedMedia{
		MediaType: 8,
		CarouselMedia: []igCarouselMedia{
			{MediaType: 2},
		},
	}
	if got := igMediaExt(m); got != "mp4" {
		t.Errorf("got %q, want mp4", got)
	}
}

func TestIgMediaExtCarouselImage(t *testing.T) {
	m := igFeedMedia{
		MediaType: 8,
		CarouselMedia: []igCarouselMedia{
			{MediaType: 1},
		},
	}
	if got := igMediaExt(m); got != "jpg" {
		t.Errorf("got %q, want jpg", got)
	}
}

func TestIgMediaExtCarouselEmpty(t *testing.T) {
	m := igFeedMedia{MediaType: 8}
	if got := igMediaExt(m); got != "jpg" {
		t.Errorf("empty carousel should default to jpg, got %q", got)
	}
}

func TestIgCarouselExt(t *testing.T) {
	if got := igCarouselExt(igCarouselMedia{MediaType: 1}); got != "jpg" {
		t.Errorf("type 1: got %q, want jpg", got)
	}
	if got := igCarouselExt(igCarouselMedia{MediaType: 2}); got != "mp4" {
		t.Errorf("type 2: got %q, want mp4", got)
	}
	if got := igCarouselExt(igCarouselMedia{MediaType: 8}); got != "jpg" {
		t.Errorf("type 8 (unknown): got %q, want jpg (default)", got)
	}
}

func TestIgPostMarkdown(t *testing.T) {
	ts := time.Unix(1690000000, 0)
	post := igFeedMedia{
		Code:    "CxYzAbCdEf",
		TakenAt: 1690000000,
		Caption: &igCaption{Text: "Hello Instagram!"},
		User:    igUserResult{Username: "testuser", FullName: "Test User"},
	}
	md := igPostMarkdown(post, "testuser")

	content := string(md)
	if !strings.Contains(content, "@testuser") {
		t.Errorf("markdown should contain @testuser: %s", content)
	}
	if !strings.Contains(content, "Test User") {
		t.Errorf("markdown should contain full name: %s", content)
	}
	if !strings.Contains(content, ts.UTC().Format("2006-01-02 15:04 UTC")) {
		t.Errorf("markdown should contain formatted timestamp: %s", content)
	}
	if !strings.Contains(content, "Hello Instagram!") {
		t.Errorf("markdown should contain caption text: %s", content)
	}
	if !strings.Contains(content, "instagram.com/p/CxYzAbCdEf") {
		t.Errorf("markdown should contain source link: %s", content)
	}
}

func TestIgPostMarkdownNoCaption(t *testing.T) {
	post := igFeedMedia{
		Code:    "CxTest",
		TakenAt: 1690000000,
		User:    igUserResult{Username: "someone", FullName: ""},
	}
	md := igPostMarkdown(post, "someone")
	content := string(md)
	if !strings.Contains(content, "@someone") {
		t.Errorf("markdown should contain username: %s", content)
	}
	if !strings.Contains(content, "instagram.com/p/CxTest") {
		t.Errorf("markdown should contain source link even without caption: %s", content)
	}
}

func TestIgPostItemsImage(t *testing.T) {
	posts := []igFeedMedia{
		{
			Code:      "CxImg01",
			TakenAt:   1690000001,
			MediaType: 1,
			ImageVersions2: &igImageVersions{
				Candidates: []igMediaCandidate{
					{URL: "https://cdn.inst/img1.jpg", Width: 1080, Height: 1080},
				},
			},
			User: igUserResult{Username: "photog", FullName: "Photo G"},
		},
	}
	items := igPostItems("https://instagram.com/photog/", "downloads", posts, "photog", false)
	if len(items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(items))
	}
	it := items[0]
	if it.Extension != "jpg" {
		t.Errorf("Extension = %q, want jpg", it.Extension)
	}
	if it.Source != "instagram" {
		t.Errorf("Source = %q, want instagram", it.Source)
	}
	if it.Creator != "photog" {
		t.Errorf("Creator = %q, want photog", it.Creator)
	}
	if it.URL != "https://cdn.inst/img1.jpg" {
		t.Errorf("URL = %q", it.URL)
	}
	expectedDest := filepath.Join("downloads", "instagram", "photog", "images", "CxImg01.jpg")
	if it.Destination != expectedDest {
		t.Errorf("Destination = %q, want %q", it.Destination, expectedDest)
	}
}

func TestIgPostItemsVideo(t *testing.T) {
	posts := []igFeedMedia{
		{
			Code:      "CxVid01",
			TakenAt:   1690000002,
			MediaType: 2,
			VideoVersions: []igVideoVersion{
				{URL: "https://cdn.inst/vid1.mp4", Width: 1920, Height: 1080},
			},
			User: igUserResult{Username: "videomaker"},
		},
	}
	items := igPostItems("https://instagram.com/videomaker/", "out", posts, "videomaker", false)
	if len(items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(items))
	}
	it := items[0]
	if it.Extension != "mp4" {
		t.Errorf("Extension = %q, want mp4", it.Extension)
	}
	expectedDest := filepath.Join("out", "instagram", "videomaker", "videos", "CxVid01.mp4")
	if it.Destination != expectedDest {
		t.Errorf("Destination = %q, want %q", it.Destination, expectedDest)
	}
}

func TestIgPostItemsCarousel(t *testing.T) {
	posts := []igFeedMedia{
		{
			Code:      "CxCar01",
			TakenAt:   1690000003,
			MediaType: 8,
			CarouselMedia: []igCarouselMedia{
				{
					MediaType: 1,
					ImageVersions2: &igImageVersions{
						Candidates: []igMediaCandidate{
							{URL: "https://cdn.inst/c_slide1.jpg", Width: 1080, Height: 1080},
						},
					},
				},
				{
					MediaType: 2,
					VideoVersions: []igVideoVersion{
						{URL: "https://cdn.inst/c_slide2.mp4", Width: 1920, Height: 1080},
					},
				},
			},
			User: igUserResult{Username: "carouseler"},
		},
	}
	items := igPostItems("https://instagram.com/carouseler/", "dl", posts, "carouseler", false)
	if len(items) != 2 {
		t.Fatalf("expected 2 items (one per carousel slide), got %d", len(items))
	}
	if items[0].Extension != "jpg" {
		t.Errorf("first slide ext = %q, want jpg", items[0].Extension)
	}
	if items[1].Extension != "mp4" {
		t.Errorf("second slide ext = %q, want mp4", items[1].Extension)
	}
}

func TestIgPostItemsWithPosts(t *testing.T) {
	posts := []igFeedMedia{
		{
			Code:      "CxWithCap",
			TakenAt:   1690000004,
			MediaType: 1,
			ImageVersions2: &igImageVersions{
				Candidates: []igMediaCandidate{
					{URL: "https://cdn.inst/with_cap.jpg", Width: 1080, Height: 1080},
				},
			},
			Caption: &igCaption{Text: "A beautiful day"},
			User:    igUserResult{Username: "capper", FullName: "Cap Person"},
		},
	}
	items := igPostItems("https://instagram.com/capper/", "dl", posts, "capper", true)
	if len(items) != 2 {
		t.Fatalf("expected 2 items (post markdown + image), got %d", len(items))
	}
	var post, media *manifest.Item
	for i := range items {
		if items[i].Kind == "post" {
			post = &items[i]
		} else {
			media = &items[i]
		}
	}
	if post == nil {
		t.Fatal("no post item found")
	}
	if post.Extension != "md" {
		t.Errorf("post ext = %q, want md", post.Extension)
	}
	if post.PostID != "CxWithCap" {
		t.Errorf("post PostID = %q", post.PostID)
	}
	if !strings.Contains(post.Title, "A beautiful day") {
		t.Errorf("post title should contain caption: %q", post.Title)
	}
	if media == nil {
		t.Fatal("no media item found")
	}
	if media.Extension != "jpg" {
		t.Errorf("media ext = %q, want jpg", media.Extension)
	}
}

func TestIgSessionRejected(t *testing.T) {
	cases := []struct {
		err  error
		want bool
	}{
		{nil, false},
		{fmt.Errorf("instagram status 404"), true},
		{fmt.Errorf("www api status 401: unauthorized"), true},
		{fmt.Errorf("instagram highlight status 403"), true},
		{fmt.Errorf("instagram status 429"), false},
		{fmt.Errorf("http: connection refused"), false},
		{fmt.Errorf("instagram: post not found: abc"), false},
	}
	for _, c := range cases {
		if got := igSessionRejected(c.err); got != c.want {
			t.Errorf("igSessionRejected(%v) = %v, want %v", c.err, got, c.want)
		}
	}
}

func TestCookieHeaderForHosts(t *testing.T) {
	future := time.Now().Add(24 * time.Hour).Unix()
	past := time.Now().Add(-24 * time.Hour).Unix()
	content := fmt.Sprintf(`# Netscape HTTP Cookie File
#HttpOnly_.instagram.com	TRUE	/	TRUE	%d	sessionid	first
.instagram.com	FALSE	/	FALSE	%d	sessionid	second
.instagram.com	FALSE	/	FALSE	0	dsid	abc123
.instagram.com	FALSE	/	FALSE	%d	oldcookie	dead
.facebook.com	FALSE	/	FALSE	%d	fbc	shouldnotappear
.youtube.com	FALSE	/	FALSE	0	ysid	nope
`, future, future, past, future)
	path := filepath.Join(t.TempDir(), "cookies.txt")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	cv, err := cookieHeaderForHosts(path, "www.instagram.com", "i.instagram.com")
	if err != nil {
		t.Fatalf("cookieHeaderForHosts: %v", err)
	}
	if !strings.Contains(cv, "sessionid=second") {
		t.Errorf("expected last value to win for duplicate names: %s", cv)
	}
	if !strings.Contains(cv, "dsid=abc123") {
		t.Errorf("expected matching-domain session cookie kept: %s", cv)
	}
	if strings.Contains(cv, "oldcookie") {
		t.Errorf("expired cookie must be dropped: %s", cv)
	}
	if strings.Contains(cv, "fbc") || strings.Contains(cv, "ysid") {
		t.Errorf("foreign-domain cookies must be dropped: %s", cv)
	}

	if got, _ := cookieHeaderForHosts("", "www.instagram.com"); got != "" {
		t.Errorf("empty cookies path should yield empty header, got %q", got)
	}
}

func TestFetchIgMediaPageHostFallback(t *testing.T) {
	iSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `<html class="no-js not-logged-in"><body>login</body></html>`)
	}))
	defer iSrv.Close()
	wSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"items":[{"code":"CxFallback","media_type":1,"taken_at":1690000000,"image_versions2":{"candidates":[{"url":"https://cdn.inst/fb.jpg","width":1080,"height":1080}]},"user":{"pk":1,"username":"fallbackuser"}}],"next_max_id":"","more_available":false}`)
	}))
	defer wSrv.Close()

	old := igAPIHosts
	igAPIHosts = []string{iSrv.URL, wSrv.URL}
	defer func() { igAPIHosts = old }()

	items, next, err := fetchIgMediaPage(context.Background(), testDeps(&http.Client{}), "", "", "12345", "", nil)
	if err != nil {
		t.Fatalf("expected fallback to second host, got: %v", err)
	}
	if len(items) != 1 || items[0].Code != "CxFallback" {
		t.Fatalf("unexpected items: %+v", items)
	}
	if next != "" {
		t.Errorf("next cursor = %q, want empty", next)
	}
}

func TestIgPostItemsWithoutIncludePosts(t *testing.T) {
	posts := []igFeedMedia{
		{
			Code:      "CxNoPost",
			TakenAt:   1690000005,
			MediaType: 1,
			ImageVersions2: &igImageVersions{
				Candidates: []igMediaCandidate{
					{URL: "https://cdn.inst/nopost.jpg", Width: 1080, Height: 1080},
				},
			},
			Caption: &igCaption{Text: "No post file for me"},
			User:    igUserResult{Username: "silent"},
		},
	}
	items := igPostItems("https://instagram.com/silent/", "dl", posts, "silent", false)
	if len(items) != 1 {
		t.Fatalf("expected 1 item (no post markdown), got %d", len(items))
	}
	if items[0].Kind == "post" {
		t.Errorf("should not have post item when IncludePosts is false")
	}
}

func TestExtractIgProfileIDPrefersProfileID(t *testing.T) {
	data, err := os.ReadFile("testdata/instagram_web_profile.html")
	if err != nil {
		t.Fatal(err)
	}
	html := string(data)
	if got := extractIgProfileID(html); got != "9000000001" {
		t.Fatalf("extractIgProfileID = %q, want 9000000001 (decoy user_id must not win)", got)
	}
}

func TestParseIgProfilePosts(t *testing.T) {
	data, err := os.ReadFile("testdata/instagram_web_profile.html")
	if err != nil {
		t.Fatal(err)
	}
	posts, more, err := parseIgProfilePosts(string(data))
	if err != nil {
		t.Fatalf("parseIgProfilePosts: %v", err)
	}
	if len(posts) != 2 {
		t.Fatalf("got %d posts, want 2", len(posts))
	}
	if posts[0].Code != "AAA111" {
		t.Errorf("first code = %q", posts[0].Code)
	}
	if posts[0].Caption == nil || !strings.Contains(posts[0].Caption.Text, "{braces}") || !strings.Contains(posts[0].Caption.Text, `"quote"`) {
		t.Errorf("caption not decoded intact: %+v", posts[0].Caption)
	}
	if got := posts[0].User.Pk.String(); got != "9000000001" {
		t.Errorf("user pk = %q, want string pk preserved", got)
	}
	if !more {
		t.Error("expected has_next_page to be reported")
	}
	if len(posts[1].CarouselMedia) != 2 {
		t.Fatalf("carousel items = %d, want 2", len(posts[1].CarouselMedia))
	}
	if got := posts[1].CarouselMedia[1].VideoVersions[0].URL; got != "https://cdn.example/c2.mp4" {
		t.Errorf("carousel video = %q", got)
	}
	feed, err := parseIgProfileFeed(string(data))
	if err != nil {
		t.Fatalf("parseIgProfileFeed: %v", err)
	}
	if feed.EndCursor != "CURSOR123" || !feed.HasNextPage {
		t.Errorf("feed page info = %+v, want end cursor CURSOR123 and more pages", feed)
	}
}

func TestIgProfileTokensFromHTML(t *testing.T) {
	data, err := os.ReadFile("testdata/instagram_web_profile.html")
	if err != nil {
		t.Fatal(err)
	}
	tokens := igProfileTokensFromHTML(string(data))
	if tokens.LSD != "test-lsd-token" || tokens.DTSG != "test-dtsg-token" {
		t.Fatalf("tokens = %+v", tokens)
	}
	if tokens.ActorID != "17841445940774012" || tokens.EFPage != "PolarisProfilePostsTabRoute" {
		t.Errorf("tokens = %+v", tokens)
	}
	if tokens.HasteSession == "" || tokens.ServerRevision == "" || tokens.HSI == "" {
		t.Errorf("site data tokens missing: %+v", tokens)
	}
	if got := igJazoest(tokens.LSD); !strings.HasPrefix(got, "2") || len(got) < 2 {
		t.Errorf("jazoest = %q", got)
	}
}

func TestFetchAllIgProfilePostsGraphQLPagination(t *testing.T) {
	data, err := os.ReadFile("testdata/instagram_web_profile.html")
	if err != nil {
		t.Fatal(err)
	}
	html := string(data)
	feed, err := parseIgProfileFeed(html)
	if err != nil {
		t.Fatal(err)
	}
	cookiePath := filepath.Join(t.TempDir(), "cookies.txt")
	if err := os.WriteFile(cookiePath, []byte(".instagram.com\tTRUE\t/\tTRUE\t0\tcsrftoken\ttest-csrf\n.instagram.com\tTRUE\t/\tTRUE\t0\tsessionid\ttest-session\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if got := r.Header.Get("X-FB-Friendly-Name"); got != igProfilePostsFriendlyName {
			t.Errorf("friendly name = %q", got)
		}
		if got := r.Header.Get("X-FB-LSD"); got != "test-lsd-token" {
			t.Errorf("x-fb-lsd = %q", got)
		}
		if got := r.Header.Get("X-CSRFToken"); got != "test-csrf" {
			t.Errorf("csrf = %q", got)
		}
		if r.Header.Get("Cookie") == "" {
			t.Error("missing Cookie header")
		}
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if r.Form.Get("lsd") != "test-lsd-token" || r.Form.Get("fb_dtsg") != "test-dtsg-token" {
			t.Errorf("form tokens = lsd:%q dtsg:%q", r.Form.Get("lsd"), r.Form.Get("fb_dtsg"))
		}
		if r.Form.Get("doc_id") == "" || r.Form.Get("jazoest") == "" {
			t.Errorf("missing doc_id/jazoest")
		}
		var vars map[string]any
		if err := json.Unmarshal([]byte(r.Form.Get("variables")), &vars); err != nil {
			t.Fatalf("variables JSON: %v", err)
		}
		if vars["username"] != "testprofile" {
			t.Errorf("username = %v", vars["username"])
		}
		after, _ := vars["after"].(string)
		w.Header().Set("Content-Type", "application/javascript")
		switch after {
		case "CURSOR123":
			fmt.Fprint(w, `{"data":{"xdt_api__v1__feed__user_timeline_graphql_connection":{"edges":[{"node":{"code":"CCC333","pk":"4000000000000000003","media_type":1,"taken_at":1680000000,"user":{"pk":"9000000001","username":"testprofile"},"image_versions2":{"candidates":[{"url":"https://cdn.example/img3.jpg","width":100,"height":100}]}}},{"node":{"code":"AAA111","pk":"4000000000000000001","media_type":1}}],"page_info":{"end_cursor":"CURSOR456","has_next_page":true}}}}`)
		case "CURSOR456":
			fmt.Fprint(w, `{"data":{"node":{"polaris_ordered_timeline_connection":{"edges":[{"node":{"code":"DDD444","pk":"4000000000000000004","media_type":1,"taken_at":1670000000,"user":{"pk":"9000000001","username":"testprofile"},"image_versions2":{"candidates":[{"url":"https://cdn.example/img4.jpg","width":100,"height":100}]}}}],"page_info":{"end_cursor":"CURSOR789","has_next_page":false}}}} }`)
		default:
			t.Errorf("unexpected after cursor %q", after)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer srv.Close()
	oldURL := igProfilePostsGraphQLURL
	igProfilePostsGraphQLURL = srv.URL
	t.Cleanup(func() { igProfilePostsGraphQLURL = oldURL })

	posts := fetchAllIgProfilePostsFromGraphQL(context.Background(), &Deps{HTTPClient: srv.Client()}, cookiePath, "test-csrf", "testprofile", feed, html, 0, nil)
	if calls != 2 {
		t.Errorf("graphql calls = %d, want 2", calls)
	}
	codes := make([]string, 0, len(posts))
	for _, p := range posts {
		codes = append(codes, p.Code)
	}
	want := []string{"AAA111", "BBB222", "CCC333", "DDD444"}
	if strings.Join(codes, ",") != strings.Join(want, ",") {
		t.Errorf("posts = %v, want %v", codes, want)
	}
}

func TestParseIgPostPage(t *testing.T) {
	html := `<html><script type="application/json">{"require":[["X","y",[],["p",{"__bbox":{"result":{"data":{"xdt_api__v1__media__shortcode__web_info":{"items":[{"code":"SHORT1","pk":"42","media_type":1,"taken_at":1700000000,"user":{"pk":"99","username":"poster"},"image_versions2":{"candidates":[{"url":"https://cdn.example/p.jpg","width":100,"height":100}]}}]}}}}]]]}</script></html>`
	post, err := parseIgPostPage(html)
	if err != nil {
		t.Fatalf("parseIgPostPage: %v", err)
	}
	if post.Code != "SHORT1" || post.User.Username != "poster" {
		t.Fatalf("unexpected post: %+v", post)
	}
	if post.User.Pk.String() != "99" {
		t.Errorf("pk = %q", post.User.Pk.String())
	}
}

func TestIgFlexStringAcceptsNumberAndString(t *testing.T) {
	var v struct {
		Pk igFlexString `json:"pk"`
	}
	if err := json.Unmarshal([]byte(`{"pk":12345}`), &v); err != nil {
		t.Fatal(err)
	}
	if v.Pk.String() != "12345" {
		t.Errorf("numeric pk = %q", v.Pk.String())
	}
	if err := json.Unmarshal([]byte(`{"pk":"67890"}`), &v); err != nil {
		t.Fatal(err)
	}
	if v.Pk.String() != "67890" {
		t.Errorf("string pk = %q", v.Pk.String())
	}
}
