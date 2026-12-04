package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/JustinTDCT/CineVault/internal/analysis"
	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// Analysis is Settings → Analysis: the work CineVault does on files after
// they're ingested. Each task (and option, such as Deep scan) is chosen for
// the server, for each kind of library, and for each library (PATCH
// /api/libraries/{id} {"analysis": {...}}); the closest choice wins. Every
// built task can also be run on demand.
type Analysis struct {
	Settings func(ctx context.Context) (analysis.Settings, error)
	Save     func(ctx context.Context, s analysis.Settings) error
	// Types and SaveTypes are the choices for each kind of library; nil:
	// none.
	Types     func(ctx context.Context) (analysis.TypeOverrides, error)
	SaveTypes func(ctx context.Context, t analysis.TypeOverrides) error
	// PHash is gathering perceptual hashes; nil where it isn't available.
	PHash *PHashGathering
}

// PHashGathering is Gather pHash's status and Run now.
type PHashGathering struct {
	Status func(ctx context.Context) (PHashStatus, error)
	// Queue hashes the files of a library (0: every library) or a title
	// next, deep scanning them too when deep; it returns how many files.
	Queue func(ctx context.Context, libraryID, titleID int64, deep bool) (int, error)
}

// PHashStatus is how gathering pHashes is going.
type PHashStatus struct {
	Files  any `json:"files"`  // counts: files, hashed, deep, failed, waiting
	Worker any `json:"worker"` // what it's doing now, last run, last error
}

// AnalysisOption is a task's sub-choice in GET /api/settings/analysis.
type AnalysisOption struct {
	analysis.Option
	On bool `json:"on"`
}

// AnalysisTask is one task in GET /api/settings/analysis.
type AnalysisTask struct {
	analysis.Task
	// On is the server's setting (default filled in), and Options' On too.
	On      bool             `json:"on"`
	Options []AnalysisOption `json:"options,omitempty"`
}

// AnalysisSettings is GET /api/settings/analysis.
type AnalysisSettings struct {
	Tasks []AnalysisTask `json:"tasks"`
	// Types is each kind of library's own choices ({"movie": {"phash":
	// false}}); a kind not listed follows the server.
	Types analysis.TypeOverrides `json:"types"`
	// Fingerprints is how identifying songs by their sound is going, when
	// the server can do it.
	Fingerprints *FingerprintStatus `json:"fingerprints,omitempty"`
	// PHash is how gathering pHashes is going.
	PHash *PHashStatus `json:"phash,omitempty"`
}

func (s *Server) routeAnalysis(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/settings/analysis", s.getAnalysis)
	mux.HandleFunc("PUT /api/settings/analysis", s.putAnalysis)
	mux.HandleFunc("PUT /api/settings/analysis/types/{media}", s.putAnalysisType)
	mux.HandleFunc("POST /api/settings/analysis/run", s.runAnalysis)
}

func (s *Server) analysisOff(w http.ResponseWriter) bool {
	if s.opt.Analysis == nil {
		writeError(w, http.StatusNotFound, "File analysis settings aren't available on this server")
		return true
	}
	return false
}

func (s *Server) analysisTypes(ctx context.Context) (analysis.TypeOverrides, error) {
	if s.opt.Analysis.Types == nil {
		return analysis.TypeOverrides{}, nil
	}
	t, err := s.opt.Analysis.Types(ctx)
	if t == nil {
		t = analysis.TypeOverrides{}
	}
	return t, err
}

func (s *Server) getAnalysis(w http.ResponseWriter, r *http.Request) {
	if s.analysisOff(w) {
		return
	}
	set, err := s.opt.Analysis.Settings(r.Context())
	if err != nil {
		s.internalError(w, "analysis settings", err)
		return
	}
	types, err := s.analysisTypes(r.Context())
	if err != nil {
		s.internalError(w, "analysis settings by kind", err)
		return
	}
	out := AnalysisSettings{Tasks: make([]AnalysisTask, 0, len(analysis.Tasks)), Types: types}
	for _, t := range analysis.Tasks {
		at := AnalysisTask{Task: t, On: set.On(t.ID)}
		for _, o := range t.Options {
			at.Options = append(at.Options, AnalysisOption{Option: o, On: set.On(o.ID)})
		}
		out.Tasks = append(out.Tasks, at)
	}
	if s.opt.Fingerprints != nil {
		st, err := s.opt.Fingerprints.Status(r.Context())
		if err != nil {
			s.internalError(w, "fingerprint status", err)
			return
		}
		out.Fingerprints = &st
	}
	if p := s.opt.Analysis.PHash; p != nil && p.Status != nil {
		st, err := p.Status(r.Context())
		if err != nil {
			s.internalError(w, "pHash status", err)
			return
		}
		out.PHash = &st
	}
	writeJSON(w, http.StatusOK, out)
}

// putAnalysis is PUT /api/settings/analysis {"phash": true, "phash_deep":
// false, ...}: the tasks and options named change, the rest stay.
func (s *Server) putAnalysis(w http.ResponseWriter, r *http.Request) {
	if s.analysisOff(w) {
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
	s.afterAnalysisChange()
	s.getAnalysis(w, r)
}

// putAnalysisType is PUT /api/settings/analysis/types/{media} {"phash":
// false, "phash_deep": null}: a kind of library's own choices; null
// follows the server again.
func (s *Server) putAnalysisType(w http.ResponseWriter, r *http.Request) {
	if s.analysisOff(w) {
		return
	}
	if s.opt.Analysis.SaveTypes == nil {
		writeError(w, http.StatusNotFound, "Choices by kind of library aren't available on this server")
		return
	}
	media := r.PathValue("media") // a kind of library
	if !slices.Contains(catalog.Kinds, media) {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("There's no kind of library %q", media))
		return
	}
	var body map[string]*bool
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil || len(body) == 0 {
		writeError(w, http.StatusBadRequest, `Send {"<task>": true|false|null}, e.g. {"phash": false}`)
		return
	}
	for id := range body {
		if msg := analysisTaskProblem(id, media); msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
	}
	types, err := s.analysisTypes(r.Context())
	if err != nil {
		s.internalError(w, "analysis settings by kind", err)
		return
	}
	own := analysis.Overrides{}
	for id, on := range types[media] {
		own[id] = on
	}
	for id, on := range body {
		if on == nil {
			delete(own, id)
		} else {
			own[id] = *on
		}
	}
	if len(own) == 0 {
		delete(types, media)
	} else {
		types[media] = own
	}
	if err := s.opt.Analysis.SaveTypes(r.Context(), types); err != nil {
		s.internalError(w, "save analysis settings by kind", err)
		return
	}
	s.afterAnalysisChange()
	s.getAnalysis(w, r)
}

// runAnalysis is POST /api/settings/analysis/run {"task": "phash",
// "library_id": 3, "title_id": 0, "deep": true}: Run now. The files of
// the library (0: every library) or the title are done next, whether the
// task is on automatically or not. Answers {"queued": files}.
func (s *Server) runAnalysis(w http.ResponseWriter, r *http.Request) {
	if s.analysisOff(w) {
		return
	}
	var body struct {
		Task      string `json:"task"`
		LibraryID int64  `json:"library_id"`
		TitleID   int64  `json:"title_id"`
		Deep      bool   `json:"deep"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil || body.LibraryID < 0 || body.TitleID < 0 {
		writeError(w, http.StatusBadRequest, `Send {"task": "phash", "library_id": 0, "title_id": 0, "deep": false}`)
		return
	}
	switch body.Task {
	case analysis.PHash:
		p := s.opt.Analysis.PHash
		if p == nil || p.Queue == nil {
			writeError(w, http.StatusServiceUnavailable, "Gathering pHashes isn't available on this server")
			return
		}
		if body.LibraryID > 0 {
			lib, err := s.opt.Libraries.Library(r.Context(), body.LibraryID)
			if errors.Is(err, catalog.ErrNotFound) {
				writeError(w, http.StatusNotFound, "library not found")
				return
			} else if err != nil {
				s.internalError(w, "load the library", err)
				return
			}
			if t, _ := analysis.Find(analysis.PHash); !t.Applies(lib.TheKind()) {
				writeError(w, http.StatusBadRequest, fmt.Sprintf("Gather pHash isn't for %s libraries", lib.TheKind()))
				return
			}
		}
		n, err := p.Queue(r.Context(), body.LibraryID, body.TitleID, body.Deep)
		if err != nil {
			s.internalError(w, "queue files for pHash", err)
			return
		}
		s.opt.Log.Info("phash: run now", "library", body.LibraryID, "title", body.TitleID, "deep", body.Deep, "files", n)
		s.afterAnalysisChange()
		writeJSON(w, http.StatusOK, map[string]int{"queued": n})
	default:
		if t, ok := analysis.Find(body.Task); ok && !t.Built {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("%q isn't built yet", body.Task))
			return
		}
		writeError(w, http.StatusBadRequest, fmt.Sprintf("%q can't be run on demand", body.Task))
	}
}

// afterAnalysisChange tells the background workers settings changed or
// files were queued.
func (s *Server) afterAnalysisChange() {
	if s.opt.AnalysisChanged != nil {
		go s.opt.AnalysisChanged()
	}
}

// analysisTaskProblem says what's wrong with choosing a task or option
// (for a kind of library, when mediaType isn't ""), or "".
func analysisTaskProblem(id, mediaType string) string {
	t, _, ok := analysis.FindChoice(id)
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
