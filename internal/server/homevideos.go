package server

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// Home videos (Home videos spec): personal videos' and adult clips'
// events (their folders), and recorded dates and places changed by hand.

// HomeVideoStore is internal/db's.
type HomeVideoStore interface {
	VideoEvents(ctx context.Context, libraryID int64, f catalog.TitleFilter) ([]catalog.VideoEvent, error)
	EventTitles(ctx context.Context, libraryID int64, folder string, f catalog.TitleFilter) ([]catalog.Title, error)
	EditVideos(ctx context.Context, e catalog.VideoEdit, libraryIDs []int64) (int, error)
	RecHomeVideos(ctx context.Context, libraryID int64, row string, limit int, f catalog.TitleFilter) ([]catalog.Title, error)
}

func (s *Server) routeHomeVideos(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/libraries/{id}/events", s.listEvents)
	mux.HandleFunc("GET /api/libraries/{id}/events/videos", s.eventVideos)
	mux.HandleFunc("PUT /api/videos/edit", s.editVideos)
}

// eventsLibrary is the library of an events request, when it's a personal
// or adult clip library the person may see with events on.
func (s *Server) eventsLibrary(w http.ResponseWriter, r *http.Request) (catalog.Library, bool) {
	if s.opt.HomeVideos == nil {
		writeError(w, http.StatusNotFound, "Events aren't available on this server")
		return catalog.Library{}, false
	}
	lib, ok := s.library(w, r)
	if !ok {
		return lib, false
	}
	if requestViewer(r).Level(lib.ID) == catalog.AccessNone {
		writeError(w, http.StatusNotFound, "library not found")
		return lib, false
	}
	if !catalog.HomeVideoKind(lib.TheKind()) || !lib.VideoEvents {
		writeError(w, http.StatusNotFound, "This library doesn't show folders as events.")
		return lib, false
	}
	return lib, true
}

// listEvents is GET /api/libraries/{id}/events.
func (s *Server) listEvents(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.eventsLibrary(w, r)
	if !ok {
		return
	}
	f, err := s.titleFilter(r.Context(), r)
	if err != nil {
		s.internalError(w, "check access", err)
		return
	}
	evs, err := s.opt.HomeVideos.VideoEvents(r.Context(), lib.ID, f)
	if err != nil {
		s.internalError(w, "list events", err)
		return
	}
	if evs == nil {
		evs = []catalog.VideoEvent{}
	}
	writeJSON(w, http.StatusOK, evs)
}

// eventVideos is GET /api/libraries/{id}/events/videos?folder=…: one
// event's videos, oldest first.
func (s *Server) eventVideos(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.eventsLibrary(w, r)
	if !ok {
		return
	}
	folder := r.URL.Query().Get("folder")
	if folder == "" {
		writeError(w, http.StatusBadRequest, "Say which event: ?folder=…")
		return
	}
	f, err := s.titleFilter(r.Context(), r)
	if err != nil {
		s.internalError(w, "check access", err)
		return
	}
	ts, err := s.opt.HomeVideos.EventTitles(r.Context(), lib.ID, folder, f)
	if err != nil {
		s.internalError(w, "list the event's videos", err)
		return
	}
	if ts == nil {
		ts = []catalog.Title{}
	}
	s.listTitles(r, ts)
	writeJSON(w, http.StatusOK, ts)
}

// videoEditBody is PUT /api/videos/edit.
type videoEditBody struct {
	TitleIDs      []int64               `json:"title_ids"`
	Recorded      string                `json:"recorded"`
	RecordedReset bool                  `json:"recorded_reset"`
	Place         *catalog.PicturePlace `json:"place"`
	PlaceClear    bool                  `json:"place_clear"`
	PlaceReset    bool                  `json:"place_reset"`
}

// editVideos is PUT /api/videos/edit: change home videos' recorded dates
// and places, for those who may edit their libraries. Kept in CineVault,
// never written into the files.
func (s *Server) editVideos(w http.ResponseWriter, r *http.Request) {
	if s.opt.HomeVideos == nil {
		writeError(w, http.StatusNotFound, "Home videos aren't available on this server")
		return
	}
	var b videoEditBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&b); err != nil || len(b.TitleIDs) == 0 || len(b.TitleIDs) > 10000 {
		writeError(w, http.StatusBadRequest, `Send {"title_ids": [...]} with what to change.`)
		return
	}
	e := catalog.VideoEdit{TitleIDs: b.TitleIDs, RecordedReset: b.RecordedReset, Place: b.Place, PlaceClear: b.PlaceClear, PlaceReset: b.PlaceReset}
	if b.Recorded != "" && !b.RecordedReset {
		t, precision, ok := ParseTaken(b.Recorded)
		if !ok {
			writeError(w, http.StatusBadRequest, "Give the date as a year (1985), a month (1985-07), a day (1985-07-04) or a day and time (1985-07-04T14:30).")
			return
		}
		e.Recorded, e.RecordedPrecision = &t, precision
	}
	if p := b.Place; p != nil && (p.Lat < -90 || p.Lat > 90 || p.Lon < -180 || p.Lon > 180) {
		writeError(w, http.StatusBadRequest, "That place's position is off the map.")
		return
	}
	libs, err := s.opt.Libraries.Libraries(r.Context())
	if err != nil {
		s.internalError(w, "list libraries", err)
		return
	}
	v := requestViewer(r)
	var ids []int64
	for _, l := range libs {
		if catalog.HomeVideoKind(l.TheKind()) && (v.All || v.Level(l.ID) == catalog.AccessEdit) {
			ids = append(ids, l.ID)
		}
	}
	if len(ids) == 0 {
		writeError(w, http.StatusForbidden, "Changing videos is for admins and people with Edit on their library.")
		return
	}
	n, err := s.opt.HomeVideos.EditVideos(r.Context(), e, ids)
	if err != nil {
		s.internalError(w, "change videos", err)
		return
	}
	if n == 0 {
		writeError(w, http.StatusForbidden, "None of those videos are in a library you may change.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"changed": n})
}

// recHomeVideoRow fills one of a home video library's own rows (On this
// day, Recently recorded, Events); handled says it was one.
func (s *Server) recHomeVideoRow(r *http.Request, lib catalog.Library, row, label string, f catalog.TitleFilter, add func(RecRowView)) (bool, error) {
	if s.opt.HomeVideos == nil || !catalog.HomeVideoKind(lib.TheKind()) {
		return false, nil
	}
	ctx := r.Context()
	switch row {
	case catalog.RecThisDay, catalog.RecRecorded:
		ts, err := s.opt.HomeVideos.RecHomeVideos(ctx, lib.ID, row, recLimit, f)
		if err == nil {
			add(RecRowView{ID: row, Label: label, Kind: "titles", Titles: ts})
		}
		return true, err
	case catalog.RecEvents:
		if !lib.VideoEvents {
			return true, nil
		}
		evs, err := s.opt.HomeVideos.VideoEvents(ctx, lib.ID, f)
		if len(evs) > recLimit {
			evs = evs[:recLimit]
		}
		if err == nil {
			add(RecRowView{ID: row, Label: label, Kind: "events", Events: evs})
		}
		return true, err
	}
	return false, nil
}
