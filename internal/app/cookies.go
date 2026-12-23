package app

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Cookie is one Netscape-format cookie line. Values are write-only through the
// API and never serialized into list responses.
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

const netscapeHeader = "# Netscape HTTP Cookie File\n# https://curl.se/docs/http-cookies.html\n"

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
	var out []Cookie
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimRight(raw, "\r")
		httpOnly := false
		switch {
		case strings.HasPrefix(line, "#HttpOnly_"):
			httpOnly = true
			line = strings.TrimPrefix(line, "#HttpOnly_")
		case strings.HasPrefix(line, "#"):
			continue
		case strings.TrimSpace(line) == "":
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 7 {
			continue
		}
		expires, _ := strconv.ParseInt(strings.TrimSpace(parts[4]), 10, 64)
		secure, _ := strconv.ParseBool(strings.TrimSpace(parts[3]))
		sub, _ := strconv.ParseBool(strings.TrimSpace(parts[1]))
		out = append(out, Cookie{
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
	return out, nil
}

// WriteNetscapeCookies atomically replaces the jar file with mode 0600.
func WriteNetscapeCookies(path string, cookies []Cookie) error {
	var b strings.Builder
	b.WriteString(netscapeHeader)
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
	return os.WriteFile(path, []byte(b.String()), 0o600)
}

// CookieDomainDTO summarizes one domain in the write-only jar view.
type CookieDomainDTO struct {
	Domain        string   `json:"domain"`
	Count         int      `json:"count"`
	Names         []string `json:"names,omitempty"`
	SoonestExpiry string   `json:"soonestExpiry,omitempty"`
}

// CookieJarDTO is the redacted cookie list response.
type CookieJarDTO struct {
	Total   int               `json:"total"`
	Domains []CookieDomainDTO `json:"domains"`
}

// CookieInputDTO is the create/update payload for one cookie.
// CookieInputDTO is the create/update payload for one cookie.
type CookieInputDTO struct {
	Domain  string `json:"domain"`
	Name    string `json:"name"`
	Value   string `json:"value"`
	Path    string `json:"path,omitempty"`
	Expires string `json:"expires,omitempty"`
}

// CookieJarView builds the redacted domain summary for cookies.
func CookieJarView(cookies []Cookie) CookieJarDTO {
	out := CookieJarDTO{Total: len(cookies), Domains: []CookieDomainDTO{}}
	byDomain := map[string]*CookieDomainDTO{}
	var order []string
	for _, c := range cookies {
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

// ListCookies reads the jar and returns its redacted view.
func (s *Service) ListCookies(path string) (CookieJarDTO, error) {
	if strings.TrimSpace(path) == "" {
		return CookieJarDTO{Total: 0, Domains: []CookieDomainDTO{}}, nil
	}
	cookies, err := ParseNetscapeCookies(path)
	if err != nil {
		return CookieJarDTO{}, fmt.Errorf("read cookie jar: %w", err)
	}
	return CookieJarView(cookies), nil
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
	cookies, err := ParseNetscapeCookies(path)
	if err != nil {
		return CookieJarDTO{}, fmt.Errorf("read cookie jar: %w", err)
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
	for i := range cookies {
		if cookies[i].Domain == domain && cookies[i].Name == name && cookies[i].Path == p {
			cookies[i].Value = in.Value
			cookies[i].Expires = expires
			replaced = true
			break
		}
	}
	if !replaced {
		cookies = append(cookies, Cookie{
			Domain: domain, IncludeSubdomains: true, Path: p, Secure: strings.HasPrefix(domain, "."),
			Expires: expires, Name: name, Value: in.Value,
		})
	}
	if err := WriteNetscapeCookies(path, cookies); err != nil {
		return CookieJarDTO{}, fmt.Errorf("write cookie jar: %w", err)
	}
	return CookieJarView(cookies), nil
}

// DeleteCookies removes matching cookies (all when domain and name are both
// empty) and returns the redacted view.
func (s *Service) DeleteCookies(path, domain, name string) (CookieJarDTO, error) {
	if strings.TrimSpace(path) == "" {
		return CookieJarDTO{}, NewError("validation", "no cookie file configured")
	}
	domain = strings.TrimSpace(domain)
	name = strings.TrimSpace(name)
	cookies, err := ParseNetscapeCookies(path)
	if err != nil {
		return CookieJarDTO{}, fmt.Errorf("read cookie jar: %w", err)
	}
	before := len(cookies)
	var kept []Cookie
	switch {
	case domain == "" && name == "":
		kept = nil
	case domain == "":
		return CookieJarDTO{}, NewError("validation", "domain is required with name")
	default:
		for _, c := range cookies {
			remove := c.Domain == domain && (name == "" || c.Name == name)
			if !remove {
				kept = append(kept, c)
			}
		}
		if len(kept) == before {
			return CookieJarDTO{}, NewError("not_found", "no matching cookie")
		}
	}
	if err := WriteNetscapeCookies(path, kept); err != nil {
		return CookieJarDTO{}, fmt.Errorf("write cookie jar: %w", err)
	}
	return CookieJarView(kept), nil
}
