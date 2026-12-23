package webapi

import (
	"net/http"
	"strings"

	"github.com/sk3y04/provenance-engine/internal/app"
)

// Values are write-only — GET reports counts and names per domain, never a
// value. The jar is the same file the extractors read (SessionConfig.CookiesFile),
// so a cookie set here is used by a subsequent grab. Domain logic lives in
// internal/app; this file only adapts HTTP.

type cookieJarDTO = app.CookieJarDTO
type cookieInputDTO = app.CookieInputDTO

func (s *Server) cookieJarPath() string {
	return strings.TrimSpace(s.cfg.SessionConfig.CookiesFile)
}

func (s *Server) handleListCookies(w http.ResponseWriter, _ *http.Request) {
	jar, err := s.app.ListCookies(s.cookieJarPath())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, jar)
}

func (s *Server) handleSetCookie(w http.ResponseWriter, r *http.Request) {
	path := s.cookieJarPath()
	if path == "" {
		writeError(w, app.NewError(CodeValidation, "no cookie file configured"))
		return
	}
	in, err := decodeJSON[cookieInputDTO](r, defaultBodyLimit)
	if err != nil {
		writeError(w, err)
		return
	}
	jar, err := s.app.SetCookie(path, *in)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, jar)
}

func (s *Server) handleDeleteCookie(w http.ResponseWriter, r *http.Request) {
	path := s.cookieJarPath()
	if path == "" {
		writeError(w, app.NewError(CodeValidation, "no cookie file configured"))
		return
	}
	q := r.URL.Query()
	jar, err := s.app.DeleteCookies(path, q.Get("domain"), q.Get("name"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, jar)
}
