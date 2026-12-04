package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/match"
)

// TitleMatcher fixes one title's match by hand (match.Fixer).
type TitleMatcher interface {
	Title(ctx context.Context, id int64) (match.FixTitle, error)
	Source(mediaType string) string
	Search(ctx context.Context, t match.FixTitle, name, artist string, year int) ([]match.Candidate, error)
	Apply(ctx context.Context, t match.FixTitle, name, artist string, year int, id string) error
	Refresh(ctx context.Context, t match.FixTitle) (match.Result, error)
}

// fixMatchResponse is GET /api/titles/{id}/match.
type fixMatchResponse struct {
	Source     string            `json:"source"`
	Name       string            `json:"name"`
	Artist     string            `json:"artist"`
	Year       int               `json:"year"`
	Locked     bool              `json:"locked"`
	Candidates []match.Candidate `json:"candidates"`
}

// fixTitle loads the title in the path, answering for it when it can't.
func (s *Server) fixTitle(w http.ResponseWriter, r *http.Request) (match.FixTitle, bool) {
	if s.opt.Fix == nil {
		writeError(w, http.StatusServiceUnavailable, "Matching titles by hand isn't available on this server")
		return match.FixTitle{}, false
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "Bad title ID")
		return match.FixTitle{}, false
	}
	t, err := s.opt.Fix.Title(r.Context(), id)
	if errors.Is(err, match.ErrNoTitle) {
		writeError(w, http.StatusNotFound, "No such title")
		return t, false
	}
	if err != nil {
		s.internalError(w, "load the title", err)
		return t, false
	}
	if t.Kind != "" && !catalog.LookedUpOnline(t.Kind) {
		writeError(w, http.StatusConflict, "Titles in this library aren't looked up online; edit their details by hand instead")
		return t, false
	}
	if s.opt.Fix.Source(t.MediaType) == "" {
		msg := "This title's library isn't matched to an outside source"
		switch {
		case usesTMDb(t.MediaType):
			msg = "TMDb isn't configured; set CINEVAULT_TMDB_TOKEN"
		case t.MediaType == "comic":
			msg = "Comic Vine isn't configured; set CINEVAULT_COMICVINE_KEY"
		}
		writeError(w, http.StatusServiceUnavailable, msg)
		return t, false
	}
	return t, true
}

// searchTitleMatch is GET /api/titles/{id}/match?name=&artist=&year=: what
// the title's source has, best first. Without a name it searches by the
// title's own name, artist and year.
func (s *Server) searchTitleMatch(w http.ResponseWriter, r *http.Request) {
	t, ok := s.fixTitle(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	name, artist, year := t.Name, t.Artist, t.Year
	if q.Has("name") {
		name, artist, year = q.Get("name"), q.Get("artist"), 0
		if v := strings.TrimSpace(q.Get("year")); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 || n > 2200 {
				writeError(w, http.StatusBadRequest, "Year must be a number, or empty for any year")
				return
			}
			year = n
		}
	}
	cands, err := s.opt.Fix.Search(r.Context(), t, name, artist, year)
	if err != nil {
		s.opt.Log.Warn("fix match search", "title", t.ID, "error", err)
		writeError(w, http.StatusBadGateway, s.opt.Fix.Source(t.MediaType)+" didn't answer: "+err.Error())
		return
	}
	for i := range cands {
		cands[i].PosterURL = s.img(cands[i].PosterURL)
	}
	writeJSON(w, http.StatusOK, fixMatchResponse{Source: s.opt.Fix.Source(t.MediaType), Name: name, Artist: artist, Year: year,
		Locked: t.Locked, Candidates: cands})
}

// applyTitleMatch is POST /api/titles/{id}/match with {"id": …} and the
// search it came from ({"name", "artist", "year"}): the title is matched to
// that result. Fields a person locked keep their values.
func (s *Server) applyTitleMatch(w http.ResponseWriter, r *http.Request) {
	t, ok := s.fixTitle(w, r)
	if !ok {
		return
	}
	var body struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Artist string `json:"artist"`
		Year   int    `json:"year"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil || strings.TrimSpace(body.ID) == "" {
		writeError(w, http.StatusBadRequest, `Send {"id": …} with the search it came from`)
		return
	}
	if body.Name == "" {
		body.Name, body.Artist = t.Name, t.Artist
	}
	if !s.scanning.TryLock() {
		writeError(w, http.StatusConflict, "A scan is running; try again when it finishes")
		return
	}
	err := s.opt.Fix.Apply(r.Context(), t, body.Name, body.Artist, body.Year, strings.TrimSpace(body.ID))
	s.scanning.Unlock()
	switch {
	case errors.Is(err, match.ErrLocked):
		writeError(w, http.StatusConflict, "This title is locked; unlock it to change its match")
		return
	case errors.Is(err, match.ErrGone):
		writeError(w, http.StatusConflict, "That result is no longer in the search results; search again")
		return
	case err != nil:
		s.opt.Log.Warn("fix match", "title", t.ID, "error", err)
		writeError(w, http.StatusBadGateway, "Couldn't match the title: "+err.Error())
		return
	}
	s.opt.Log.Info("title matched by hand", "title", t.ID, "source", s.opt.Fix.Source(t.MediaType), "id", body.ID)
	s.afterMatch()
	w.WriteHeader(http.StatusNoContent)
}

// refreshTitleMatch is POST /api/titles/{id}/refresh: match the one title
// again automatically. When nothing matches it keeps the match it has.
func (s *Server) refreshTitleMatch(w http.ResponseWriter, r *http.Request) {
	t, ok := s.fixTitle(w, r)
	if !ok {
		return
	}
	if !s.scanning.TryLock() {
		writeError(w, http.StatusConflict, "A scan is running; try again when it finishes")
		return
	}
	res, err := s.opt.Fix.Refresh(r.Context(), t)
	s.scanning.Unlock()
	if errors.Is(err, match.ErrLocked) {
		writeError(w, http.StatusConflict, "This title is locked; unlock it to match it again")
		return
	}
	out := &matchSummary{Result: res}
	if out.Messages == nil {
		out.Messages = []string{}
	}
	if err != nil {
		out.Error = err.Error()
		s.opt.Log.Warn("match again", "title", t.ID, "error", err)
	} else if res.Matched > 0 {
		s.afterMatch()
	}
	writeJSON(w, http.StatusOK, out)
}

// afterMatch lets the cache look up titles whose match changed.
func (s *Server) afterMatch() {
	if s.opt.AfterMatch != nil {
		go s.opt.AfterMatch()
	}
}
