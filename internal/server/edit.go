package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/overlay"
)

// editTitle saves a person's changes to a title's details. Every field sent
// is locked: lookups and cache records no longer change it (PUT …/locks
// unlocks it).
func (s *Server) editTitle(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "Bad title ID")
		return
	}
	var e catalog.TitleEdit
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&e); err != nil {
		writeError(w, http.StatusBadRequest, "Send the fields to change as JSON: "+err.Error())
		return
	}
	switch {
	case e.Name != nil && strings.TrimSpace(*e.Name) == "":
		writeError(w, http.StatusBadRequest, "A title needs a name")
		return
	case e.Year != nil && *e.Year != 0 && (*e.Year < 1800 || *e.Year > 2200):
		writeError(w, http.StatusBadRequest, "Year must be between 1800 and 2200, or 0 for none")
		return
	case e.SeriesIndex != nil && *e.SeriesIndex < 0:
		writeError(w, http.StatusBadRequest, "The number in the series can't be negative")
		return
	case e.Overview != nil && len(*e.Overview) > 20000:
		writeError(w, http.StatusBadRequest, "The description is too long")
		return
	case (e.SortName != nil && len(*e.SortName) > 500) || (e.OriginalTitle != nil && len(*e.OriginalTitle) > 500) || (e.Tagline != nil && len(*e.Tagline) > 1000):
		writeError(w, http.StatusBadRequest, "That's too long")
		return
	case e.Directors != nil && len(*e.Directors) > 50, e.Genres != nil && len(*e.Genres) > 50:
		writeError(w, http.StatusBadRequest, "Too many names; the most is 50")
		return
	}
	e.ContentRatingRegion = s.ratingRegion()
	if err := s.opt.Libraries.EditTitle(r.Context(), id, e); err != nil {
		if errors.Is(err, catalog.ErrNotFound) {
			writeError(w, http.StatusNotFound, "No such title")
			return
		}
		s.internalError(w, "save the title", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// setTitleLocks replaces a title's locks: {"locked": true} stops every
// automatic change; "fields" lists the fields kept as edited.
func (s *Server) setTitleLocks(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "Bad title ID")
		return
	}
	var l catalog.TitleLocks
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&l); err != nil {
		writeError(w, http.StatusBadRequest, "Send {\"locked\": true|false, \"fields\": [...]}")
		return
	}
	out, err := s.opt.Libraries.SetTitleLocks(r.Context(), id, l)
	if err != nil {
		if errors.Is(err, catalog.ErrNotFound) {
			writeError(w, http.StatusNotFound, "No such title")
			return
		}
		s.internalError(w, "save the locks", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// updateLibrary changes a library's settings: prefer_local_metadata.
// setPosterOverlays is PUT /api/libraries/{id}/overlays: the layout of what
// the library's posters show ({"right": [{"type": "ratings", …}], …}), or
// null for the default.
func (s *Server) setPosterOverlays(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.library(w, r)
	if !ok {
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 32<<10))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "The layout is too big")
		return
	}
	var store []byte
	if t := strings.TrimSpace(string(body)); t != "null" && t != "" {
		var l overlay.Layout
		dec := json.NewDecoder(strings.NewReader(t))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&l); err != nil {
			writeError(w, http.StatusBadRequest, "Send the layout as JSON, or null for the default: "+err.Error())
			return
		}
		if err := l.Validate(); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		store, _ = json.Marshal(l)
	}
	out, err := s.opt.Libraries.SetPosterOverlays(r.Context(), lib.ID, store)
	if err != nil {
		s.internalError(w, "save the overlays", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) updateLibrary(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.library(w, r)
	if !ok {
		return
	}
	var body struct {
		PreferLocalMetadata *bool `json:"prefer_local_metadata"`
		RetryNotFoundDays   *int  `json:"retry_not_found_days"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil ||
		(body.PreferLocalMetadata == nil && body.RetryNotFoundDays == nil) {
		writeError(w, http.StatusBadRequest, "Send {\"prefer_local_metadata\": true|false} or {\"retry_not_found_days\": 0-365}")
		return
	}
	if d := body.RetryNotFoundDays; d != nil && (*d < 0 || *d > 365) {
		writeError(w, http.StatusBadRequest, "retry_not_found_days must be 0 (never) to 365")
		return
	}
	out := lib
	var err error
	if body.PreferLocalMetadata != nil {
		if out, err = s.opt.Libraries.SetPreferLocalMetadata(r.Context(), lib.ID, *body.PreferLocalMetadata); err != nil {
			s.internalError(w, "save the library", err)
			return
		}
	}
	if body.RetryNotFoundDays != nil {
		if out, err = s.opt.Libraries.SetRetryNotFoundDays(r.Context(), lib.ID, *body.RetryNotFoundDays); err != nil {
			s.internalError(w, "save the library", err)
			return
		}
	}
	writeJSON(w, http.StatusOK, out)
}
