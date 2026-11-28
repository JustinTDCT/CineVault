package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/match"
	"github.com/JustinTDCT/CineVault/internal/scan"
)

type createLibraryRequest struct {
	Name                string   `json:"name"`
	MediaType           string   `json:"media_type"`
	Paths               []string `json:"paths"`
	PreferLocalMetadata bool     `json:"prefer_local_metadata"`
}

func (s *Server) listLibraries(w http.ResponseWriter, r *http.Request) {
	libs, err := s.opt.Libraries.Libraries(r.Context())
	if err != nil {
		s.internalError(w, "list libraries", err)
		return
	}
	writeJSON(w, http.StatusOK, libs)
}

// createLibrary adds a library. Body: {"name", "media_type", "paths": [...]}.
func (s *Server) createLibrary(w http.ResponseWriter, r *http.Request) {
	var req createLibraryRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "request body must be JSON with name, media_type and paths")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	switch {
	case req.Name == "":
		writeError(w, http.StatusBadRequest, "name is required")
		return
	case !catalog.ValidMediaType(req.MediaType):
		writeError(w, http.StatusBadRequest, "media_type must be one of movie, tv, music, audiobook, book")
		return
	case len(req.Paths) == 0:
		writeError(w, http.StatusBadRequest, "paths needs at least one folder")
		return
	}
	paths := make([]string, 0, len(req.Paths))
	for _, p := range req.Paths {
		if !filepath.IsAbs(p) {
			writeError(w, http.StatusBadRequest, "folder paths must be absolute: "+p)
			return
		}
		p = filepath.Clean(p)
		if !s.opt.IsDir(p) {
			writeError(w, http.StatusBadRequest, "folder not found on the server: "+p)
			return
		}
		paths = append(paths, p)
	}

	lib, err := s.opt.Libraries.CreateLibrary(r.Context(), catalog.Library{Name: req.Name, MediaType: req.MediaType, Paths: paths, PreferLocalMetadata: req.PreferLocalMetadata})
	if errors.Is(err, catalog.ErrConflict) {
		writeError(w, http.StatusConflict, "a library named "+strconv.Quote(req.Name)+" already exists")
		return
	}
	if err != nil {
		s.internalError(w, "create library", err)
		return
	}
	writeJSON(w, http.StatusCreated, lib)
}

// library loads the {id} in the path, writing the error response if it fails.
func (s *Server) library(w http.ResponseWriter, r *http.Request) (catalog.Library, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "library id must be a positive number")
		return catalog.Library{}, false
	}
	lib, err := s.opt.Libraries.Library(r.Context(), id)
	if errors.Is(err, catalog.ErrNotFound) {
		writeError(w, http.StatusNotFound, "library not found")
		return lib, false
	}
	if err != nil {
		s.internalError(w, "load library", err)
		return lib, false
	}
	return lib, true
}

func (s *Server) libraryTitles(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.library(w, r)
	if !ok {
		return
	}
	titles, err := s.opt.Libraries.LibraryTitles(r.Context(), lib.ID)
	if err != nil {
		s.internalError(w, "list titles", err)
		return
	}
	// The music video overlay is for subscribers: credits are sent only while
	// the cache is on and a token is set.
	if s.opt.Cache == nil || !s.opt.Cache.Subscribed() {
		for i := range titles {
			titles[i].Credits = nil
		}
	}
	s.localTitles(titles)
	writeJSON(w, http.StatusOK, titles)
}

// getTitle is GET /api/titles/{id}: one title as library pages list it.
func (s *Server) getTitle(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "Bad title ID")
		return
	}
	t, err := s.opt.Libraries.Title(r.Context(), id)
	if errors.Is(err, catalog.ErrNotFound) {
		writeError(w, http.StatusNotFound, "No such title")
		return
	}
	if err != nil {
		s.internalError(w, "load the title", err)
		return
	}
	if s.opt.Cache == nil || !s.opt.Cache.Subscribed() {
		t.Credits = nil
	}
	s.localTitle(&t)
	writeJSON(w, http.StatusOK, t)
}

// BrowsePage is GET /api/libraries/{id}/browse: a page of titles, with
// the A–Z counts on the first page.
type BrowsePage struct {
	Titles  []catalog.Title       `json:"titles"`
	More    bool                  `json:"more"`
	Letters []catalog.LetterCount `json:"letters,omitempty"`
	Total   int                   `json:"total"`
}

// Most titles one browse page may ask for.
const maxBrowseLimit = 200

// browseLibrary serves a library page by page: ?from=B starts at a letter
// ("#" or empty for the start), ?offset= and ?limit= (default 60) page on
// from there.
func (s *Server) browseLibrary(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.library(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	from := strings.ToUpper(strings.TrimSpace(q.Get("from")))
	if from != "" && from != "#" && (len(from) != 1 || from[0] < 'A' || from[0] > 'Z') {
		writeError(w, http.StatusBadRequest, "from must be a letter A-Z or #")
		return
	}
	offset, limit := 0, 60
	if v := q.Get("offset"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, "offset must be 0 or more")
			return
		}
		offset = n
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxBrowseLimit {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("limit must be 1 to %d", maxBrowseLimit))
			return
		}
		limit = n
	}
	byArtist := catalog.GroupedByArtist(lib.MediaType)
	titles, more, err := s.opt.Libraries.BrowseTitles(r.Context(), lib.ID, byArtist, from, offset, limit)
	if err != nil {
		s.internalError(w, "browse titles", err)
		return
	}
	if s.opt.Cache == nil || !s.opt.Cache.Subscribed() {
		for i := range titles {
			titles[i].Credits = nil
		}
	}
	page := BrowsePage{Titles: titles, More: more}
	if offset == 0 {
		if page.Letters, err = s.opt.Libraries.LibraryLetters(r.Context(), lib.ID, byArtist); err != nil {
			s.internalError(w, "count letters", err)
			return
		}
		for _, l := range page.Letters {
			page.Total += l.Count
		}
	}
	s.localTitles(page.Titles)
	writeJSON(w, http.StatusOK, page)
}

// titleEpisodes lists a show's seasons and episodes, including episodes the
// library has no file for. A movie has none.
func (s *Server) titleEpisodes(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "title id must be a positive number")
		return
	}
	seasons, err := s.opt.Libraries.TitleEpisodes(r.Context(), id)
	if errors.Is(err, catalog.ErrNotFound) {
		writeError(w, http.StatusNotFound, "title not found")
		return
	}
	if err != nil {
		s.internalError(w, "list episodes", err)
		return
	}
	s.localSeasons(seasons)
	writeJSON(w, http.StatusOK, seasons)
}

// albumTracks lists an album's tracks and their files, per edition.
func (s *Server) albumTracks(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "title id must be a positive number")
		return
	}
	eds, err := s.opt.Libraries.AlbumTracks(r.Context(), id)
	if errors.Is(err, catalog.ErrNotFound) {
		writeError(w, http.StatusNotFound, "title not found")
		return
	}
	if err != nil {
		s.internalError(w, "list tracks", err)
		return
	}
	writeJSON(w, http.StatusOK, eds)
}

// getProgress returns where playback of a title stopped. A title that
// hasn't been played answers with version_id 0.
func (s *Server) getProgress(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "title id must be a positive number")
		return
	}
	p, _, err := s.opt.Libraries.Progress(r.Context(), id)
	if err != nil {
		s.internalError(w, "load progress", err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// putProgress saves where playback stopped: {"version_id": 5, "position_seconds": 812.4}.
func (s *Server) putProgress(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "title id must be a positive number")
		return
	}
	var p catalog.Progress
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&p); err != nil || p.VersionID <= 0 || p.PositionSeconds < 0 || len(p.Locator) > 4096 {
		writeError(w, http.StatusBadRequest, `send {"version_id": <file id>, "position_seconds": <seconds>}`)
		return
	}
	saved, err := s.opt.Libraries.SaveProgress(r.Context(), id, p)
	if errors.Is(err, catalog.ErrNotFound) {
		writeError(w, http.StatusNotFound, "that file isn't part of this title")
		return
	}
	if err != nil {
		s.internalError(w, "save progress", err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

type scanResponse struct {
	Library    catalog.Library `json:"library"`
	DurationMS int64           `json:"duration_ms"`
	scan.Result
	// Match is the TMDb matching run after the scan; nil when TMDb isn't configured.
	Match *matchSummary `json:"match"`
}

type matchSummary struct {
	match.Result
	// Error is set when matching stopped early, e.g. a rejected TMDb token.
	Error string `json:"error,omitempty"`
}

// scanLibrary scans a library now and returns the summary. Only one scan runs
// at a time; a second request gets 409 Conflict.
func (s *Server) scanLibrary(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.library(w, r)
	if !ok {
		return
	}
	if !s.scanning.TryLock() {
		writeError(w, http.StatusConflict, "a scan is already running; try again when it finishes")
		return
	}
	defer s.scanning.Unlock()

	start := time.Now()
	res, err := s.opt.Scan(r.Context(), lib)
	if err != nil {
		s.opt.Log.Error("scan failed", "library", lib.Name, "error", err)
		writeError(w, http.StatusInternalServerError, "scan failed: "+err.Error())
		return
	}
	s.opt.Log.Info("scan finished", "library", lib.Name, "seen", res.FilesSeen, "added", res.Added,
		"updated", res.Updated, "unchanged", res.Unchanged, "missing", res.Missing, "errors", len(res.Errors))

	resp := scanResponse{Library: lib, Result: res}
	if s.matcherFor(lib.MediaType) != nil {
		resp.Match = s.runMatch(r, lib)
	}
	resp.DurationMS = time.Since(start).Milliseconds()
	writeJSON(w, http.StatusOK, resp)
}

// matchLibrary matches unmatched titles (to TMDb, MusicBrainz, Open Library
// or Comic Vine) without scanning files.
func (s *Server) matchLibrary(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.library(w, r)
	if !ok {
		return
	}
	if s.matcherFor(lib.MediaType) == nil {
		if usesTMDb(lib.MediaType) {
			writeError(w, http.StatusServiceUnavailable, "TMDb isn't configured; set CINEVAULT_TMDB_TOKEN")
			return
		}
		if lib.MediaType == "comic" {
			writeError(w, http.StatusServiceUnavailable, "Comic Vine isn't configured; set CINEVAULT_COMICVINE_KEY")
			return
		}
		writeError(w, http.StatusBadRequest, "This library's titles aren't matched to an outside source")
		return
	}
	if !s.scanning.TryLock() {
		writeError(w, http.StatusConflict, "a scan is already running; try again when it finishes")
		return
	}
	defer s.scanning.Unlock()
	writeJSON(w, http.StatusOK, s.runMatch(r, lib))
}

// rematchLibrary matches every title in a music video, music, book,
// audiobook or comic library again, matched or not (locked titles are left
// alone). Movies and shows are matched once; a wrong TMDb match is fixed by
// hand.
func (s *Server) rematchLibrary(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.library(w, r)
	if !ok {
		return
	}
	rematch := s.opt.Lookups[lib.MediaType].Rematch
	if lib.MediaType == "musicvideo" {
		rematch = s.opt.RematchMusicVideos
	}
	if rematch == nil {
		writeError(w, http.StatusBadRequest, "This library can't be matched again; movies and shows are matched once")
		return
	}
	if !s.scanning.TryLock() {
		writeError(w, http.StatusConflict, "A scan is already running; try again when it finishes")
		return
	}
	defer s.scanning.Unlock()
	res, err := rematch(r.Context(), lib.ID)
	out := &matchSummary{Result: res}
	if out.Messages == nil {
		out.Messages = []string{}
	}
	if err != nil {
		out.Error = err.Error()
		s.opt.Log.Error("rematch failed", "library", lib.Name, "error", err)
	} else {
		s.opt.Log.Info("rematch finished", "library", lib.Name, "matched", res.Matched, "not_found", res.NotFound, "errors", res.Errors)
	}
	writeJSON(w, http.StatusOK, out)
}

// usesTMDb reports whether a library's titles are matched to TMDb.
func usesTMDb(mediaType string) bool { return mediaType == "movie" || mediaType == "tv" }

// matcherFor returns how a library's titles are matched: TMDb for movies and
// shows, MusicBrainz for music videos; nil for none.
func (s *Server) matcherFor(mediaType string) func(context.Context, int64) (match.Result, error) {
	switch {
	case usesTMDb(mediaType):
		return s.opt.Match
	case mediaType == "musicvideo":
		return s.opt.MatchMusicVideos
	}
	return s.opt.Lookups[mediaType].Match
}

func (s *Server) runMatch(r *http.Request, lib catalog.Library) *matchSummary {
	res, err := s.matcherFor(lib.MediaType)(r.Context(), lib.ID)
	out := &matchSummary{Result: res}
	if out.Messages == nil {
		out.Messages = []string{}
	}
	if err != nil {
		out.Error = err.Error()
		s.opt.Log.Error("match failed", "library", lib.Name, "error", err)
	} else {
		s.opt.Log.Info("match finished", "library", lib.Name, "matched", res.Matched, "not_found", res.NotFound, "errors", res.Errors)
	}
	return out
}

func (s *Server) internalError(w http.ResponseWriter, what string, err error) {
	s.opt.Log.Error(what, "error", err)
	writeError(w, http.StatusInternalServerError, "could not "+what)
}
