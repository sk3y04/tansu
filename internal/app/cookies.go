package app

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/sk3y04/tansu/internal/cookies"
)

// Cookie is one Netscape-format cookie line. Values are write-only through the
// API and never serialized into list responses.
type Cookie = cookies.Cookie

// ParseNetscapeCookies reads a Netscape cookies.txt file. A missing file is an
// empty jar.
func ParseNetscapeCookies(path string) ([]Cookie, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	return cookies.Parse(data).Cookies, nil
}

// WriteNetscapeCookies atomically replaces the jar file with mode 0600.
func WriteNetscapeCookies(path string, cks []Cookie) error {
	return cookies.WriteFile(path, cks, "")
}

// CookieDomainDTO summarizes one domain in the write-only jar view.
type CookieDomainDTO struct {
	Domain        string   `json:"domain"`
	Count         int      `json:"count"`
	Names         []string `json:"names,omitempty"`
	SoonestExpiry string   `json:"soonestExpiry,omitempty"`
}

// CookieJarFileDTO is the redacted view of one cookie file.
type CookieJarFileDTO struct {
	Name    string            `json:"name"`
	Site    string            `json:"site,omitempty"`
	Total   int               `json:"total"`
	Domains []CookieDomainDTO `json:"domains"`
}

// CookieJarDTO is the redacted cookie list response.
type CookieJarDTO struct {
	Total   int                `json:"total"`
	Domains []CookieDomainDTO  `json:"domains"`
	Jars    []CookieJarFileDTO `json:"jars"`
}

// CookieInputDTO is the create/update payload for one cookie.
type CookieInputDTO struct {
	Domain  string `json:"domain"`
	Name    string `json:"name"`
	Value   string `json:"value"`
	Path    string `json:"path,omitempty"`
	Expires string `json:"expires,omitempty"`
	Jar     string `json:"jar,omitempty"`
}

// CookieImport is one imported Netscape export destined for a jar file.
type CookieImport struct {
	Name    string
	Site    string
	Content []byte
}

// CookieJarView builds the redacted domain summary for cookies.
func CookieJarView(cks []Cookie) CookieJarDTO {
	out := CookieJarDTO{Total: len(cks), Domains: []CookieDomainDTO{}, Jars: []CookieJarFileDTO{}}
	byDomain := map[string]*CookieDomainDTO{}
	var order []string
	for _, c := range cks {
		d, ok := byDomain[c.Domain]
		if !ok {
			d = &CookieDomainDTO{Domain: c.Domain, Names: []string{}}
			byDomain[c.Domain] = d
			order = append(order, c.Domain)
		}
		d.Count++
		d.Names = append(d.Names, c.Name)
		if c.Expires > 0 {
			t := time.Unix(c.Expires, 0).UTC()
			if d.SoonestExpiry == "" || t.Before(parseTime(d.SoonestExpiry)) {
				d.SoonestExpiry = formatTimeUTC(t)
			}
		}
	}
	sort.Strings(order)
	for _, domain := range order {
		out.Domains = append(out.Domains, *byDomain[domain])
	}
	return out
}

func parseTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return t
}

type cookieEntry struct {
	Name        string
	Path        string
	Site        string
	ScopeHeader string
	Cookies     []Cookie
}

func loadCookieEntries(path string) (bool, []cookieEntry, error) {
	isDir := cookies.IsDirectory(path)
	if !isDir {
		f, err := cookies.ReadFile(path)
		if err != nil {
			if os.IsNotExist(err) {
				return false, nil, nil
			}
			return false, nil, err
		}
		return false, []cookieEntry{{
			Name:        f.Name,
			Path:        f.Path,
			Site:        f.Site,
			ScopeHeader: f.ScopeHeader(),
			Cookies:     f.Cookies,
		}}, nil
	}
	dirEntries, err := os.ReadDir(path)
	if err != nil {
		if os.IsNotExist(err) {
			return true, nil, nil
		}
		return true, nil, err
	}
	var entries []cookieEntry
	for _, de := range dirEntries {
		name := de.Name()
		if strings.HasPrefix(name, ".") || de.IsDir() {
			continue
		}
		f, rerr := cookies.ReadFile(filepath.Join(path, name))
		if rerr != nil {
			continue
		}
		entries = append(entries, cookieEntry{
			Name:        f.Name,
			Path:        f.Path,
			Site:        f.Site,
			ScopeHeader: f.ScopeHeader(),
			Cookies:     f.Cookies,
		})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })
	return true, entries, nil
}

func buildCookieJar(entries []cookieEntry) CookieJarDTO {
	out := CookieJarDTO{Total: 0, Domains: []CookieDomainDTO{}, Jars: []CookieJarFileDTO{}}
	var all []Cookie
	for _, e := range entries {
		view := CookieJarView(e.Cookies)
		out.Jars = append(out.Jars, CookieJarFileDTO{
			Name:    e.Name,
			Site:    e.Site,
			Total:   view.Total,
			Domains: view.Domains,
		})
		all = append(all, e.Cookies...)
	}
	agg := CookieJarView(all)
	out.Total = agg.Total
	out.Domains = agg.Domains
	return out
}

func emptyCookieJar() CookieJarDTO {
	return CookieJarDTO{Total: 0, Domains: []CookieDomainDTO{}, Jars: []CookieJarFileDTO{}}
}

// ListCookies reads the jar or cookie directory and returns its redacted view.
func (s *Service) ListCookies(path string) (CookieJarDTO, error) {
	if strings.TrimSpace(path) == "" {
		return emptyCookieJar(), nil
	}
	_, entries, err := loadCookieEntries(path)
	if err != nil {
		return CookieJarDTO{}, fmt.Errorf("read cookie jar: %w", err)
	}
	return buildCookieJar(entries), nil
}

// SetCookie inserts or replaces one cookie and returns the redacted view.
func (s *Service) SetCookie(path string, in CookieInputDTO) (CookieJarDTO, error) {
	if strings.TrimSpace(path) == "" {
		return CookieJarDTO{}, NewError("validation", "no cookie file configured")
	}
	domain := strings.TrimSpace(in.Domain)
	name := strings.TrimSpace(in.Name)
	if domain == "" || name == "" {
		return CookieJarDTO{}, NewError("validation", "domain and name are required")
	}
	jar := strings.TrimSpace(in.Jar)
	target := path
	scopeHeader := ""
	if cookies.IsDirectory(path) {
		jarName := jar
		if jarName == "" {
			jarName = "cookies.txt"
		}
		safe, err := safeJarName(jarName)
		if err != nil {
			return CookieJarDTO{}, err
		}
		target = filepath.Join(path, safe)
	} else if jar != "" {
		safe, err := safeJarName(jar)
		if err != nil {
			return CookieJarDTO{}, err
		}
		if safe != filepath.Base(path) {
			return CookieJarDTO{}, NewError("validation", "separate cookie files require a cookie directory (pass a directory to --cookies)")
		}
	}

	cks, err := ParseNetscapeCookies(target)
	if err != nil {
		return CookieJarDTO{}, fmt.Errorf("read cookie jar: %w", err)
	}
	if existing, rerr := cookies.ReadFile(target); rerr == nil && existing.SiteExplicit {
		scopeHeader = existing.ScopeHeader()
	}
	var expires int64
	if strings.TrimSpace(in.Expires) != "" {
		t, terr := time.Parse(time.RFC3339, strings.TrimSpace(in.Expires))
		if terr != nil {
			return CookieJarDTO{}, NewError("validation", "expires must be an RFC3339 timestamp")
		}
		expires = t.Unix()
	}
	p := in.Path
	if p == "" {
		p = "/"
	}
	replaced := false
	for i := range cks {
		if cks[i].Domain == domain && cks[i].Name == name && cks[i].Path == p {
			cks[i].Value = in.Value
			cks[i].Expires = expires
			replaced = true
			break
		}
	}
	if !replaced {
		cks = append(cks, Cookie{
			Domain: domain, IncludeSubdomains: true, Path: p, Secure: strings.HasPrefix(domain, "."),
			Expires: expires, Name: name, Value: in.Value,
		})
	}
	if err := cookies.WriteFile(target, cks, scopeHeader); err != nil {
		return CookieJarDTO{}, fmt.Errorf("write cookie jar: %w", err)
	}
	return s.ListCookies(path)
}

// ImportCookies saves a Netscape cookie export into the configured jar or
// cookie directory. Filenames are arbitrary; the optional site field stores an
// explicit scope header so a custom filename still stays site-specific.
func (s *Service) ImportCookies(path string, in CookieImport) (CookieJarDTO, error) {
	if strings.TrimSpace(path) == "" {
		return CookieJarDTO{}, NewError("validation", "no cookie file configured")
	}
	parsed := cookies.Parse(in.Content)
	if len(parsed.Cookies) == 0 {
		return CookieJarDTO{}, NewError("validation", "no valid Netscape cookies found")
	}
	scopeHeader := ""
	requestedSite := strings.TrimSpace(in.Site)
	normalizedSite := ""
	if requestedSite != "" {
		norm, err := cookies.NormalizeSite(requestedSite)
		if err != nil {
			return CookieJarDTO{}, NewError("validation", err.Error())
		}
		normalizedSite = norm
		if norm == "" {
			scopeHeader = "all"
		} else {
			scopeHeader = norm
		}
	} else if parsed.SiteExplicit {
		if parsed.Site == "" {
			scopeHeader = "all"
		} else {
			scopeHeader = parsed.Site
		}
	}

	target := path
	if cookies.IsDirectory(path) {
		jarName := strings.TrimSpace(in.Name)
		if jarName == "" {
			if normalizedSite != "" {
				jarName = normalizedSite + ".txt"
			} else {
				jarName = "cookies.txt"
			}
		}
		safe, err := safeJarName(jarName)
		if err != nil {
			return CookieJarDTO{}, err
		}
		target = filepath.Join(path, safe)
	} else if strings.TrimSpace(in.Name) != "" {
		safe, err := safeJarName(in.Name)
		if err != nil {
			return CookieJarDTO{}, err
		}
		if safe != filepath.Base(path) {
			return CookieJarDTO{}, NewError("validation", "separate cookie files require a cookie directory (pass a directory to --cookies)")
		}
	}
	if scopeHeader == "" {
		if existing, err := cookies.ReadFile(target); err == nil && existing.SiteExplicit {
			scopeHeader = existing.ScopeHeader()
		}
	}
	if err := cookies.WriteFile(target, parsed.Cookies, scopeHeader); err != nil {
		return CookieJarDTO{}, fmt.Errorf("write cookie jar: %w", err)
	}
	return s.ListCookies(path)
}

func safeJarName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || strings.HasPrefix(name, ".") {
		return "", NewError("validation", "cookie jar filename is required")
	}
	if strings.ContainsAny(name, `/\`) || strings.ContainsRune(name, 0) {
		return "", NewError("validation", "cookie jar filename must not contain path separators")
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return "", NewError("validation", "cookie jar filename contains control characters")
		}
	}
	if len(name) > 200 {
		return "", NewError("validation", "cookie jar filename is too long")
	}
	if filepath.Ext(name) == "" {
		name += ".txt"
	}
	return name, nil
}

// DeleteCookies removes matching cookies (all when domain and name are both
// empty) from every jar and returns the redacted view.
func (s *Service) DeleteCookies(path, domain, name string) (CookieJarDTO, error) {
	if strings.TrimSpace(path) == "" {
		return CookieJarDTO{}, NewError("validation", "no cookie file configured")
	}
	if !cookies.IsDirectory(path) {
		if _, err := deleteCookiesFile(path, domain, name); err != nil {
			return CookieJarDTO{}, err
		}
		return s.ListCookies(path)
	}
	_, entries, err := loadCookieEntries(path)
	if err != nil {
		return CookieJarDTO{}, fmt.Errorf("read cookie jar: %w", err)
	}
	domain = strings.TrimSpace(domain)
	name = strings.TrimSpace(name)
	if domain == "" && name != "" {
		return CookieJarDTO{}, NewError("validation", "domain is required with name")
	}
	changed := false
	for _, e := range entries {
		if domain == "" && name == "" {
			if err := cookies.WriteFile(e.Path, nil, e.ScopeHeader); err != nil {
				return CookieJarDTO{}, fmt.Errorf("write cookie jar: %w", err)
			}
			changed = true
			continue
		}
		didChange, derr := deleteCookiesFile(e.Path, domain, name)
		if derr != nil {
			return CookieJarDTO{}, derr
		}
		changed = changed || didChange
	}
	if domain != "" && !changed {
		return CookieJarDTO{}, NewError("not_found", "no matching cookie")
	}
	return s.ListCookies(path)
}

// DeleteCookiesFromJar removes matching cookies from one named jar.
func (s *Service) DeleteCookiesFromJar(path, jar, domain, name string) (CookieJarDTO, error) {
	if strings.TrimSpace(path) == "" {
		return CookieJarDTO{}, NewError("validation", "no cookie file configured")
	}
	if strings.TrimSpace(jar) == "" {
		return s.DeleteCookies(path, domain, name)
	}
	safe, err := safeJarName(jar)
	if err != nil {
		return CookieJarDTO{}, err
	}
	if !cookies.IsDirectory(path) {
		if safe != filepath.Base(path) {
			return CookieJarDTO{}, NewError("not_found", "no such cookie jar")
		}
		if _, derr := deleteCookiesFile(path, domain, name); derr != nil {
			return CookieJarDTO{}, derr
		}
		return s.ListCookies(path)
	}
	target := filepath.Join(path, safe)
	if _, statErr := os.Stat(target); statErr != nil {
		return CookieJarDTO{}, NewError("not_found", "no such cookie jar")
	}
	if _, derr := deleteCookiesFile(target, domain, name); derr != nil {
		return CookieJarDTO{}, derr
	}
	return s.ListCookies(path)
}

// DeleteCookieJar removes one cookie file and returns the remaining jar view.
func (s *Service) DeleteCookieJar(path, name string) (CookieJarDTO, error) {
	if strings.TrimSpace(path) == "" {
		return CookieJarDTO{}, NewError("validation", "no cookie file configured")
	}
	safe, err := safeJarName(name)
	if err != nil {
		return CookieJarDTO{}, err
	}
	target := path
	if cookies.IsDirectory(path) {
		target = filepath.Join(path, safe)
	} else if safe != filepath.Base(path) {
		return CookieJarDTO{}, NewError("not_found", "no such cookie jar")
	}
	if info, statErr := os.Stat(target); statErr != nil || info.IsDir() {
		return CookieJarDTO{}, NewError("not_found", "no such cookie jar")
	}
	if err := os.Remove(target); err != nil {
		return CookieJarDTO{}, fmt.Errorf("remove cookie jar: %w", err)
	}
	return s.ListCookies(path)
}

func deleteCookiesFile(path, domain, name string) (bool, error) {
	domain = strings.TrimSpace(domain)
	name = strings.TrimSpace(name)
	if domain == "" && name != "" {
		return false, NewError("validation", "domain is required with name")
	}
	cks, err := ParseNetscapeCookies(path)
	if err != nil {
		return false, fmt.Errorf("read cookie jar: %w", err)
	}
	scopeHeader := ""
	existed := false
	if existing, rerr := cookies.ReadFile(path); rerr == nil {
		existed = true
		if existing.SiteExplicit {
			scopeHeader = existing.ScopeHeader()
		}
	}
	before := len(cks)
	var kept []Cookie
	switch {
	case domain == "" && name == "":
		kept = nil
	case domain == "":
		return false, NewError("validation", "domain is required with name")
	default:
		for _, c := range cks {
			remove := c.Domain == domain && (name == "" || c.Name == name)
			if !remove {
				kept = append(kept, c)
			}
		}
		if len(kept) == before {
			return false, NewError("not_found", "no matching cookie")
		}
	}
	if err := cookies.WriteFile(path, kept, scopeHeader); err != nil {
		return false, fmt.Errorf("write cookie jar: %w", err)
	}
	return !existed || len(kept) != before, nil
}
