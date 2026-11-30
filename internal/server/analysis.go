package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/JustinTDCT/CineVault/internal/analysis"
)

// Analysis is Settings → Analysis: the work CineVault does on files after
// a scan, each task on or off for the server (libraries override it with
// PATCH /api/libraries/{id} {"analysis": {...}}).
type Analysis struct {
	Settings func(ctx context.Context) (analysis.Settings, error)
	Save     func(ctx context.Context, s analysis.Settings) error
}

// AnalysisTask is one task in GET /api/settings/analysis.
type AnalysisTask struct {
	analysis.Task
	// On is the server's setting (default filled in).
	On bool `json:"on"`
}

// AnalysisSettings is GET /api/settings/analysis.
type AnalysisSettings struct {
	Tasks []AnalysisTask `json:"tasks"`
	// Fingerprints is how identifying songs by their sound is going, when
	// the server can do it.
	Fingerprints *FingerprintStatus `json:"fingerprints,omitempty"`
}

func (s *Server) getAnalysis(w http.ResponseWriter, r *http.Request) {
	if s.opt.Analysis == nil {
		writeError(w, http.StatusNotFound, "File analysis settings aren't available on this server")
		return
	}
	set, err := s.opt.Analysis.Settings(r.Context())
	if err != nil {
		s.internalError(w, "analysis settings", err)
		return
	}
	out := AnalysisSettings{Tasks: make([]AnalysisTask, 0, len(analysis.Tasks))}
	for _, t := range analysis.Tasks {
		out.Tasks = append(out.Tasks, AnalysisTask{Task: t, On: set.On(t.ID)})
	}
	if s.opt.Fingerprints != nil {
		st, err := s.opt.Fingerprints.Status(r.Context())
		if err != nil {
			s.internalError(w, "fingerprint status", err)
			return
		}
		out.Fingerprints = &st
	}
	writeJSON(w, http.StatusOK, out)
}

// putAnalysis is PUT /api/settings/analysis {"fingerprint": false, ...}:
// the tasks named change, the rest stay as they are.
func (s *Server) putAnalysis(w http.ResponseWriter, r *http.Request) {
	if s.opt.Analysis == nil {
		writeError(w, http.StatusNotFound, "File analysis settings aren't available on this server")
		return
	}
	var body map[string]bool
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil || len(body) == 0 {
		writeError(w, http.StatusBadRequest, `Send {"<task>": true|false}, e.g. {"fingerprint": false}`)
		return
	}
	for id := range body {
		if msg := analysisTaskProblem(id, ""); msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
	}
	set, err := s.opt.Analysis.Settings(r.Context())
	if err != nil {
		s.internalError(w, "analysis settings", err)
		return
	}
	next := analysis.Settings{}
	for id, on := range set {
		next[id] = on
	}
	for id, on := range body {
		next[id] = on
	}
	if err := s.opt.Analysis.Save(r.Context(), next); err != nil {
		s.internalError(w, "save analysis settings", err)
		return
	}
	s.getAnalysis(w, r)
}

// analysisTaskProblem says what's wrong with turning a task on or off (for
// a library of mediaType, when not ""), or "".
func analysisTaskProblem(id, mediaType string) string {
	t, ok := analysis.Find(id)
	switch {
	case !ok:
		return fmt.Sprintf("There's no analysis task %q", id)
	case !t.Built:
		return fmt.Sprintf("%q isn't built yet", id)
	case mediaType != "" && !t.Applies(mediaType):
		return fmt.Sprintf("%q isn't for %s libraries", id, mediaType)
	}
	return ""
}
