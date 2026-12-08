package server

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/JustinTDCT/CineVault/internal/updates"
)

// Updates is the update check (admins): whether GitHub's main branch has
// commits this build doesn't.
type Updates struct {
	Status      func(ctx context.Context, force bool) updates.Status
	SetChecking func(ctx context.Context, on bool) error
}

func (s *Server) routeUpdates(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/settings/updates", s.getUpdates)
	mux.HandleFunc("POST /api/settings/updates/check", s.checkUpdates)
	mux.HandleFunc("PUT /api/settings/updates", s.putUpdates)
}

// getUpdates is GET /api/settings/updates: the last answer, GitHub asked
// again when it's more than 10 minutes old. The web app calls it on each
// page load.
func (s *Server) getUpdates(w http.ResponseWriter, r *http.Request) {
	if s.opt.Updates == nil {
		writeError(w, http.StatusNotFound, "Update checks aren't available on this server")
		return
	}
	writeJSON(w, http.StatusOK, s.opt.Updates.Status(r.Context(), false))
}

// checkUpdates is POST /api/settings/updates/check: Check now.
func (s *Server) checkUpdates(w http.ResponseWriter, r *http.Request) {
	if s.opt.Updates == nil {
		writeError(w, http.StatusNotFound, "Update checks aren't available on this server")
		return
	}
	writeJSON(w, http.StatusOK, s.opt.Updates.Status(r.Context(), true))
}

// putUpdates is PUT /api/settings/updates {"checking": bool}.
func (s *Server) putUpdates(w http.ResponseWriter, r *http.Request) {
	if s.opt.Updates == nil || s.opt.Updates.SetChecking == nil {
		writeError(w, http.StatusNotFound, "Update checks aren't available on this server")
		return
	}
	var body struct {
		Checking *bool `json:"checking"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil || body.Checking == nil {
		writeError(w, http.StatusBadRequest, `Send {"checking": true} or false.`)
		return
	}
	if err := s.opt.Updates.SetChecking(r.Context(), *body.Checking); err != nil {
		s.internalError(w, "save the update setting", err)
		return
	}
	writeJSON(w, http.StatusOK, s.opt.Updates.Status(r.Context(), false))
}
