// Package cookies parses Netscape cookie exports and resolves either a single
// cookie file or a directory of site-scoped cookie files into the cookies a
// request needs.
package cookies

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sk3y04/tansu/internal/atomicfile"
)

const (
	netscapeHeader = "# Netscape HTTP Cookie File\n# https://curl.se/docs/http-cookies.html\n"
	sitePrefix     = "# tansu-site:"
)

// Cookie is one Netscape-format cookie line. Values are write-only through the
// HTTP API and never serialized into redacted summaries.
type Cookie struct {
	Domain            string
	IncludeSubdomains bool
	Path              string
	Secure            bool
	Expires           int64
	Name              string
	Value             string
	HTTPOnly          bool
}

// Parsed is the result of parsing one Netscape cookie export. SiteExplicit
// reports whether the file carried a "# tansu-site:" header (its value may be
// empty for "all"), while Site is the normalized effective scope.
type Parsed struct {
	Cookies      []Cookie
	Site         string
	SiteExplicit bool
}

// File is one cookie export on disk together with its resolved site scope.
type File struct {
	Path         string
	Name         string
	Cookies      []Cookie
	Site         string
	SiteExplicit bool
}

// ScopeHeader returns the value to persist in a "# tansu-site:" header, or an
// empty string when the file should keep inferring scope from its filename.
func (f File) ScopeHeader() string {
	if !f.SiteExplicit {
		return ""
	}
	if f.Site == "" {
		return "all"
	}
	return f.Site
}

// siteAliases maps friendly filename/site prefixes to the cookie domains they
// scope. Domains may also be used directly as a scope.
var siteAliases = map[string][]string{
	"reddit":     {"reddit.com"},
	"instagram":  {"instagram.com"},
	"ig":         {"instagram.com"},
	"insta":      {"instagram.com"},
	"twitter":    {"x.com", "twitter.com"},
	"x":          {"x.com", "twitter.com"},
	"youtube":    {"youtube.com", "youtu.be"},
	"yt":         {"youtube.com"},
	"tiktok":     {"tiktok.com"},
	"facebook":   {"facebook.com"},
	"patreon":    {"patreon.com"},
	"twitch":     {"twitch.tv"},
	"vimeo":      {"vimeo.com"},
	"soundcloud": {"soundcloud.com"},
	"pinterest":  {"pinterest.com"},
	"tumblr":     {"tumblr.com"},
	"snapchat":   {"snapchat.com"},
	"linkedin":   {"linkedin.com"},
	"imgur":      {"imgur.com"},
}

var canonicalAlias = map[string]string{
	"ig":    "instagram",
	"insta": "instagram",
	"x":     "twitter",
	"yt":    "youtube",
}

// domainAlias lets a filename like x.com_cookies.txt also cover twitter.com
// (and vice versa) because the two hostnames name the same service.
var domainAlias = map[string]string{
	"reddit.com":     "reddit",
	"instagram.com":  "instagram",
	"x.com":          "twitter",
	"twitter.com":    "twitter",
	"youtube.com":    "youtube",
	"youtu.be":       "youtube",
	"tiktok.com":     "tiktok",
	"facebook.com":   "facebook",
	"patreon.com":    "patreon",
	"twitch.tv":      "twitch",
	"vimeo.com":      "vimeo",
	"soundcloud.com": "soundcloud",
	"pinterest.com":  "pinterest",
	"tumblr.com":     "tumblr",
	"snapchat.com":   "snapchat",
	"linkedin.com":   "linkedin",
	"imgur.com":      "imgur",
}

// Parse decodes Netscape cookie lines. Blank lines, ordinary comments,
// malformed lines and unrelated comments are skipped; #HttpOnly_ prefixes are
// preserved as HTTP-only cookies.
func Parse(data []byte) Parsed {
	var out Parsed
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimRight(raw, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		lower := strings.ToLower(strings.TrimSpace(line))
		if strings.HasPrefix(lower, sitePrefix) {
			value := strings.TrimSpace(strings.TrimPrefix(lower, sitePrefix))
			out.SiteExplicit = true
			if value == "all" || value == "*" {
				out.Site = ""
			} else {
				out.Site = strings.TrimPrefix(strings.TrimPrefix(value, "www."), ".")
			}
			continue
		}
		httpOnly := false
		switch {
		case strings.HasPrefix(line, "#HttpOnly_"):
			httpOnly = true
			line = strings.TrimPrefix(line, "#HttpOnly_")
		case strings.HasPrefix(line, "#"):
			continue
		}
		parts := strings.SplitN(line, "\t", 7)
		if len(parts) < 7 {
			continue
		}
		expires, _ := strconv.ParseInt(strings.TrimSpace(parts[4]), 10, 64)
		secure, _ := strconv.ParseBool(strings.TrimSpace(parts[3]))
		sub, _ := strconv.ParseBool(strings.TrimSpace(parts[1]))
		out.Cookies = append(out.Cookies, Cookie{
			Domain:            parts[0],
			IncludeSubdomains: sub,
			Path:              parts[2],
			Secure:            secure,
			Expires:           expires,
			Name:              parts[5],
			Value:             parts[6],
			HTTPOnly:          httpOnly,
		})
	}
	return out
}

// ReadFile reads and parses one cookie export file.
func ReadFile(path string) (File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return File{}, err
	}
	parsed := Parse(data)
	name := filepath.Base(path)
	site := parsed.Site
	if !parsed.SiteExplicit {
		site = InferSite(name)
	}
	return File{
		Path:         path,
		Name:         name,
		Cookies:      parsed.Cookies,
		Site:         site,
		SiteExplicit: parsed.SiteExplicit,
	}, nil
}

// IsDirectory reports whether path names a cookie directory. A missing path
// without a file extension is treated as a directory so a server-configured
// directory can be created on first upload.
func IsDirectory(path string) bool {
	info, err := os.Stat(path)
	if err == nil {
		return info.IsDir()
	}
	return filepath.Ext(path) == ""
}

// Files lists the cookie exports at path. A single configured file is treated
// as an unscoped override even if its filename resembles a site. A directory
// contributes every non-hidden regular file, sorted by name with generic jars
// first so site-scoped duplicates take precedence.
func Files(path string) ([]File, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		f, err := ReadFile(path)
		if err != nil {
			return nil, err
		}
		f.Site = ""
		f.SiteExplicit = false
		return []File{f}, nil
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	var out []File
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") || entry.IsDir() {
			continue
		}
		f, err := ReadFile(filepath.Join(path, name))
		if err != nil {
			continue
		}
		if len(f.Cookies) == 0 {
			continue
		}
		out = append(out, f)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if (out[i].Site == "") != (out[j].Site == "") {
			return out[i].Site == ""
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// ReadAll returns every cookie in a file or directory without host filtering.
func ReadAll(path string) ([]Cookie, error) {
	if strings.TrimSpace(path) == "" {
		return nil, nil
	}
	files, err := Files(path)
	if err != nil {
		return nil, err
	}
	var out []Cookie
	for _, f := range files {
		out = append(out, f.Cookies...)
	}
	return out, nil
}

// ReadForHosts returns non-expired cookies from files whose site scope applies
// to one of hosts, filtering individual cookies by RFC 6265 domain-match.
func ReadForHosts(path string, hosts ...string) ([]Cookie, error) {
	if strings.TrimSpace(path) == "" {
		return nil, nil
	}
	files, err := Files(path)
	if err != nil {
		return nil, err
	}
	now := time.Now().Unix()
	var out []Cookie
	for _, f := range files {
		if f.Site != "" && !siteMatchesAnyHost(f.Site, hosts) {
			continue
		}
		for _, ck := range f.Cookies {
			if ck.Expires > 0 && ck.Expires < now {
				continue
			}
			if len(hosts) > 0 && !DomainMatchesAnyHost(ck.Domain, hosts) {
				continue
			}
			out = append(out, ck)
		}
	}
	return out, nil
}

// ResolveForHost returns a concrete cookie file path for a request to host.
// A single file is passed through unchanged. A directory is scoped by filename
// (or # tansu-site header) and, when several files apply, merged into a
// temporary 0600 file whose cleanup function removes it. No applicable files
// yields an empty path.
func ResolveForHost(path, host string) (string, func(), error) {
	noop := func() {}
	if strings.TrimSpace(path) == "" {
		return "", noop, nil
	}
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) && !IsDirectory(path) {
			return path, noop, nil
		}
		return "", noop, err
	}
	if !info.IsDir() {
		return path, noop, nil
	}
	files, err := Files(path)
	if err != nil {
		return "", noop, err
	}
	var selected []File
	for _, f := range files {
		if f.Site != "" && !SiteMatchesHost(f.Site, host) {
			continue
		}
		selected = append(selected, f)
	}
	if len(selected) == 0 {
		return "", noop, nil
	}
	if len(selected) == 1 {
		return selected[0].Path, noop, nil
	}
	var merged []Cookie
	for _, f := range selected {
		merged = append(merged, f.Cookies...)
	}
	tmp, err := os.CreateTemp("", "tansu-cookies-*.txt")
	if err != nil {
		return "", noop, fmt.Errorf("create merged cookie file: %w", err)
	}
	name := tmp.Name()
	if _, err := tmp.Write(Encode(merged, "")); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return "", noop, fmt.Errorf("write merged cookie file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return "", noop, fmt.Errorf("close merged cookie file: %w", err)
	}
	return name, func() { _ = os.Remove(name) }, nil
}

// Encode renders cookies in Netscape format. A non-empty scopeHeader writes a
// "# tansu-site:" comment that keeps site scoping independent of the filename.
func Encode(cookies []Cookie, scopeHeader string) []byte {
	var b strings.Builder
	b.WriteString(netscapeHeader)
	if scopeHeader = strings.TrimSpace(scopeHeader); scopeHeader != "" {
		b.WriteString(sitePrefix + " " + scopeHeader + "\n")
	}
	for _, c := range cookies {
		prefix := ""
		if c.HTTPOnly {
			prefix = "#HttpOnly_"
		}
		sub := "FALSE"
		if c.IncludeSubdomains {
			sub = "TRUE"
		}
		sec := "FALSE"
		if c.Secure {
			sec = "TRUE"
		}
		expires := strconv.FormatInt(c.Expires, 10)
		_, _ = b.WriteString(prefix + strings.Join([]string{
			c.Domain, sub, c.Path, sec, expires, c.Name, c.Value,
		}, "\t") + "\n")
	}
	return []byte(b.String())
}

// WriteFile atomically replaces a cookie export with mode 0600.
func WriteFile(path string, cookies []Cookie, scopeHeader string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("mkdir: %w", err)
	}
	return atomicfile.WriteFile(path, Encode(cookies, scopeHeader), 0o600)
}

// InferSite extracts a site or domain scope from a cookie filename such as
// "reddit.txt", "instagram-cookies.txt" or "x.com_cookies.txt".
func InferSite(filename string) string {
	base := filepath.Base(filename)
	lowerBase := strings.ToLower(strings.TrimSpace(base))
	if ext := filepath.Ext(lowerBase); ext == ".txt" || ext == ".cookies" || ext == ".cookie" {
		base = strings.TrimSuffix(base, filepath.Ext(base))
	}
	base = strings.ToLower(strings.TrimSpace(base))
	if base == "" || base == "cookies" || base == "cookie" {
		return ""
	}
	normalized := strings.NewReplacer("_", " ", "-", " ").Replace(base)
	for _, token := range strings.Fields(normalized) {
		token = strings.Trim(token, ".")
		if token == "" {
			continue
		}
		token = strings.TrimPrefix(token, "www.")
		if token == "cookies" || token == "cookie" || token == "export" ||
			token == "backup" || token == "session" || token == "auth" || token == "jar" {
			continue
		}
		if _, ok := siteAliases[token]; ok {
			if canonical, ok := canonicalAlias[token]; ok {
				return canonical
			}
			return token
		}
		if looksLikeDomain(token) {
			return token
		}
		if idx := strings.Index(token, "."); idx > 0 {
			head := token[:idx]
			if _, ok := siteAliases[head]; ok {
				if canonical, ok := canonicalAlias[head]; ok {
					return canonical
				}
				return head
			}
		}
	}
	return ""
}

func looksLikeDomain(token string) bool {
	if !strings.Contains(token, ".") {
		return false
	}
	for _, label := range strings.Split(token, ".") {
		if label == "" || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
		for _, r := range label {
			if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
				return false
			}
		}
	}
	return true
}

// SiteMatchesHost reports whether a site alias or domain scope applies to host.
func SiteMatchesHost(site, host string) bool {
	site = normalizeSite(site)
	if site == "" || site == "all" || site == "*" {
		return true
	}
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if host == "" {
		return false
	}
	if alias, ok := domainAlias[site]; ok {
		site = alias
	}
	if domains, ok := siteAliases[site]; ok {
		for _, domain := range domains {
			if HostMatchesDomain(host, domain) {
				return true
			}
		}
		return false
	}
	return HostMatchesDomain(host, site)
}

func siteMatchesAnyHost(site string, hosts []string) bool {
	for _, host := range hosts {
		if SiteMatchesHost(site, host) {
			return true
		}
	}
	return false
}

// NormalizeSite validates and canonicalizes an explicit site scope. Empty and
// "all"/"*" are accepted as unscoped.
func NormalizeSite(site string) (string, error) {
	site = normalizeSite(site)
	if site == "" || site == "all" || site == "*" {
		return "", nil
	}
	if canonical, ok := canonicalAlias[site]; ok {
		site = canonical
	}
	if len(site) > 255 {
		return "", fmt.Errorf("site scope is too long")
	}
	if _, ok := siteAliases[site]; ok {
		return site, nil
	}
	if !looksLikeDomain(site) && !isSiteWord(site) {
		return "", fmt.Errorf("invalid site scope %q", site)
	}
	return site, nil
}

func normalizeSite(site string) string {
	site = strings.ToLower(strings.TrimSpace(site))
	site = strings.TrimPrefix(site, "www.")
	return strings.Trim(site, ".")
}

func isSiteWord(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' && r != '_' {
			return false
		}
	}
	return true
}

// DomainMatchesAnyHost reports whether a cookie domain applies to any host.
func DomainMatchesAnyHost(domain string, hosts []string) bool {
	d := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(domain)), ".")
	if d == "" {
		return false
	}
	for _, host := range hosts {
		if HostMatchesDomain(host, d) {
			return true
		}
	}
	return false
}

// HostMatchesDomain reports whether host is domain or a subdomain of it.
func HostMatchesDomain(host, domain string) bool {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	domain = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(domain), "."))
	if host == "" || domain == "" {
		return false
	}
	return host == domain || strings.HasSuffix(host, "."+domain)
}
