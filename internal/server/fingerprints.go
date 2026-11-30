package server

import (
	"context"
	"encoding/json"
	"net/http"
)

// Fingerprints is the server-level "Identify songs by their sound"
// setting: fingerprinting songs and music videos with fpcalc and looking
// them up on AcoustID (README "Recordings and fingerprints"). It's the
// "fingerprint" task of Settings → Analysis; GET/PUT
// /api/settings/fingerprints still read and set the server's choice.
type Fingerprints struct {
	Enabled    func(ctx context.Context) bool
	SetEnabled func(ctx context.Context, on bool) error
	// Status is what Settings shows: why it isn't running, counts, the
	// last error.
	Status func(ctx context.Context) (FingerprintStatus, error)
}

// FingerprintStatus is GET /api/settings/fingerprints.
type FingerprintStatus struct {
	Enabled bool `json:"enabled"`
	// Waiting is why nothing is being fingerprinted ("" when it is):
	// turned off, fpcalc missing or a key missing.
	Waiting string `json:"waiting,omitempty"`
	Files   any    `json:"files"`  // counts by state
	Worker  any    `json:"worker"` // last run, last error, files done
}

func (s *Server) getFingerprints(w http.ResponseWriter, r *http.Request) {
	if s.opt.Fingerprints == nil {
		writeError(w, http.StatusNotFound, "Identifying songs by their sound isn't available on this server")
		return
	}
	st, err := s.opt.Fingerprints.Status(r.Context())
	if err != nil {
		s.internalError(w, "fingerprint status", err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) putFingerprints(w http.ResponseWriter, r *http.Request) {
	if s.opt.Fingerprints == nil {
		writeError(w, http.StatusNotFound, "Identifying songs by their sound isn't available on this server")
		return
	}
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil || body.Enabled == nil {
		writeError(w, http.StatusBadRequest, `Send {"enabled": true|false}`)
		return
	}
	if err := s.opt.Fingerprints.SetEnabled(r.Context(), *body.Enabled); err != nil {
		s.internalError(w, "save fingerprint setting", err)
		return
	}
	s.getFingerprints(w, r)
}
