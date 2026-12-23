package webapi

import (
	"net/http"

	"github.com/sk3y04/provenance-engine/internal/app"
)

// Soulseek domain logic lives in internal/app; this file adapts HTTP and
// keeps DTO aliases aligned with the contract.

type soulseekHealthDTO = app.SoulseekHealthDTO
type soulseekSettingsDTO = app.SoulseekSettingsDTO
type soulseekSettingsInput = app.SoulseekSettingsInput
type soulseekSearchRequest = app.SoulseekSearchRequest
type soulseekSearchResultsDTO = app.SoulseekSearchResultsDTO
type soulseekWatchInput = app.SoulseekWatchInput

func (s *Server) handleSoulseekHealth(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.SoulseekHealth(r.Context())
	if err != nil {
		writeError(w, app.NewError(CodeInternal, err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleGetSoulseekSettings(w http.ResponseWriter, _ *http.Request) {
	out, err := s.app.GetSoulseekSettings()
	if err != nil {
		writeError(w, app.NewError(CodeInternal, err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handlePutSoulseekSettings(w http.ResponseWriter, r *http.Request) {
	in, err := decodeJSON[soulseekSettingsInput](r, defaultBodyLimit)
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := s.app.PutSoulseekSettings(*in)
	if err != nil {
		writeError(w, app.NewError(CodeInternal, err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleSoulseekSearch(w http.ResponseWriter, r *http.Request) {
	req, err := decodeJSON[soulseekSearchRequest](r, defaultBodyLimit)
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := s.app.SoulseekSearch(r.Context(), req.Query, req.Room)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleListSoulseekJobs(w http.ResponseWriter, _ *http.Request) {
	out, err := s.app.ListSoulseekJobs()
	if err != nil {
		writeError(w, app.NewError(CodeInternal, err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCancelSoulseekJob(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.CancelSoulseekJob(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleListSoulseekShares(w http.ResponseWriter, _ *http.Request) {
	out, err := s.app.ListSoulseekShares()
	if err != nil {
		writeError(w, app.NewError(CodeInternal, err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleGetSoulseekWatch(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.app.GetSoulseekWatch())
}

func (s *Server) handlePutSoulseekWatch(w http.ResponseWriter, r *http.Request) {
	in, err := decodeJSON[soulseekWatchInput](r, defaultBodyLimit)
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := s.app.PutSoulseekWatch(*in)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
