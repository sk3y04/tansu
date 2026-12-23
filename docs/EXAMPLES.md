# Examples

Real-world cookbook for common use cases.

## Twitter / X

### Download all media from a profile (authenticated)

```bash
tansu grab --cookies cookies.txt https://x.com/artist
```

Cookies are **required** for Twitter/X. Use a browser extension to export `cookies.txt` (see [`docs/COOKIES.md`](COOKIES.md)).

### Only download videos, limit to 20 posts

```bash
tansu grab --cookies cookies.txt https://x.com/artist --include mp4 --limit 20
```

### Download photos only, no videos

```bash
tansu grab --cookies cookies.txt https://x.com/artist --include jpg,png --exclude mp4
```

### Download posts as markdown alongside media

```bash
tansu grab --cookies cookies.txt --include-posts https://x.com/artist
```

Creates `twitter/artist/posts/{tweet_id}.md` for each tweet with text, links, and metadata.

### Download media from one post

```bash
# A status URL resolves exactly that post; it never walks the author timeline.
tansu grab --cookies cookies.txt https://x.com/artist/status/1234567890123456789
tansu grab --cookies cookies.txt https://x.com/artist/status/1234567890123456789/video/1
```

Trailing `/video/1` and `/photo/1` segments are ignored, and `x.com/i/status/<id>`
works when the URL carries no username.

### Download media from a hashtag search (authenticated)

```bash
# x:#tag is the recommended canonical syntax; bare #tag must be quoted
# because an unquoted '#' starts a shell comment.
tansu grab --cookies cookies.txt 'x:#golang'
tansu grab --cookies cookies.txt '#golang' --limit 500
tansu grab --cookies cookies.txt \
    'https://x.com/hashtag/golang' \
    --include-posts
```

This searches X with the account in your cookie file using the **Latest**
timeline, restricted to posts with native media, and downloads every accessible
photo, video, and animated GIF. Output lands under:

```
twitter/hashtags/golang/
├── images/{post-id}_{index}.jpg
├── videos/{post-id}_{index}.mp4
└── posts/{post-id}.md          ← only with --include-posts
```

`--limit N` caps discovered search posts (0 = unlimited, the default). Broad
hashtags are rate-limited by X, so a limit is strongly recommended.

Search is best-effort and only returns posts visible to the authenticated
account and indexed by X. Deleted, protected, withheld, inaccessible, and
omitted results cannot be downloaded.

### Sync a hashtag incrementally

```bash
tansu collect add golang 'x:#golang' \
    --cookies cookies.txt \
    --limit 500 \
    --include-posts

tansu collect sync golang
```

Equivalent spellings (`#golang`, `x:#golang`, the hashtag URL) are
stored as the canonical `x:#golang` identity, and each sync downloads only
posts that are not already recorded.

---

## Instagram

### Download all media from a profile

```bash
tansu grab --cookies cookies.txt https://www.instagram.com/username/
```

Cookies are **required** for Instagram. The `sessionid` cookie authenticates API requests. Export `cookies.txt` from your browser (see [`docs/COOKIES.md`](COOKIES.md)).

### Download a single reel or post

```bash
tansu grab --cookies cookies.txt https://www.instagram.com/reel/SHORTCODE/
tansu grab --cookies cookies.txt https://www.instagram.com/p/SHORTCODE/
```

### Download stories

```bash
tansu grab --cookies cookies.txt https://www.instagram.com/stories/username/
```

### Only download videos (no images)

```bash
tansu grab --cookies cookies.txt https://www.instagram.com/username/ --include mp4
```

### Download posts as markdown alongside media

```bash
tansu grab --cookies cookies.txt --include-posts https://www.instagram.com/username/
```

Creates `instagram/username/posts/{shortcode}.md` for each post with captions, timestamps, and source links.

### Limit to recent 20 posts

```bash
tansu grab --cookies cookies.txt --limit 20 https://www.instagram.com/username/
```

### Preview before downloading

```bash
tansu scan --cookies cookies.txt https://www.instagram.com/username/
tansu scan --cookies cookies.txt --json https://www.instagram.com/username/ > scan.json
```

### Resumable large archive

```bash
tansu grab --cookies cookies.txt --session ig-archive https://www.instagram.com/username/
# ... interrupt with Ctrl+C ...
tansu status ig-archive
tansu resume ig-archive
```

---

## Reddit

### Download all media from a user

```bash
tansu grab --cookies cookies.txt https://www.reddit.com/user/username/submitted
```

### Download all media from a subreddit

```bash
tansu grab --cookies cookies.txt https://www.reddit.com/r/subreddit
```

### Subreddit with OAuth for higher rate limits

```bash
export REDDIT_CLIENT_ID="your-id"
export REDDIT_CLIENT_SECRET="your-secret"
tansu grab https://www.reddit.com/r/dataisbeautiful
```

### Only images, exclude videos

```bash
tansu grab --cookies cookies.txt https://www.reddit.com/r/wallpapers --include jpg,png --exclude mp4,webm
```

### Download posts as markdown alongside media

```bash
tansu grab --cookies cookies.txt --include-posts https://www.reddit.com/r/programming
```

### Download posts with comments

```bash
tansu grab --cookies cookies.txt --include-posts --include-comments --max-comments 50 https://www.reddit.com/r/programming
```

Fetches Reddit comments via `{permalink}.json`, bounded to 50 comments per post. Comment text flows into archive search.

---

## YouTube

### Download a single video

```bash
tansu grab https://www.youtube.com/watch?v=dQw4w9WgXcQ
```

### Download an entire playlist

```bash
tansu grab https://www.youtube.com/playlist?list=PLABC123...
```

### Audio-only playlist (mp3)

```bash
tansu grab --audio-only https://www.youtube.com/playlist?list=PLABC123...
```

### Limit to 720p for space savings

```bash
tansu grab --quality 720 https://www.youtube.com/watch?v=...
```

### Flat output layout (all files in one directory)

```bash
tansu grab --layout flat https://www.youtube.com/playlist?list=PLABC123...
```

### Date-based output layout

```bash
tansu grab --layout date https://www.youtube.com/playlist?list=PLABC123...
```

Creates: `2025-07/Video Title.mp4`, `2025-08/Another Video.mp4`

### Custom filename template

```bash
tansu grab \
  --filename-template "%(extractor)s/%(uploader)s/%(upload_date>%Y-%m-%d)s - %(title)s.%(ext)s" \
  https://www.youtube.com/watch?v=...
```

---

## Patreon

### Download a locked post with cookies

```bash
tansu grab --cookies cookies.txt https://www.patreon.com/posts/some-post-12345678
```

### Use browser cookies directly (no export needed)

```bash
tansu grab --cookies-from-browser chrome https://www.patreon.com/posts/some-post-12345678
```

### Batch from a file

```bash
# urls.txt
# Lines starting with # are comments
https://www.patreon.com/posts/post-1
https://www.youtube.com/watch?v=video1
https://www.youtube.com/watch?v=video2

tansu grab --cookies cookies.txt --batch urls.txt
```

---

## Batch Processing

### Download from a URL list

```bash
# urls.txt (one URL per line, # for comments)
https://x.com/artist1
https://x.com/artist2
https://www.reddit.com/user/user1/submitted
https://www.youtube.com/playlist?list=PL...

tansu grab --cookies cookies.txt --concurrency 8 --batch urls.txt
```

Batch URLs use parallel worker pools. Twitter/Reddit URLs are dispatched sequentially (their extractors handle parallelism internally).

### Combine positional URLs with batch

```bash
tansu grab --batch extra-urls.txt https://x.com/main-user
```

### Large batch with session for resume

```bash
tansu grab --session huge-batch --concurrency 16 --batch 5000-urls.txt
```

---

## Watch Subscriptions

### Set up recurring downloads

```bash
tansu watch add my-artist https://x.com/artist --cookies cookies.txt --include mp4 --limit 20
tansu watch add daily-wallpapers https://www.reddit.com/r/wallpapers --cookies cookies.txt
tansu watch add weekly-playlist https://www.youtube.com/playlist?list=PL... --audio-only
```

### View your subscriptions

```bash
tansu watch list
```

### Run one subscription

```bash
tansu watch run my-artist
```

### Run all subscriptions

```bash
tansu watch run
```

### Cron job for daily sync

```bash
# Run every morning at 6 AM
0 6 * * * /usr/local/bin/tansu watch run >> ~/tansu.log 2>&1
```

Each run only downloads **new** content (URL archives skip previously downloaded files).

---

## Sessions

### Session workflow

```bash
# Start a large session
tansu grab --session my-session --batch 1000-urls.txt --concurrency 8

# Check progress (from another terminal)
tansu status my-session

# Resume after interruption
tansu resume my-session

# Retry only failures
tansu retry-failed my-session

# Export session data
tansu sessions export my-session /tmp/backup.json

# Get failed URLs to investigate
tansu sessions failed my-session failed.txt

# Clean up when done
tansu sessions clean my-session
```

### List all sessions

```bash
tansu sessions list
```

---

## Collect & Tansu

### Subscribe to sources (once, then sync incrementally)

```bash
# Reddit subreddit
tansu collect add wallpapers "https://reddit.com/r/wallpapers" \
  --cookies cookies.txt --output ~/Media/Reddit --limit 1000 --include-posts

# Twitter/X profile
tansu collect add my-artist "https://x.com/artist" \
  --cookies cookies.txt --include-posts --limit 100

# Instagram profile
tansu collect add photographer "https://www.instagram.com/username/" \
  --cookies cookies.txt --include-posts

# YouTube playlist
tansu collect add lectures "https://www.youtube.com/playlist?list=PL..." --audio-only
```

### Sync — incremental, only new content each run

```bash
tansu collect sync wallpapers
tansu collect sync my-artist --record
tansu collect sync              # sync all collections at once
```

### Incremental subreddit sync with capture manifests

```bash
tansu collect add wallpapers "https://reddit.com/r/wallpapers" \
  --output ~/Media/Reddit/Wallpapers \
  --limit 1000 \
  --include-posts

tansu collect sync wallpapers --record
```

Writes capture manifests to `~/Media/Reddit/Wallpapers/.tansu/` with SHA-256 hashes for every downloaded file.

### Verify capture integrity

```bash
tansu manifest verify ~/Media/Reddit/Wallpapers
```

Reads every `items/*.json` in `.tansu/`, computes SHA-256 of referenced files on disk, reports mismatches or missing files.

### Inspect a capture manifest

```bash
tansu manifest show ~/Media/Reddit/Wallpapers/.tansu/runs/2026-07-26T230000Z.json
```

Pretty-prints the full capture manifest JSON  -  source URL, site, output dir, options, and per-item metadata.

### Daily cron sync

```bash
0 6 * * * /usr/local/bin/tansu collect sync wallpapers --record >> ~/tansu.log 2>&1
```

Only downloads new wallpapers each day. Capture manifests accumulate per-sync run.

### Run as a daemon with --every

```bash
# Sync every 6 hours until stopped
tansu collect sync wallpapers --every 6h
```

---

## Archive & Import

### Archive collected content to vault

```bash
# Download + record manifests
tansu collect sync wallpapers --record
# Copy into immutable vault
tansu archive collection wallpapers --collection saved-media --vault ~/Vault
```

### Import a web page directly to vault (no grab/collect needed)

```bash
tansu archive import-web https://docs.docker.com/compose/ --collection docker-docs
tansu archive import-web https://docs.docker.com/compose/ --collection docker-docs --max-pages 50
```

### Import a PDF, Git repo, or API spec

```bash
tansu archive import-pdf ./rfc9110.pdf --collection rfcs
tansu archive import-git https://github.com/org/repo --ref main --collection vendor-docs
tansu archive import-openapi ./openapi.yaml --collection internal-api
```

### Specify Chrome/Chromium path

```bash
tansu archive import-web https://example.com --collection my-docs --chrome-path /usr/bin/brave-browser
```

---

## TUI Workflow

### Interactive download

```bash
tansu tui
# Main menu → "New grab"
# Paste URL, configure options, Ctrl+S to start
```

### Scan and pick (download only what you want)

```bash
tansu tui
# Main menu → "Scan & pick"
# Paste URL, wait for scan, space to select/deselect items, enter to download
```

### Resume an interrupted session

```bash
tansu tui
# Main menu → "Sessions"
# Navigate to session, press r to resume
```

---

## Quality and Formats

### Video quality levels

```bash
tansu grab --quality 1080 URL   # Max 1080p
tansu grab --quality 720 URL    # Max 720p
tansu grab --quality 480 URL    # Max 480p
tansu grab --quality best URL   # Highest available (default)
```

### Audio only for music/playlists

```bash
tansu grab --audio-only URL
```

Outputs MP3 at 320kbps. Requires ffmpeg.

### Extension filtering

```bash
tansu grab --include mp4,jpg URL        # Only MP4 and JPG
tansu grab --exclude webp,gif URL       # Skip WebP and GIF
```

---

## Speed Control

```bash
tansu grab --speed-limit 5MB URL       # Cap at 5 MB/s
tansu grab --speed-limit 500KB URL      # Cap at 500 KB/s
tansu grab --concurrency 2 URL          # Fewer parallel downloads
```

---

## Troubleshooting

See [TROUBLESHOOTING.md](TROUBLESHOOTING.md) for common issues and solutions.


