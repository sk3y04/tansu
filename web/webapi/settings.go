package webapi

import (
	"errors"
	"io"
	"net/http"

	"github.com/sk3y04/provenance-engine/internal/app"
)

// A typed, curated view of the server's download configuration. Domain
// validation and mutation live in internal/app; this file only handles HTTP
// body limits and decoding.

type settingsDTO = app.SettingsDTO

func (s *Server) handleGetSettings(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.app.SettingsView())
}

func (s *Server) handlePatchSettings(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, defaultBodyLimit))
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, &APIError{Code: CodePayloadTooLarge, Message: "request body too large", Status: http.StatusRequestEntityTooLarge})
			return
		}
		writeError(w, &APIError{Code: CodeInvalidJSON, Message: "malformed request body", Status: http.StatusBadRequest})
		return
	}
	out, err := s.app.PatchSettings(body)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
