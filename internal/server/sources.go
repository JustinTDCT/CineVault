package server

import (
	"context"
	"encoding/json"
	"net/http"
)

// MetadataSources are server-wide choices of where details come from.
type MetadataSources struct {
	// Audible looks audiobooks up on Audible by the ASIN their files carry.
	// Off by default: Audible's catalogue isn't published for outside use.
	Audible bool `json:"audible"`
}

// SourceSettings reads and saves the metadata source choices.
type SourceSettings struct {
	Get func() MetadataSources
	Set func(ctx context.Context, s MetadataSources) error
}

// getSources is GET /api/settings/sources.
func (s *Server) getSources(w http.ResponseWriter, _ *http.Request) {
	if s.opt.Sources == nil {
		writeError(w, http.StatusNotFound, "metadata sources aren't configurable here")
		return
	}
	writeJSON(w, http.StatusOK, s.opt.Sources.Get())
}

// putSources is PUT /api/settings/sources: {"audible": true}.
func (s *Server) putSources(w http.ResponseWriter, r *http.Request) {
	if s.opt.Sources == nil {
		writeError(w, http.StatusNotFound, "metadata sources aren't configurable here")
		return
	}
	var req MetadataSources
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, `request body must be JSON like {"audible": true}`)
		return
	}
	if err := s.opt.Sources.Set(r.Context(), req); err != nil {
		s.internalError(w, "save metadata sources", err)
		return
	}
	writeJSON(w, http.StatusOK, s.opt.Sources.Get())
}
