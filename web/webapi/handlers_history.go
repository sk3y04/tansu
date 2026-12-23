package webapi

import (
	"net/http"

	"github.com/sk3y04/provenance-engine/internal/app"
)

type historyListDTO = app.HistoryListDTO

func (s *Server) handleListHistory(w http.ResponseWriter, _ *http.Request) {
	out, err := s.app.ListHistory()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleDeleteHistory(w http.ResponseWriter, r *http.Request) {
	if err := s.app.DeleteHistory(r.PathValue("id")); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleClearHistory(w http.ResponseWriter, _ *http.Request) {
	if err := s.app.ClearHistory(); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
