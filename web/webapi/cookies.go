package webapi

import (
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Cookies (M5): a Netscape cookie-jar CRUD surface. Values are write-only — GET
// reports counts and names per domain, never a value. The jar is the same file
// the extractors read (SessionConfig.CookiesFile), so a cookie set here is used
// by a subsequent grab.

type netscapeCookie struct {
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

func parseNetscapeCookies(path string) ([]netscapeCookie, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []netscapeCookie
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
		out = append(out, netscapeCookie{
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

func writeNetscapeCookies(path string, cookies []netscapeCookie) error {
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

type cookieDomainDTO struct {
	Domain        string   `json:"domain"`
	Count         int      `json:"count"`
	Names         []string `json:"names,omitempty"`
	SoonestExpiry string   `json:"soonestExpiry,omitempty"`
}

type cookieJarDTO struct {
	Total   int               `json:"total"`
	Domains []cookieDomainDTO `json:"domains"`
}

type cookieInputDTO struct {
	Domain  string `json:"domain"`
	Name    string `json:"name"`
	Value   string `json:"value"`
	Path    string `json:"path,omitempty"`
	Expires string `json:"expires,omitempty"`
}

// cookieJarPath is the configured cookie file, or "" when none is configured.
func (s *Server) cookieJarPath() string {
	return strings.TrimSpace(s.cfg.SessionConfig.CookiesFile)
}

func (s *Server) cookieJar(cookies []netscapeCookie) cookieJarDTO {
	out := cookieJarDTO{Total: len(cookies), Domains: []cookieDomainDTO{}}
	byDomain := map[string]*cookieDomainDTO{}
	var order []string
	for _, c := range cookies {
		d, ok := byDomain[c.Domain]
		if !ok {
			d = &cookieDomainDTO{Domain: c.Domain, Names: []string{}}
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

func (s *Server) handleListCookies(w http.ResponseWriter, _ *http.Request) {
	cookies, err := parseNetscapeCookies(s.cookieJarPath())
	if err != nil {
		writeError(w, internalErr("read cookie jar: "+err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, s.cookieJar(cookies))
}

func (s *Server) handleSetCookie(w http.ResponseWriter, r *http.Request) {
	path := s.cookieJarPath()
	if path == "" {
		writeError(w, &APIError{Code: CodeValidation, Message: "no cookie file configured", Status: http.StatusBadRequest})
		return
	}
	in, err := decodeJSON[cookieInputDTO](r, defaultBodyLimit)
	if err != nil {
		writeError(w, err)
		return
	}
	domain := strings.TrimSpace(in.Domain)
	name := strings.TrimSpace(in.Name)
	if domain == "" || name == "" {
		writeError(w, &APIError{Code: CodeValidation, Message: "domain and name are required", Status: http.StatusBadRequest})
		return
	}
	cookies, err := parseNetscapeCookies(path)
	if err != nil {
		writeError(w, internalErr("read cookie jar: "+err.Error()))
		return
	}
	var expires int64
	if strings.TrimSpace(in.Expires) != "" {
		t, terr := time.Parse(time.RFC3339, strings.TrimSpace(in.Expires))
		if terr != nil {
			writeError(w, &APIError{Code: CodeValidation, Message: "expires must be an RFC3339 timestamp", Status: http.StatusBadRequest})
			return
		}
		expires = t.Unix()
	}
	p := in.Path
	if p == "" {
		p = "/"
	}
	// Replace an existing cookie with the same (domain, name, path); otherwise
	// append.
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
		cookies = append(cookies, netscapeCookie{
			Domain: domain, IncludeSubdomains: true, Path: p, Secure: strings.HasPrefix(domain, "."),
			Expires: expires, Name: name, Value: in.Value,
		})
	}
	if err := writeNetscapeCookies(path, cookies); err != nil {
		writeError(w, internalErr("write cookie jar: "+err.Error()))
		return
	}
	writeJSON(w, http.StatusCreated, s.cookieJar(cookies))
}

func (s *Server) handleDeleteCookie(w http.ResponseWriter, r *http.Request) {
	path := s.cookieJarPath()
	if path == "" {
		writeError(w, &APIError{Code: CodeValidation, Message: "no cookie file configured", Status: http.StatusBadRequest})
		return
	}
	q := r.URL.Query()
	domain := strings.TrimSpace(q.Get("domain"))
	name := strings.TrimSpace(q.Get("name"))
	cookies, err := parseNetscapeCookies(path)
	if err != nil {
		writeError(w, internalErr("read cookie jar: "+err.Error()))
		return
	}
	before := len(cookies)
	var kept []netscapeCookie
	if domain == "" && name == "" {
		// No filter clears the whole jar.
		kept = nil
	} else if domain == "" {
		writeError(w, &APIError{Code: CodeValidation, Message: "domain is required with name", Status: http.StatusBadRequest})
		return
	} else {
		for _, c := range cookies {
			remove := c.Domain == domain && (name == "" || c.Name == name)
			if !remove {
				kept = append(kept, c)
			}
		}
		if len(kept) == before {
			writeError(w, &APIError{Code: CodeNotFound, Message: "no matching cookie", Status: http.StatusNotFound})
			return
		}
	}
	if err := writeNetscapeCookies(path, kept); err != nil {
		writeError(w, internalErr("write cookie jar: "+err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, s.cookieJar(kept))
}
