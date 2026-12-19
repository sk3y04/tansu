package extractor

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func mustParseHTML(t *testing.T, s string) *html.Node {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(s))
	if err != nil {
		t.Fatalf("parse html: %v", err)
	}
	return doc
}

// rdListingFixture mimics an old.reddit.com listing page: thing divs carrying
// the data attributes the parser reads, a title link per post, and a
// rel="next" pagination link.
const rdListingFixture = `<!doctype html><html><body><div id="siteTable">
<div class=" thing id-t3_aaa over18 odd link " id="thing_t3_aaa" data-fullname="t3_aaa" data-type="link" data-author="alice" data-subreddit="testsub" data-timestamp="1795075405000" data-url="https://i.redd.it/aaa.jpeg" data-permalink="/r/testsub/comments/aaa/first/" data-domain="i.redd.it" data-is-gallery="false" data-nsfw="true">
<a class="title may-blank loggedin outbound" href="https://i.redd.it/aaa.jpeg">First post</a>
</div>
<div class=" thing id-t3_bbb over18 even link " id="thing_t3_bbb" data-fullname="t3_bbb" data-type="link" data-author="bob" data-subreddit="testsub" data-timestamp="1795075406000" data-url="https://www.redgifs.com/watch/somegif" data-permalink="/r/testsub/comments/bbb/second/" data-domain="redgifs.com" data-is-gallery="false" data-crosspost-root-title="root">
<a class="title may-blank loggedin outbound" href="https://www.redgifs.com/watch/somegif">Second &amp; post</a>
</div>
<div class=" thing id-t3_ccc odd link " id="thing_t3_ccc" data-fullname="t3_ccc" data-type="link" data-author="carol" data-subreddit="testsub" data-timestamp="1795075407000" data-url="https://www.reddit.com/gallery/ccc" data-permalink="/r/testsub/comments/ccc/third/" data-domain="reddit.com" data-is-gallery="true">
<a class="title may-blank loggedin" href="https://www.reddit.com/gallery/ccc">Third post</a>
</div>
</div>
<span class="nextprev"><a href="https://old.reddit.com/r/testsub/new/?count=25&amp;after=t3_ccc" rel="nofollow next" >next &rsaquo;</a></span>
</body></html>`

func TestParseRdListingHTML(t *testing.T) {
	doc := mustParseHTML(t, rdListingFixture)
	posts, next := parseRdListingHTML(doc)
	if len(posts) != 3 {
		t.Fatalf("expected 3 posts, got %d", len(posts))
	}
	if next != "t3_ccc" {
		t.Errorf("next cursor = %q, want t3_ccc", next)
	}

	p1 := posts[0].Data
	if p1.ID != "aaa" || p1.Name != "t3_aaa" || p1.Author != "alice" || p1.Subreddit != "testsub" {
		t.Errorf("post1 identity wrong: %+v", p1)
	}
	if p1.Title != "First post" {
		t.Errorf("post1 title = %q", p1.Title)
	}
	if p1.URL != "https://i.redd.it/aaa.jpeg" || p1.Domain != "i.redd.it" {
		t.Errorf("post1 url/domain wrong: %q %q", p1.URL, p1.Domain)
	}
	if p1.CreatedUTC != 1795075405 {
		t.Errorf("post1 created_utc = %v, want 1795075405", p1.CreatedUTC)
	}
	if p1.Permalink != "/r/testsub/comments/aaa/first/" {
		t.Errorf("post1 permalink = %q", p1.Permalink)
	}

	// HTML entities in titles must be decoded, and crossposts keep their
	// already-resolved media URL.
	p2 := posts[1].Data
	if p2.Title != "Second & post" {
		t.Errorf("post2 title = %q, want %q", p2.Title, "Second & post")
	}
	if items := rdPostMedia(p2); len(items) != 1 || items[0].Kind != "external-video" {
		t.Errorf("post2 media = %+v, want one external-video", items)
	}

	if !posts[2].Data.IsGallery {
		t.Errorf("post3 should be flagged as gallery")
	}
}

func TestParseRdListingHTMLVideo(t *testing.T) {
	fixture := `<html><body>
<div class=" thing id-t3_ddd link " data-fullname="t3_ddd" data-author="dave" data-subreddit="testsub" data-timestamp="1795075408000" data-url="https://v.redd.it/xyz123" data-permalink="/r/testsub/comments/ddd/clip/" data-domain="v.redd.it" data-is-gallery="false">
<a class="title" href="https://v.redd.it/xyz123">A clip</a>
</div></body></html>`
	posts, _ := parseRdListingHTML(mustParseHTML(t, fixture))
	if len(posts) != 1 {
		t.Fatalf("expected 1 post, got %d", len(posts))
	}
	d := posts[0].Data
	if !d.IsVideo || d.Media == nil || d.Media.RedditVideo == nil {
		t.Fatalf("video post not flagged: %+v", d)
	}
	items := rdPostMedia(d)
	if len(items) != 1 || items[0].Kind != "external-video" {
		t.Fatalf("video media = %+v, want external-video", items)
	}
	if !strings.Contains(items[0].URL, "/r/testsub/comments/ddd/") {
		t.Errorf("video should route via post page, got %q", items[0].URL)
	}
}

func TestRdGalleryFromDoc(t *testing.T) {
	fixture := `<html><body>
<div class="media-preview" data-media-ids="m1,m2,m3">
<div class="media-gallery">
<img class="preview" src="https://preview.redd.it/m1.jpeg?width=108&amp;auto=webp&amp;s=abc" width="108">
<img class="preview" src="https://preview.redd.it/m2.png?width=108&amp;auto=webp&amp;s=def" width="108">
<img class="preview" src="https://preview.redd.it/m3.gif?width=108&amp;s=ghi" width="108">
</div></div></body></html>`
	gd, mm := rdGalleryFromDoc(mustParseHTML(t, fixture))
	if len(gd.Items) != 3 {
		t.Fatalf("expected 3 gallery items, got %d", len(gd.Items))
	}
	want := []struct{ id, url, ext string }{
		{"m1", "https://i.redd.it/m1.jpeg", "jpeg"},
		{"m2", "https://i.redd.it/m2.png", "png"},
		{"m3", "https://i.redd.it/m3.gif", "gif"},
	}
	for i, w := range want {
		if gd.Items[i].MediaID != w.id {
			t.Errorf("item %d id = %q, want %q (order must match data-media-ids)", i, gd.Items[i].MediaID, w.id)
		}
		if mm[w.id].S.U != w.url || mm[w.id].E != w.ext {
			t.Errorf("metadata[%s] = %+v, want %s ext %s", w.id, mm[w.id], w.url, w.ext)
		}
	}

	// The reconstructed values must feed the standard media extractor.
	d := rdPostData{GalleryData: gd, MediaMetadata: mm}
	items := rdPostMedia(d)
	if len(items) != 3 || items[0].URL != "https://i.redd.it/m1.jpeg" {
		t.Fatalf("rdPostMedia on reconstructed gallery = %+v", items)
	}
}

func TestRdSelfTextFromDoc(t *testing.T) {
	fixture := `<html><body>
<div class=" thing id-t3_eee " id="thing_t3_eee" data-fullname="t3_eee">
<div class="expando"><div class="usertext-body may-blank-within md-container"><div class="md"><p>Line one.</p><p>Line two.</p></div></div></div>
</div>
<div class=" thing id-t3_fff " id="thing_t3_fff" data-fullname="t3_fff">
<div class="usertext-body"><div class="md"><p>a comment, not the post</p></div></div>
</div></body></html>`
	got := rdSelfTextFromDoc(mustParseHTML(t, fixture), "eee")
	if !strings.Contains(got, "Line one.") || !strings.Contains(got, "Line two.") {
		t.Errorf("selftext = %q, want both lines", got)
	}
	if strings.Contains(got, "a comment") {
		t.Errorf("selftext must not include comments: %q", got)
	}
}

// TestFetchAllRdPostsHTMLFallback proves the 403 rescue end to end: the JSON
// API is blocked, and the extractor transparently switches to HTML listings,
// paginating with the same after cursor.
func TestFetchAllRdPostsHTMLFallback(t *testing.T) {
	page2 := strings.ReplaceAll(rdListingFixture, `count=25&amp;after=t3_ccc`, `count=50&amp;after=t3_zzz`)
	page2 = strings.ReplaceAll(page2, `id-t3_aaa`, `id-t3_ddd`)
	page2 = strings.ReplaceAll(page2, `t3_aaa`, `t3_ddd`)
	page2 = strings.ReplaceAll(page2, `href="https://old.reddit.com/r/testsub/new/?count=50&amp;after=t3_zzz" rel="nofollow next" `, ``)

	var jsonHits, htmlHits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, ".json"):
			jsonHits++
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `<body>You've been blocked by network security.</body>`)
		case r.URL.Path == "/r/testsub/new/":
			htmlHits++
			if r.URL.Query().Get("after") == "t3_ccc" {
				fmt.Fprint(w, page2)
			} else {
				fmt.Fprint(w, rdListingFixture)
			}
		case strings.HasPrefix(r.URL.Path, "/r/testsub/comments/"):
			// Gallery enrichment fetch for post ccc.
			fmt.Fprint(w, `<html><body><div class="media-preview" data-media-ids="g1,g2">
<img class="preview" src="https://preview.redd.it/g1.jpeg?width=108">
<img class="preview" src="https://preview.redd.it/g2.png?width=108">
</div></body></html>`)
		default:
			t.Errorf("unexpected request: %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	old := rdAPIBase
	rdAPIBase = srv.URL
	t.Cleanup(func() { rdAPIBase = old })

	cookies := filepath.Join(t.TempDir(), "cookies.txt")
	if err := os.WriteFile(cookies, []byte(".reddit.com\tTRUE\t/\tTRUE\t9999999999\treddit_session\tabc\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	posts, err := FetchAllRdPosts(context.Background(), testDeps(srv.Client()), cookies, RdTarget{Name: "testsub", IsSubreddit: true}, nil)
	if err != nil {
		t.Fatalf("FetchAllRdPosts: %v", err)
	}
	if jsonHits != 1 {
		t.Errorf("expected exactly 1 JSON attempt before fallback, got %d", jsonHits)
	}
	if htmlHits != 2 {
		t.Errorf("expected 2 HTML pages, got %d", htmlHits)
	}
	// 3 posts on page 1 + 3 on page 2, minus the duplicated id (page2 reuses
	// the fixture with aaa renamed to ddd, but bbb/ccc repeat) -> dedup.
	if len(posts) != 4 {
		t.Fatalf("expected 4 deduped posts, got %d", len(posts))
	}
	ids := map[string]bool{}
	for _, p := range posts {
		ids[p.Data.ID] = true
	}
	for _, want := range []string{"aaa", "bbb", "ccc", "ddd"} {
		if !ids[want] {
			t.Errorf("missing post %s", want)
		}
	}
	for _, p := range posts {
		if p.Data.ID == "ccc" {
			items := rdPostMedia(p.Data)
			if len(items) != 2 || items[0].URL != "https://i.redd.it/g1.jpeg" {
				t.Errorf("gallery post ccc not enriched: %+v", items)
			}
		}
	}
}

// TestFetchAllRdPostsNoFallbackWithoutCookies proves the HTML rescue is only
// attempted when cookies are available (anonymous HTML hits the login wall).
func TestFetchAllRdPostsNoFallbackWithoutCookies(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, `<body>blocked</body>`)
	}))
	t.Cleanup(srv.Close)
	old := rdAPIBase
	rdAPIBase = srv.URL
	t.Cleanup(func() { rdAPIBase = old })

	_, err := FetchAllRdPosts(context.Background(), testDeps(srv.Client()), "", RdTarget{Name: "testsub", IsSubreddit: true}, nil)
	if err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("expected 403 error without cookies, got %v", err)
	}
}

// TestFetchAllRdPostsJSONPreferred proves a healthy JSON API is never
// abandoned for HTML.
func TestFetchAllRdPostsJSONPreferred(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".json") {
			fmt.Fprint(w, `{"kind":"Listing","data":{"after":"","children":[{"kind":"t3","data":{"id":"j1","name":"t3_j1","title":"json post","url":"https://i.redd.it/j1.jpg","domain":"i.redd.it","subreddit":"testsub"}}]}}`)
			return
		}
		t.Errorf("HTML endpoint hit despite healthy JSON API: %s", r.URL)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	old := rdAPIBase
	rdAPIBase = srv.URL
	t.Cleanup(func() { rdAPIBase = old })

	posts, err := FetchAllRdPosts(context.Background(), testDeps(srv.Client()), "", RdTarget{Name: "testsub", IsSubreddit: true}, nil)
	if err != nil {
		t.Fatalf("FetchAllRdPosts: %v", err)
	}
	if len(posts) != 1 || posts[0].Data.ID != "j1" {
		t.Fatalf("unexpected posts: %+v", posts)
	}
}
