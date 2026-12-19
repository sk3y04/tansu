package extractor

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"

	"github.com/sk3y04/provenance-engine/internal/ratelimit"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Reddit's network security blocks cookie-authenticated requests to the .json
// API from non-browser clients (HTTP 403 with an HTML "blocked by network
// security" page), while the same cookies still unlock the server-rendered
// old.reddit.com HTML pages. This file implements that HTML fallback: it
// parses listing pages into the same rdPost values the JSON path produces, so
// the rest of the pipeline (media extraction, filtering, download) is
// unchanged.

// rdHTMLListingPath is the HTML counterpart of RdTarget.apiPath: the
// server-rendered listing sorted the same way as the JSON feed.
func rdHTMLListingPath(target RdTarget) string {
	if target.IsSubreddit {
		return "/r/" + target.Name + "/new/"
	}
	return "/user/" + target.Name + "/submitted/"
}

// rdGetHTML fetches an old.reddit.com HTML page with the shared retry policy
// and returns the parsed document plus the final URL (after redirects, which
// is how the login wall is detected).
func rdGetHTML(ctx context.Context, d *Deps, cookiesFile, fullURL string, rl *ratelimit.Manager) (*html.Node, string, error) {
	client := d.HTTPClient
	var lastErr error
	for attempt := 1; attempt <= rdMaxAttempts; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, fullURL, nil)
		if err != nil {
			return nil, "", fmt.Errorf("new request: %w", err)
		}
		headers, err := rdHeaders(cookiesFile, "https://www.reddit.com/")
		if err != nil {
			return nil, "", err
		}
		req.Header = headers

		if rl != nil {
			_ = rl.GetLimiter("www.reddit.com").Wait(ctx)
		}

		resp, err := client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, "", fmt.Errorf("http: %w", err)
			}
			lastErr = fmt.Errorf("http: %w", err)
			if attempt == rdMaxAttempts {
				return nil, "", fmt.Errorf("reddit html request failed after %d attempts: %w", attempt, lastErr)
			}
			if err := sleepCtx(ctx, rdRetryBackoff<<min(attempt-1, 3)); err != nil {
				return nil, "", err
			}
			continue
		}

		if resp.StatusCode >= 400 {
			preview, _ := io.ReadAll(io.LimitReader(resp.Body, rdErrorPreviewLimit))
			_ = resp.Body.Close()
			lastErr = rdStatusError{code: resp.StatusCode}
			narratef(ctx, kindInfo, reasonInfo, "", fmt.Sprintf("html status %d", resp.StatusCode), "[reddit] html response: %s\n", sanitizeErrorBody(string(preview)))
			if resp.StatusCode == http.StatusTooManyRequests {
				if err := sleepCtx(ctx, rdMaxRetryBackoff); err != nil {
					return nil, "", err
				}
				continue
			}
			if resp.StatusCode >= 500 && attempt < rdMaxAttempts {
				if err := sleepCtx(ctx, rdRetryBackoff<<min(attempt-1, 3)); err != nil {
					return nil, "", err
				}
				continue
			}
			return nil, "", lastErr
		}

		body, err := io.ReadAll(resp.Body)
		finalURL := resp.Request.URL.String()
		_ = resp.Body.Close()
		if err != nil {
			return nil, "", fmt.Errorf("read html: %w", err)
		}
		doc, err := html.Parse(bytes.NewReader(body))
		if err != nil {
			return nil, "", fmt.Errorf("parse html: %w", err)
		}
		return doc, finalURL, nil
	}
	return nil, "", lastErr
}

// fetchRdListingHTML fetches one HTML listing page and converts it to posts.
// count is the number of posts already collected (old.reddit's pagination
// bookkeeping); after is the t3_ fullname cursor, same as the JSON API.
func fetchRdListingHTML(ctx context.Context, d *Deps, cookiesFile string, target RdTarget, after string, count int, rl *ratelimit.Manager) ([]rdPost, string, error) {
	u, _ := url.Parse(rdAPIBase)
	u.Path = rdHTMLListingPath(target)
	params := url.Values{}
	if count > 0 {
		params.Set("count", strconv.Itoa(count))
	}
	if after != "" {
		params.Set("after", after)
	}
	u.RawQuery = params.Encode()

	doc, finalURL, err := rdGetHTML(ctx, d, cookiesFile, u.String(), rl)
	if err != nil {
		return nil, "", err
	}
	posts, next := parseRdListingHTML(doc)
	if len(posts) == 0 {
		if fu, _ := url.Parse(finalURL); fu != nil && strings.Contains(fu.Path, "/login") {
			return nil, "", fmt.Errorf("reddit: login required for HTML pages (refresh --cookies)")
		}
	}
	return posts, next, nil
}

// rdAttr returns the value of an element attribute, or "".
func rdAttr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// rdHasClass reports whether one of the element's space-separated classes
// matches want.
func rdHasClass(n *html.Node, want string) bool {
	for _, c := range strings.Fields(rdAttr(n, "class")) {
		if c == want {
			return true
		}
	}
	return false
}

// rdWalk calls fn for every element node in the subtree rooted at n.
func rdWalk(n *html.Node, fn func(*html.Node)) {
	if n.Type == html.ElementNode {
		fn(n)
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		rdWalk(c, fn)
	}
}

// rdTextContent concatenates the text nodes under n.
func rdTextContent(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

// parseRdListingHTML extracts the thing divs (posts) and the pagination
// cursor from an old.reddit.com listing document.
func parseRdListingHTML(doc *html.Node) ([]rdPost, string) {
	var posts []rdPost
	next := ""
	rdWalk(doc, func(n *html.Node) {
		if n.DataAtom == atom.Div && rdHasClass(n, "thing") {
			fullname := rdAttr(n, "data-fullname")
			if strings.HasPrefix(fullname, "t3_") {
				posts = append(posts, rdPost{Kind: "t3", Data: rdPostFromThing(n, fullname)})
			}
			return
		}
		if n.DataAtom == atom.A && next == "" {
			for _, rel := range strings.Fields(rdAttr(n, "rel")) {
				if rel == "next" {
					if hu, err := url.Parse(rdAttr(n, "href")); err == nil {
						next = hu.Query().Get("after")
					}
				}
			}
		}
	})
	return posts, next
}

// rdPostFromThing maps a listing thing div's data attributes onto rdPostData.
// Unlike the JSON API, the HTML listing already resolves crossposts to their
// media URL in data-url, so no crosspost_parent_list reconstruction is needed.
func rdPostFromThing(thing *html.Node, fullname string) rdPostData {
	d := rdPostData{
		ID:        strings.TrimPrefix(fullname, "t3_"),
		Name:      fullname,
		Subreddit: rdAttr(thing, "data-subreddit"),
		Author:    rdAttr(thing, "data-author"),
		Permalink: rdAttr(thing, "data-permalink"),
		URL:       rdAttr(thing, "data-url"),
		Domain:    rdAttr(thing, "data-domain"),
		IsGallery: rdAttr(thing, "data-is-gallery") == "true",
	}
	if ts, err := strconv.ParseInt(rdAttr(thing, "data-timestamp"), 10, 64); err == nil {
		d.CreatedUTC = float64(ts) / 1000
	}
	rdWalk(thing, func(n *html.Node) {
		if d.Title == "" && n.DataAtom == atom.A && rdHasClass(n, "title") {
			d.Title = strings.TrimSpace(rdTextContent(n))
		}
	})
	if d.Domain == "v.redd.it" {
		// Route hosted videos through yt-dlp via the post page, exactly like
		// the JSON path does for media.reddit_video.
		d.IsVideo = true
		d.Media = &struct {
			RedditVideo *rdRedditVideo `json:"reddit_video"`
		}{RedditVideo: &rdRedditVideo{}}
		if d.Permalink != "" {
			d.URL = "https://www.reddit.com" + d.Permalink
		}
	}
	return d
}

// rdEnrichHTMLPost fills in what the listing HTML does not carry: gallery
// items (parsed from the post page) and, when includePosts is set, selftext.
// Direct-link posts (i.redd.it, redgifs, imgur, ...) need no enrichment.
func rdEnrichHTMLPost(ctx context.Context, d *Deps, cookiesFile string, p *rdPost, includePosts bool, rl *ratelimit.Manager) error {
	isSelf := strings.HasPrefix(p.Data.Domain, "self.")
	if !p.Data.IsGallery && (!includePosts || !isSelf) {
		return nil
	}
	if p.Data.Permalink == "" {
		return nil
	}
	doc, _, err := rdGetHTML(ctx, d, cookiesFile, rdAPIBase+p.Data.Permalink, rl)
	if err != nil {
		return err
	}
	if p.Data.IsGallery {
		gd, mm := rdGalleryFromDoc(doc)
		if len(gd.Items) > 0 {
			p.Data.GalleryData = gd
			p.Data.MediaMetadata = mm
		}
	}
	if includePosts && isSelf {
		p.Data.SelfText = rdSelfTextFromDoc(doc, p.Data.ID)
	}
	return nil
}

// rdGalleryFromDoc reconstructs gallery_data/media_metadata from a post page.
// The page carries the ordered media ids in data-media-ids and thumbnail URLs
// of the form https://preview.redd.it/<id>.<ext>?...; the full-resolution
// asset is https://i.redd.it/<id>.<ext> (same mapping the JSON API uses).
func rdGalleryFromDoc(doc *html.Node) (*rdGalleryData, map[string]rdMediaMetadata) {
	var ids []string
	exts := map[string]string{}
	rdWalk(doc, func(n *html.Node) {
		if ids == nil {
			if v := rdAttr(n, "data-media-ids"); v != "" {
				for _, id := range strings.Split(v, ",") {
					if id = strings.TrimSpace(id); id != "" {
						ids = append(ids, id)
					}
				}
			}
		}
		if n.DataAtom == atom.Img {
			src := rdAttr(n, "src")
			if !strings.Contains(src, "preview.redd.it/") {
				return
			}
			if su, err := url.Parse(src); err == nil {
				base := path.Base(su.Path)
				ext := path.Ext(base)
				id := strings.TrimSuffix(base, ext)
				if id != "" && ext != "" {
					exts[id] = strings.TrimPrefix(ext, ".")
				}
			}
		}
	})
	gd := &rdGalleryData{}
	mm := map[string]rdMediaMetadata{}
	for _, id := range ids {
		ext := exts[id]
		if ext == "" {
			ext = "jpg"
		}
		gd.Items = append(gd.Items, rdGalleryItem{MediaID: id})
		mm[id] = rdMediaMetadata{
			S: rdMediaMetadataSource{U: "https://i.redd.it/" + id + "." + ext},
			E: ext,
		}
	}
	return gd, mm
}

// rdSelfTextFromDoc extracts the post body text from a post page: the .md
// block inside the post thing's usertext-body. Block elements become line
// breaks so the markdown stays readable.
func rdSelfTextFromDoc(doc *html.Node, postID string) string {
	var body string
	rdWalk(doc, func(n *html.Node) {
		if body != "" || n.DataAtom != atom.Div || rdAttr(n, "id") != "thing_t3_"+postID {
			return
		}
		rdWalk(n, func(m *html.Node) {
			if body != "" || !rdHasClass(m, "usertext-body") {
				return
			}
			rdWalk(m, func(k *html.Node) {
				if body == "" && rdHasClass(k, "md") {
					body = strings.TrimSpace(rdRenderBlockText(k))
				}
			})
		})
	})
	return body
}

// rdRenderBlockText renders an HTML subtree as plain text, inserting newlines
// at block boundaries and <br>.
func rdRenderBlockText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			return
		}
		if n.Type != html.ElementNode {
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c)
			}
			return
		}
		block := false
		switch n.DataAtom {
		case atom.Br:
			b.WriteString("\n")
			return
		case atom.P, atom.Div, atom.Li, atom.Pre, atom.Blockquote,
			atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
			block = true
		}
		if block {
			b.WriteString("\n")
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		if block {
			b.WriteString("\n")
		}
	}
	walk(n)
	return b.String()
}
