package webapi

import (
	"errors"
	"io"
	"mime"
	"net/http"
	pathpkg "path"
	"strings"

	"github.com/sk3y04/tansu/internal/app"
)

// Values are write-only — GET reports counts and names per domain, never a
// value. The jar is the file or directory the extractors read
// (SessionConfig.CookiesFile), so a cookie set or imported here is used by a
// subsequent grab. Domain logic lives in internal/app; this file only adapts
// HTTP.

type cookieJarDTO = app.CookieJarDTO
type cookieInputDTO = app.CookieInputDTO

const maxCookieImportBytes int64 = 4 << 20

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
	if isMultipartCookieRequest(r) {
		s.handleImportCookies(w, r)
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

func isMultipartCookieRequest(r *http.Request) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && strings.EqualFold(mediaType, "multipart/form-data")
}

func isJSONCookieRequest(r *http.Request) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && strings.EqualFold(mediaType, "application/json")
}

type cookieImportRequest struct {
	Content string `json:"content"`
	Name    string `json:"name,omitempty"`
	Site    string `json:"site,omitempty"`
}

// handleImportCookies imports a Netscape cookie file upload or pasted export.
// It accepts multipart/form-data (file or content fields) and JSON content.
func (s *Server) handleImportCookies(w http.ResponseWriter, r *http.Request) {
	path := s.cookieJarPath()
	if path == "" {
		writeError(w, app.NewError(CodeValidation, "no cookie file configured"))
		return
	}
	var (
		in      app.CookieImport
		payload []byte
	)
	switch {
	case isMultipartCookieRequest(r):
		r.Body = http.MaxBytesReader(w, r.Body, maxCookieImportBytes)
		// G120: the multipart body is bounded by maxCookieImportBytes; larger
		// uploads fail closed with 413.
		//nolint:gosec // G120: upload size is bounded by the contract cap.
		if err := r.ParseMultipartForm(maxCookieImportBytes); err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				writeError(w, &APIError{Code: CodePayloadTooLarge, Message: "cookie file too large", Status: http.StatusRequestEntityTooLarge})
				return
			}
			writeError(w, &APIError{Code: CodeValidation, Message: "invalid multipart form", Status: http.StatusBadRequest})
			return
		}
		if r.MultipartForm != nil {
			defer func() { _ = r.MultipartForm.RemoveAll() }()
		}
		in.Name = strings.TrimSpace(r.FormValue("name"))
		in.Site = strings.TrimSpace(r.FormValue("site"))
		if f, fh, err := r.FormFile("file"); err == nil {
			defer func() { _ = f.Close() }()
			data, rerr := io.ReadAll(io.LimitReader(f, maxCookieImportBytes+1))
			if rerr != nil {
				writeError(w, app.NewError(CodeInternal, "read cookie upload"))
				return
			}
			if int64(len(data)) > maxCookieImportBytes {
				writeError(w, &APIError{Code: CodePayloadTooLarge, Message: "cookie file too large", Status: http.StatusRequestEntityTooLarge})
				return
			}
			payload = data
			if in.Name == "" {
				in.Name = baseUploadName(fh.Filename)
			}
		} else {
			payload = []byte(r.FormValue("content"))
		}
	case isJSONCookieRequest(r):
		req, err := decodeJSON[cookieImportRequest](r, defaultBodyLimit)
		if err != nil {
			writeError(w, err)
			return
		}
		in.Name = strings.TrimSpace(req.Name)
		in.Site = strings.TrimSpace(req.Site)
		payload = []byte(req.Content)
	default:
		writeError(w, &APIError{Code: CodeValidation, Message: "expected multipart/form-data or application/json", Status: http.StatusBadRequest})
		return
	}
	if len(strings.TrimSpace(string(payload))) == 0 {
		writeError(w, app.NewError("validation", "a cookie file or content is required"))
		return
	}
	in.Content = payload
	jar, err := s.app.ImportCookies(path, in)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, jar)
}

func baseUploadName(name string) string {
	name = strings.ReplaceAll(strings.TrimSpace(name), "\\", "/")
	base := pathpkg.Base(name)
	if base == "." || base == "/" {
		return ""
	}
	return base
}

func (s *Server) handleDeleteCookie(w http.ResponseWriter, r *http.Request) {
	path := s.cookieJarPath()
	if path == "" {
		writeError(w, app.NewError(CodeValidation, "no cookie file configured"))
		return
	}
	q := r.URL.Query()
	jar, err := s.app.DeleteCookiesFromJar(path, q.Get("jar"), q.Get("domain"), q.Get("name"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, jar)
}

func (s *Server) handleDeleteCookieJar(w http.ResponseWriter, r *http.Request) {
	path := s.cookieJarPath()
	if path == "" {
		writeError(w, app.NewError(CodeValidation, "no cookie file configured"))
		return
	}
	jar, err := s.app.DeleteCookieJar(path, r.PathValue("name"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, jar)
}
