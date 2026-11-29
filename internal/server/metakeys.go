package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/JustinTDCT/CineVault/internal/metakeys"
)

// MetadataKeys is Settings → Metadata's keys (decision 0004): the user's
// own, over the environment's and the release's built-in ones. Keys are
// never sent back, only where each comes from and the last 4 characters.
type MetadataKeys interface {
	List() []metakeys.Status
	Set(ctx context.Context, id, value string) error
	Clear(ctx context.Context, id string) error
}

// getMetadataKeys is GET /api/settings/metadata-keys.
func (s *Server) getMetadataKeys(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.opt.MetadataKeys.List())
}

// putMetadataKey is PUT /api/settings/metadata-keys/{id} with {"value": "…"}.
func (s *Server) putMetadataKey(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Value string `json:"value"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, `request body must be JSON like {"value": "your key"}`)
		return
	}
	switch err := s.opt.MetadataKeys.Set(r.Context(), r.PathValue("id"), req.Value); {
	case errors.Is(err, metakeys.ErrUnknown):
		writeError(w, http.StatusNotFound, "No such metadata key")
		return
	case errors.Is(err, metakeys.ErrBadValue):
		writeError(w, http.StatusBadRequest, "A key is one line of up to 512 characters, with no spaces")
		return
	case err != nil:
		s.internalError(w, "save a metadata key", err)
		return
	}
	s.opt.Log.Info("metadata key set", "service", r.PathValue("id"))
	writeJSON(w, http.StatusOK, s.opt.MetadataKeys.List())
}

// deleteMetadataKey is DELETE /api/settings/metadata-keys/{id}: back to the
// environment's or the built-in key.
func (s *Server) deleteMetadataKey(w http.ResponseWriter, r *http.Request) {
	switch err := s.opt.MetadataKeys.Clear(r.Context(), r.PathValue("id")); {
	case errors.Is(err, metakeys.ErrUnknown):
		writeError(w, http.StatusNotFound, "No such metadata key")
		return
	case err != nil:
		s.internalError(w, "remove a metadata key", err)
		return
	}
	s.opt.Log.Info("metadata key removed", "service", r.PathValue("id"))
	writeJSON(w, http.StatusOK, s.opt.MetadataKeys.List())
}
