# Cookies & Authentication

How authentication works across tansu's extractors.

## Two cookie mechanisms

| Mechanism | Flag | Extractor support |
|-----------|------|-------------------|
| **Netscape cookies.txt** | `--cookies <file-or-directory>` | yt-dlp, Twitter, Reddit, Instagram, Browser (chromedp) |
| **Browser cookie extraction** | `--cookies-from-browser <name>` | yt-dlp only |

They can be mixed: `--cookies-from-browser chrome` for yt-dlp sites + `--cookies cookies.txt` for Twitter/Reddit/Instagram native extractors.

`--cookies` also accepts a directory. Each file inside may have any name
(`reddit.txt`, `instagram-cookies.txt`, `my-export.txt`, ...) and can be
scoped to one site or domain. See [Per-site cookie files](#per-site-cookie-files-and-directories).

---

## Netscape cookies.txt

The recommended method. Export a `cookies.txt` file from your browser, then pass it with `-c` / `--cookies`.

### Browser extensions

| Browser | Extension |
|---------|-----------|
| Chrome / Edge | [Get cookies.txt LOCALLY](https://chromewebstore.google.com/detail/get-cookiestxt-locally/cclelndahbckbenkjhflpdbgdldlbecc) |
| Firefox | [cookies.txt](https://addons.mozilla.org/en-US/firefox/addon/cookies-txt/) |

### Usage

```bash
tansu grab --cookies cookies.txt https://x.com/<user>
tansu grab --cookies cookies.txt https://www.reddit.com/user/<user>
tansu grab --cookies cookies.txt https://www.instagram.com/<user>/
tansu grab --cookies cookies.txt https://www.patreon.com/posts/...
```

### Per-site cookie files and directories

A single export often carries unrelated cookies, and one site may need a
different account or refresh cadence. Put separate exports in one directory
and pass the directory to `--cookies`:

```text
cookies/
  cookies.txt              # unscoped fallback (all sites)
  reddit.txt               # scoped to reddit.com
  instagram-cookies.txt    # scoped to instagram.com
  x.com_cookies.txt        # scoped to x.com / twitter.com
  my-custom-name.txt       # unscoped unless it has a scope header
```

```bash
tansu grab --cookies ~/.config/tansu/cookies https://www.reddit.com/r/wallpapers
tansu grab --cookies ~/.config/tansu/cookies https://www.instagram.com/<user>/
tansu cookies ~/.config/tansu/cookies
```

How a directory is resolved per request:

- Every unscoped file applies to every site.
- A file is scoped when its filename infers a site (`reddit.txt`,
  `instagram-cookies.txt`, `ig.txt`, `x.com_cookies.txt`, ...). Tokens like
  `cookies`, `cookie`, `export`, `backup`, `session`, `auth`, and `jar` are
  ignored while inferring.
- Any filename can carry an explicit scope in a harmless Netscape comment:
  `# tansu-site: reddit`. `# tansu-site: all` forces an unscoped jar even when
  the filename looks site-specific.
- Files scoped to other sites are not selected for the request. When several
  jars apply, they are merged into a short-lived `0600` Netscape file for that
  request and removed afterward.
- Cookie domains are always enforced as well: a `.reddit.com` cookie is never
  sent to `instagram.com`, even inside an unscoped `cookies.txt`.

The Web UI's **Cookies** view manages the same directory. Use **Add / Import
→ Import file** to upload a Netscape export with its own filename (or paste
an export), optionally set a site scope, and remove individual jars. With
`tansu serve --data-dir <dir>` the managed directory defaults to
`<data-dir>/cookies/`; a legacy `<data-dir>/cookies.txt` is migrated into it
on startup. Docker Compose persists it in the `tansu-cookies` volume.

### How each extractor uses the file

#### yt-dlp

Passed directly: `yt-dlp --cookies cookies.txt <url>`. For a cookie directory, the jars applying to the request host are merged into a temporary `0600` file for the run.

#### Twitter/X extractor

The file (or matching jars) is loaded into memory; cookies are sent as the `Cookie` HTTP header on every GraphQL request, filtered to `x.com`/`twitter.com`. Specifically, the `ct0` cookie is extracted as the CSRF token (`x-csrf-token` header). The `auth_token` cookie is required for authentication.

If `cookiesFile` is empty, the Twitter extractor returns an error: `"cookies file is required for Twitter/X"`.

#### Reddit extractor

The file (or matching jars) is loaded and sent as the `Cookie` header on API requests, filtered to Reddit hosts. Reddit works unauthenticated but has lower rate limits (~10 req/min vs ~60 req/min with OAuth). Cookies provide session-based auth without needing OAuth credentials.

#### Instagram extractor

The file (or matching jars) is loaded into memory; cookies are sent as the `Cookie` HTTP header on every API request, filtered to Instagram hosts. The `sessionid` cookie is required for authentication. The `csrftoken` cookie is extracted as the CSRF token (`X-CSRFToken` header). Profile scans use these cookies and the tokens embedded in the profile page to paginate older posts through Instagram's web GraphQL endpoint.

If `cookiesFile` is empty, the Instagram extractor returns an error: `"cookies file is required for Instagram"`.

#### Browser extractor (chromedp)

Cookies are injected into the headless Chrome instance via `network.SetCookie` before navigating to the page. This allows the browser to load authenticated content.

---

## Cookie file format

Netscape format, one cookie per line:

```
# Netscape HTTP Cookie File
.example.com	TRUE	/	FALSE	1740899999	name	value
```

Lines starting with `#HttpOnly_` are parsed as HTTP-only cookies (prefix stripped). Blank lines and `#`-comment lines (without the HttpOnly prefix) are skipped. A `# tansu-site: reddit` comment may scope the file to a site or domain (see [Per-site cookie files and directories](#per-site-cookie-files-and-directories)).

### Format fields

```
domain  flag  path  secure  expiration  name  value
```

| Field | Description |
|-------|-------------|
| `domain` | Cookie domain (e.g. `.x.com`) |
| `flag` | `TRUE` or `FALSE` - subdomain match |
| `path` | Cookie path (e.g. `/`) |
| `secure` | `TRUE` or `FALSE` |
| `expiration` | Unix timestamp (seconds) |
| `name` | Cookie name |
| `value` | Cookie value |

Parsing, directory resolution and host filtering live in `internal/cookies` and are shared by all extracts and the Web UI cookie endpoints.

---

## Browser cookie extraction (`--cookies-from-browser`)

yt-dlp has built-in support for reading cookies directly from browser profile databases. This eliminates the need to manually export `cookies.txt`.

```bash
tansu grab --cookies-from-browser chrome https://www.patreon.com/posts/...
tansu grab --cookies-from-browser firefox https://www.youtube.com/watch?v=...
```

### Supported browsers

- `chrome` (Google Chrome)
- `chromium` (Chromium)
- `edge` (Microsoft Edge)
- `firefox` (Mozilla Firefox)
- `brave` (Brave Browser)
- `opera` (Opera)
- `vivaldi` (Vivaldi)

### When to use each method

| Method | Use when |
|--------|----------|
| `--cookies` | You need cookies for Twitter/Reddit/Instagram native extracts, or you want a file or directory shared across extractors |
| `--cookies-from-browser` | You only need yt-dlp sites (YouTube, Patreon, etc.) and don't want to export files |
| Both | yt-dlp via `--cookies-from-browser chrome`, Twitter/Reddit via `--cookies cookies.txt` or a cookie directory |

---

## Cookie injection paths

```
┌─────────────────────────────────────────────────────┐
│                  `--cookies cookies.txt`             │
│                                                     │
│  ┌──────────┐  ┌──────────┐  ┌──────────┐          │
│  │ yt-dlp   │  │  Twitter │  │  Reddit │           │
│  │          │  │Extractor │  │Extractor│           │
│  │--cookies │  │          │  │          │          │
│  │  <file>  │  │ Cookie   │  │ Cookie   │          │
│  │          │  │ header   │  │ header   │          │
│  └──────────┘  └──────────┘  └──────────┘          │
│          │                                             │
│  ┌───────┴──────┐                                     │
│  │   Chromedp   │                                     │
│  │              │                                     │
│  │ network.     │                                     │
│  │ SetCookie()  │                                     │
│  └──────────────┘                                     │
│                                                     │
├─────────────────────────────────────────────────────┤
│            `--cookies-from-browser <name>`           │
│                                                     │
│  ┌──────────┐                                       │
│  │ yt-dlp   │                                       │
│  │          │                                       │
│  │--cookies-│                                       │
│  │ from-    │                                       │
│  │ browser  │                                       │
│  └──────────┘                                       │
└─────────────────────────────────────────────────────┘
```

---

## Twitter/X authentication details

### Required cookies

For the Twitter/X extractor to work, the cookies file must contain:

- `auth_token` - the account's authentication token (required to make authenticated API calls)
- `ct0` - the CSRF token

Without `auth_token`, the extractor cannot make GraphQL requests.

### Guest token fallback

If no cookies are provided, the extractor cannot authenticate (an `auth_token` cookie is required for user timeline access). The guest bearer token is obtained from `TWITTER_BEARER_TOKEN` env var, refreshed at runtime from X.com's web client JS, or falls back to a built-in public guest token.

---

## Reddit OAuth2

### Unauthenticated access

Reddit returns JSON data without authentication, but rate limits are tight (~10 requests/minute).

### OAuth2

Set `REDDIT_CLIENT_ID` and `REDDIT_CLIENT_SECRET` for Basic auth. This increases limits to ~60 requests/minute.

```bash
export REDDIT_CLIENT_ID="your-client-id"
export REDDIT_CLIENT_SECRET="your-client-secret"
export REDDIT_OAUTH_TOKEN="pre-fetched-token"  # optional, takes precedence
```

The OAuth token is sent as the `Authorization` header: `Basic base64(client_id:client_secret)`.

### Cookie-based auth

Session cookies (from `cookies.txt`) also work for browsing Reddit content, providing authenticated rate limits without OAuth setup.
