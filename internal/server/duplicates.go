package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/dupes"
)

// The Duplicates page (Duplicates spec): admins choose libraries (or all)
// and Find duplicates compares the files' pHashes; each group found is
// then ignored, merged (filed under one title) or deleted (every file but
// the one kept removed from disk). A file that can't be deleted is merged
// instead where it can be, and the group stays listed with the files to
// delete by hand.

// DuplicateStore keeps runs, groups and decisions; nil turns the page off.
type DuplicateStore interface {
	DupHashes(ctx context.Context, libraries []int64) ([]dupes.File, int, error)
	StartDupRun(ctx context.Context, libraries []int64) (int64, error)
	FinishDupRun(ctx context.Context, id int64, files, deep, unhashed int, groups []dupes.Group, runErr error) error
	LatestDupRun(ctx context.Context) (*catalog.DupRun, error)
	DupGroups(ctx context.Context) ([]catalog.DupGroup, error)
	DecideDup(ctx context.Context, g catalog.DupGroup, dec catalog.DupDecision) error
	ForgetDupDecision(ctx context.Context, key string) error
	LibraryFolders(ctx context.Context, libraryID int64) ([]string, error)
	ForgetDeletedFile(ctx context.Context, versionID, keepID int64) error
}

// dupRunner runs one Find duplicates at a time.
type dupRunner struct {
	mu      sync.Mutex
	running bool
}

func (s *Server) duplicateRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/duplicates", s.getDuplicates)
	mux.HandleFunc("POST /api/duplicates/run", s.runDuplicates)
	mux.HandleFunc("POST /api/duplicates/decide", s.decideDuplicates)
	mux.HandleFunc("POST /api/duplicates/forget", s.forgetDuplicates)
}

// DuplicatesPage is GET /api/duplicates.
type DuplicatesPage struct {
	Run     *catalog.DupRun    `json:"run,omitempty"`
	Running bool               `json:"running"`
	Groups  []catalog.DupGroup `json:"groups"`
}

func (s *Server) dupsOff(w http.ResponseWriter) bool {
	if s.opt.Duplicates == nil {
		writeError(w, http.StatusServiceUnavailable, "The Duplicates page isn't available on this server.")
		return true
	}
	return false
}

func (s *Server) getDuplicates(w http.ResponseWriter, r *http.Request) {
	if s.dupsOff(w) {
		return
	}
	run, err := s.opt.Duplicates.LatestDupRun(r.Context())
	if err != nil {
		s.internalError(w, "read the duplicates run", err)
		return
	}
	groups, err := s.opt.Duplicates.DupGroups(r.Context())
	if err != nil {
		s.internalError(w, "read duplicates", err)
		return
	}
	s.dups.mu.Lock()
	running := s.dups.running
	s.dups.mu.Unlock()
	writeJSON(w, http.StatusOK, DuplicatesPage{Run: run, Running: running, Groups: groups})
}

// runDuplicates is POST /api/duplicates/run {"library_ids": [1, 2]} (none:
// every library). It answers at once; GET shows the run when it's done.
func (s *Server) runDuplicates(w http.ResponseWriter, r *http.Request) {
	if s.dupsOff(w) {
		return
	}
	var body struct {
		LibraryIDs []int64 `json:"library_ids"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, `Send {"library_ids": [..]} (empty for every library).`)
		return
	}
	s.dups.mu.Lock()
	if s.dups.running {
		s.dups.mu.Unlock()
		writeError(w, http.StatusConflict, "Find duplicates is already running.")
		return
	}
	s.dups.running = true
	s.dups.mu.Unlock()
	id, err := s.opt.Duplicates.StartDupRun(r.Context(), body.LibraryIDs)
	if err != nil {
		s.dups.mu.Lock()
		s.dups.running = false
		s.dups.mu.Unlock()
		s.internalError(w, "start finding duplicates", err)
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() {
			s.dups.mu.Lock()
			s.dups.running = false
			s.dups.mu.Unlock()
		}()
		ctx := context.Background()
		files, unhashed, err := s.opt.Duplicates.DupHashes(ctx, body.LibraryIDs)
		var groups []dupes.Group
		deep := 0
		if err == nil {
			groups = dupes.Find(files)
			for _, f := range files {
				if len(f.Deep) > 0 {
					deep++
				}
			}
		}
		if ferr := s.opt.Duplicates.FinishDupRun(ctx, id, len(files), deep, unhashed, groups, err); ferr != nil {
			s.opt.Log.Error("save duplicates", "error", ferr)
		}
		s.opt.Log.Info("duplicates found", "files", len(files), "deep", deep, "unhashed", unhashed, "groups", len(groups), "error", err)
	}()
	if s.dupsWait != nil {
		<-done // tests
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"run_id": id})
}

// decideDuplicates is POST /api/duplicates/decide {"key", "action":
// ignore, merge or delete, "keep_version_id"}. It answers the group as
// it is after.
func (s *Server) decideDuplicates(w http.ResponseWriter, r *http.Request) {
	if s.dupsOff(w) {
		return
	}
	var body struct {
		Key    string `json:"key"`
		Action string `json:"action"`
		Keep   int64  `json:"keep_version_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil || body.Key == "" ||
		(body.Action != "ignore" && body.Action != "merge" && body.Action != "delete") {
		writeError(w, http.StatusBadRequest, `Send {"key", "action": "ignore", "merge" or "delete", "keep_version_id"}.`)
		return
	}
	ctx := r.Context()
	g, ok, err := s.dupGroup(ctx, body.Key)
	if err != nil {
		s.internalError(w, "read duplicates", err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "That group isn't listed any more. Find duplicates again.")
		return
	}
	if body.Keep == 0 {
		body.Keep = g.Keep
	}
	var keep *catalog.DupFile
	for i := range g.Files {
		if g.Files[i].VersionID == body.Keep && !g.Files[i].Gone {
			keep = &g.Files[i]
		}
	}
	if keep == nil {
		writeError(w, http.StatusBadRequest, "Choose a file of the group to keep.")
		return
	}
	dec := catalog.DupDecision{Action: body.Action, Keep: body.Keep, State: "done"}
	switch body.Action {
	case "merge":
		if !g.CanMerge {
			writeError(w, http.StatusBadRequest, g.MergeNote)
			return
		}
		dec.Note = s.dupMerge(r, g, *keep)
	case "delete":
		if !g.CanDelete {
			writeError(w, http.StatusBadRequest, "Different cuts are never deleted here: Merge files them as editions of one title.")
			return
		}
		notes := []string{}
		if g.CanMerge {
			if n := s.dupMerge(r, g, *keep); n != "" {
				notes = append(notes, n)
			}
		}
		for _, f := range g.Files {
			if f.VersionID == keep.VersionID || f.Gone {
				continue
			}
			if err := s.dupDelete(ctx, f); err != nil {
				dec.Failures = append(dec.Failures, catalog.DupFailure{VersionID: f.VersionID, Path: f.Path, Error: err.Error()})
				continue
			}
			if err := s.opt.Duplicates.ForgetDeletedFile(ctx, f.VersionID, keep.VersionID); err != nil {
				s.opt.Log.Error("forget a deleted file", "version", f.VersionID, "error", err)
			}
			s.opt.Log.Info("duplicate deleted", "path", f.Path, "kept", keep.Path)
		}
		if len(dec.Failures) > 0 {
			dec.State = "delete_failed"
			if g.CanMerge {
				notes = append(notes, fmt.Sprintf("%s couldn't be deleted, so %s filed under %s instead. Delete %s by hand.",
					plural(len(dec.Failures), "file"), them(len(dec.Failures), "it's", "they're"), keep.TitleName, them(len(dec.Failures), "it", "them")))
			} else {
				notes = append(notes, fmt.Sprintf("%s couldn't be deleted. Delete %s by hand.",
					plural(len(dec.Failures), "file"), them(len(dec.Failures), "it", "them")))
			}
		}
		dec.Note = strings.Join(notes, " ")
	}
	if err := s.opt.Duplicates.DecideDup(ctx, g, dec); err != nil {
		s.internalError(w, "save the decision", err)
		return
	}
	after, _, err := s.dupGroup(ctx, body.Key)
	if err != nil {
		s.internalError(w, "read duplicates", err)
		return
	}
	writeJSON(w, http.StatusOK, after)
}

func them(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// forgetDuplicates is POST /api/duplicates/forget {"key"}: Show again.
func (s *Server) forgetDuplicates(w http.ResponseWriter, r *http.Request) {
	if s.dupsOff(w) {
		return
	}
	var body struct {
		Key string `json:"key"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil || body.Key == "" {
		writeError(w, http.StatusBadRequest, `Send {"key"}.`)
		return
	}
	if err := s.opt.Duplicates.ForgetDupDecision(r.Context(), body.Key); err != nil {
		s.internalError(w, "forget the decision", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) dupGroup(ctx context.Context, key string) (catalog.DupGroup, bool, error) {
	gs, err := s.opt.Duplicates.DupGroups(ctx)
	if err != nil {
		return catalog.DupGroup{}, false, err
	}
	for _, g := range gs {
		if g.Key == key {
			return g, true, nil
		}
	}
	return catalog.DupGroup{}, false, nil
}

// dupMerge files every file of the group under the kept file's title, each
// keeping its edition; it returns what couldn't be done, in words.
func (s *Server) dupMerge(r *http.Request, g catalog.DupGroup, keep catalog.DupFile) string {
	if s.opt.Files == nil {
		return "Merging isn't available on this server."
	}
	var user int64
	if wh := requestWho(r); wh != nil && wh.profile != nil {
		user = wh.profile.ID
	}
	var notes []string
	editions := map[string]bool{}
	for _, f := range g.Files {
		if !f.Gone {
			editions[f.Edition] = true
		}
		if f.Gone || f.TitleID == keep.TitleID {
			continue
		}
		_, err := s.opt.Files.MoveFiles(r.Context(), catalog.MoveRequest{
			TitleID: f.TitleID, VersionIDs: []int64{f.VersionID}, IntoTitleID: keep.TitleID, UserID: user})
		var refused catalog.MoveRefused
		switch {
		case errors.As(err, &refused):
			notes = append(notes, fmt.Sprintf("%s: %s", filepath.Base(f.Path), refused.Reason))
		case err != nil:
			s.opt.Log.Error("merge duplicates", "version", f.VersionID, "error", err)
			notes = append(notes, fmt.Sprintf("%s couldn't be merged.", filepath.Base(f.Path)))
		}
	}
	if g.Kind == dupes.KindCut && len(editions) < 2 {
		notes = append(notes, "These cuts are all filed as the same edition: set each one's edition in Edit → Files.")
	}
	return strings.Join(notes, " ")
}

// dupDelete removes a file from disk, only when it's inside one of its
// library's folders.
func (s *Server) dupDelete(ctx context.Context, f catalog.DupFile) error {
	folders, err := s.opt.Duplicates.LibraryFolders(ctx, f.LibraryID)
	if err != nil {
		return errors.New("its library couldn't be read")
	}
	if !insideAny(f.Path, folders) {
		return errors.New("it isn't inside its library's folders, so CineVault won't delete it")
	}
	remove := s.opt.RemoveFile
	if remove == nil {
		remove = os.Remove
	}
	if err := remove(f.Path); err != nil {
		var pe *os.PathError
		if errors.As(err, &pe) {
			err = pe.Err
		}
		return fmt.Errorf("%s", strings.TrimSpace(err.Error()))
	}
	return nil
}

// insideAny reports whether path is inside one of the folders (not the
// folder itself).
func insideAny(path string, folders []string) bool {
	clean := filepath.Clean(path)
	for _, dir := range folders {
		rel, err := filepath.Rel(filepath.Clean(dir), clean)
		if err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel) {
			return true
		}
	}
	return false
}

// plural is "1 file", "3 files".
func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
