package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// FileMover files a title's files by hand (editions spec §5): their
// edition, the title they're under, merging two titles that are the same
// film, and undoing any of that.
type FileMover interface {
	MoveFiles(ctx context.Context, req catalog.MoveRequest) (catalog.MoveResult, error)
	UndoMove(ctx context.Context, batchID, titleID int64) (catalog.MoveResult, error)
	MergeOffers(ctx context.Context, titleID int64) ([]catalog.MergeOffer, error)
	MoveTargets(ctx context.Context, titleID int64, query string) ([]catalog.MoveTarget, error)
	KeepApart(ctx context.Context, a, b int64) error
}

func (s *Server) routeFiles(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/titles/{id}/merge-offers", s.mergeOffers)
	mux.HandleFunc("GET /api/titles/{id}/move-targets", s.moveTargets)
	mux.HandleFunc("POST /api/titles/{id}/files/move", s.moveFiles)
	mux.HandleFunc("POST /api/titles/{id}/keep-apart", s.keepApart)
	mux.HandleFunc("POST /api/titles/{id}/moves/{batch}/undo", s.undoMove)
}

// filesTitle reads the title ID in the path, answering when it can't.
func (s *Server) filesTitle(w http.ResponseWriter, r *http.Request) (int64, bool) {
	if s.opt.Files == nil {
		writeError(w, http.StatusServiceUnavailable, "Moving files isn't available on this server")
		return 0, false
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "Bad title ID")
		return 0, false
	}
	return id, true
}

// mayEdit reports whether the person may change a title other than the one
// in the path (the gate checked that one): admins may, members with Edit on
// its library may.
func (s *Server) mayEdit(r *http.Request, titleID int64) (bool, error) {
	wh := requestWho(r)
	if wh == nil || wh.profile == nil || wh.profile.IsAdmin {
		return true, nil
	}
	level, err := s.titleLevel(r.Context(), requestViewer(r), titleID)
	return level == catalog.AccessEdit, err
}

// moveError answers for a move that failed.
func (s *Server) moveError(w http.ResponseWriter, err error) {
	var refused catalog.MoveRefused
	switch {
	case errors.As(err, &refused):
		writeError(w, http.StatusConflict, refused.Reason)
	case errors.Is(err, catalog.ErrNotFound):
		writeError(w, http.StatusNotFound, "No such title")
	default:
		s.internalError(w, "move the files", err)
	}
}

// mergeOffers is GET /api/titles/{id}/merge-offers: other titles in the
// library matched to the same film, to merge with this one.
func (s *Server) mergeOffers(w http.ResponseWriter, r *http.Request) {
	id, ok := s.filesTitle(w, r)
	if !ok {
		return
	}
	offers, err := s.opt.Files.MergeOffers(r.Context(), id)
	if err != nil {
		s.internalError(w, "find titles to merge", err)
		return
	}
	// Only titles the person can see and change.
	out := []catalog.MergeOffer{}
	for _, o := range offers {
		other := o.Keep.TitleID
		if other == id {
			other = o.Lose.TitleID
		}
		if ok, err := s.mayEdit(r, other); err != nil {
			s.internalError(w, "check the other title", err)
			return
		} else if ok {
			out = append(out, o)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// moveTargets is GET /api/titles/{id}/move-targets?q=: titles in the same
// library whose name has q, for "Belongs to".
func (s *Server) moveTargets(w http.ResponseWriter, r *http.Request) {
	id, ok := s.filesTitle(w, r)
	if !ok {
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeJSON(w, http.StatusOK, []catalog.MoveTarget{})
		return
	}
	ts, err := s.opt.Files.MoveTargets(r.Context(), id, q)
	if err != nil {
		s.internalError(w, "search the library", err)
		return
	}
	out := []catalog.MoveTarget{}
	for _, t := range ts {
		if ok, err := s.mayEdit(r, t.TitleID); err != nil {
			s.internalError(w, "check a title", err)
			return
		} else if ok {
			out = append(out, t)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// moveFiles is POST /api/titles/{id}/files/move with
//
//	{"version_ids": [12], "into": 34, "edition": "directors_cut"}
//
// version_ids empty moves all of the title's files (a merge); into absent
// keeps them in this title (only the edition changes), 0 splits them off
// into a title of their own; edition "" keeps each file's.
func (s *Server) moveFiles(w http.ResponseWriter, r *http.Request) {
	id, ok := s.filesTitle(w, r)
	if !ok {
		return
	}
	var body struct {
		VersionIDs []int64 `json:"version_ids"`
		Into       *int64  `json:"into"`
		Edition    string  `json:"edition"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, `Send {"version_ids": [...], "into": title, "edition": "..."}`)
		return
	}
	req := catalog.MoveRequest{TitleID: id, VersionIDs: body.VersionIDs, IntoTitleID: id, EditionTypeID: strings.TrimSpace(body.Edition)}
	if body.Into != nil {
		req.IntoTitleID = *body.Into
	}
	if req.IntoTitleID < 0 {
		writeError(w, http.StatusBadRequest, "Bad title ID")
		return
	}
	if req.IntoTitleID != id && req.IntoTitleID != 0 {
		if ok, err := s.mayEdit(r, req.IntoTitleID); err != nil {
			s.internalError(w, "check the other title", err)
			return
		} else if !ok {
			writeError(w, http.StatusNotFound, "No such title")
			return
		}
	}
	if p := catalog.Person(r.Context()); p != nil {
		req.UserID = *p
	}
	res, err := s.opt.Files.MoveFiles(r.Context(), req)
	if err != nil {
		s.moveError(w, err)
		return
	}
	s.opt.Log.Info("files moved by hand", "title", id, "into", res.TitleID, "edition", req.EditionTypeID,
		"files", len(req.VersionIDs), "removed", res.Removed, "batch", res.BatchID)
	if res.TitleID != id {
		s.afterMatch() // the cache looks up a new title
	}
	writeJSON(w, http.StatusOK, res)
}

// keepApart is POST /api/titles/{id}/keep-apart with {"other": 34}: the two
// are different films, so they aren't offered for merging again.
func (s *Server) keepApart(w http.ResponseWriter, r *http.Request) {
	id, ok := s.filesTitle(w, r)
	if !ok {
		return
	}
	var body struct {
		Other int64 `json:"other"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil || body.Other <= 0 || body.Other == id {
		writeError(w, http.StatusBadRequest, `Send {"other": title}`)
		return
	}
	if ok, err := s.mayEdit(r, body.Other); err != nil {
		s.internalError(w, "check the other title", err)
		return
	} else if !ok {
		writeError(w, http.StatusNotFound, "No such title")
		return
	}
	if err := s.opt.Files.KeepApart(r.Context(), id, body.Other); err != nil {
		s.internalError(w, "keep the titles apart", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// undoMove is POST /api/titles/{id}/moves/{batch}/undo: the change goes
// back, if its files are still where it put them. The answer's title_id is
// where they went back to.
func (s *Server) undoMove(w http.ResponseWriter, r *http.Request) {
	id, ok := s.filesTitle(w, r)
	if !ok {
		return
	}
	batch, err := strconv.ParseInt(r.PathValue("batch"), 10, 64)
	if err != nil || batch <= 0 {
		writeError(w, http.StatusBadRequest, "Bad change ID")
		return
	}
	res, err := s.opt.Files.UndoMove(r.Context(), batch, id)
	if err != nil {
		s.moveError(w, err)
		return
	}
	s.opt.Log.Info("file move undone", "title", id, "batch", batch, "back_to", res.TitleID)
	writeJSON(w, http.StatusOK, res)
}
