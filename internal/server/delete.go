package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// deleteLibrary is DELETE /api/libraries/{id}: the library goes with its
// titles and everything under them. The files on disk aren't touched.
// Body (optional): {"keep": {"details", "art", "progress", "overlays"}};
// nothing is kept without it.
func (s *Server) deleteLibrary(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.library(w, r)
	if !ok {
		return
	}
	var req struct {
		Keep catalog.Keep `json:"keep"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, `request body must be JSON like {"keep": {"details": true}}`)
		return
	}
	// Not while a scan or match is writing to it; ones still waiting are dropped.
	if s.dropQueuedJobs(lib.ID) {
		writeError(w, http.StatusConflict, lib.Name+" is being scanned or matched; stop it or try again when it finishes")
		return
	}

	res, err := s.opt.Libraries.DeleteLibrary(r.Context(), lib.ID, req.Keep)
	if errors.Is(err, catalog.ErrNotFound) {
		writeError(w, http.StatusNotFound, "library not found")
		return
	}
	if err != nil {
		s.internalError(w, "delete library", err)
		return
	}
	s.opt.Log.Info("library deleted", "library", lib.Name, "titles", res.Titles, "kept", res.Kept, "kept_overlays", res.KeptOverlays)
	writeJSON(w, http.StatusOK, res)
}

// kept is GET /api/kept: what deleted libraries left waiting for their files.
func (s *Server) kept(w http.ResponseWriter, r *http.Request) {
	k, err := s.opt.Libraries.Kept(r.Context())
	if err != nil {
		s.internalError(w, "kept", err)
		return
	}
	writeJSON(w, http.StatusOK, k)
}

// forgetKept is DELETE /api/kept: drop all of it.
func (s *Server) forgetKept(w http.ResponseWriter, r *http.Request) {
	if err := s.opt.Libraries.ForgetKept(r.Context()); err != nil {
		s.internalError(w, "forget kept", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
