package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/match"
	"github.com/JustinTDCT/CineVault/internal/scan"
)

type createLibraryRequest struct {
	Name      string `json:"name"`
	MediaType string `json:"media_type"`
	// Kind is the kind of library (catalog.Kinds); media_type follows from
	// it. Left out, it's the media type.
	Kind                string   `json:"kind"`
	Paths               []string `json:"paths"`
	PreferLocalMetadata bool     `json:"prefer_local_metadata"`
	// The rest are as PATCH /api/libraries/{id} takes them, so a new
	// library is set up before its first scan.
	RetryNotFoundDays *int             `json:"retry_not_found_days"`
	UnratedMinAge     json.RawMessage  `json:"unrated_min_age"`
	Analysis          map[string]*bool `json:"analysis"`
	OnHome            *bool            `json:"on_home"`
}

func (s *Server) listLibraries(w http.ResponseWriter, r *http.Request) {
	libs, err := s.opt.Libraries.Libraries(r.Context())
	if err != nil {
		s.internalError(w, "list libraries", err)
		return
	}
	if v := requestViewer(r); !v.All {
		shown := libs[:0]
		for _, l := range libs {
			if v.Level(l.ID) != catalog.AccessNone {
				shown = append(shown, l)
			}
		}
		libs = shown
	}
	writeJSON(w, http.StatusOK, libs)
}

// spaceUsed is GET /api/libraries/usage (admins): each library's titles,
// files and bytes as of its last scan, and the total with each file
// counted once.
func (s *Server) spaceUsed(w http.ResponseWriter, r *http.Request) {
	u, err := s.opt.Libraries.SpaceUsed(r.Context())
	if err != nil {
		s.internalError(w, "space used", err)
		return
	}
	writeJSON(w, http.StatusOK, u)
}

// createLibrary adds a library. Body: {"name", "kind" (or "media_type"),
// "paths": [...]}.
func (s *Server) createLibrary(w http.ResponseWriter, r *http.Request) {
	var req createLibraryRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "request body must be JSON with name, media_type and paths")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Kind == "" {
		req.Kind = req.MediaType
	}
	if m := catalog.KindMediaType(req.Kind); m != "" && (req.MediaType == "" || req.MediaType == m) {
		req.MediaType = m
	} else {
		req.MediaType = ""
	}
	switch {
	case req.Name == "":
		writeError(w, http.StatusBadRequest, "name is required")
		return
	case !catalog.ValidMediaType(req.MediaType):
		writeError(w, http.StatusBadRequest, "kind (or media_type) must be one of "+strings.Join(catalog.Kinds, ", "))
		return
	case len(req.Paths) == 0:
		writeError(w, http.StatusBadRequest, "paths needs at least one folder")
		return
	}
	paths, msg, err := s.checkFolders(r.Context(), 0, req.Paths, nil)
	if err != nil {
		s.internalError(w, "check folders", err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	unrated, msg := libraryExtrasProblem(req.Kind, req.RetryNotFoundDays, req.UnratedMinAge, req.Analysis)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}

	lib, err := s.opt.Libraries.CreateLibrary(r.Context(), catalog.Library{Name: req.Name, MediaType: req.MediaType, Kind: req.Kind, Paths: paths, PreferLocalMetadata: req.PreferLocalMetadata})
	if errors.Is(err, catalog.ErrConflict) {
		writeError(w, http.StatusConflict, "a library named "+strconv.Quote(req.Name)+" already exists")
		return
	}
	if err != nil {
		s.internalError(w, "create library", err)
		return
	}
	// Following the server needs nothing saved.
	own := map[string]*bool{}
	for id, v := range req.Analysis {
		if v != nil {
			own[id] = v
		}
	}
	if req.RetryNotFoundDays != nil {
		if lib, err = s.opt.Libraries.SetRetryNotFoundDays(r.Context(), lib.ID, *req.RetryNotFoundDays); err != nil {
			s.internalError(w, "set up the library", err)
			return
		}
	}
	if req.UnratedMinAge != nil {
		if lib, err = s.opt.Libraries.SetUnratedMinAge(r.Context(), lib.ID, unrated); err != nil {
			s.internalError(w, "set up the library", err)
			return
		}
	}
	if len(own) > 0 {
		if lib, err = s.opt.Libraries.SetLibraryAnalysis(r.Context(), lib.ID, own); err != nil {
			s.internalError(w, "set up the library", err)
			return
		}
	}
	if req.OnHome != nil {
		if lib, err = s.opt.Libraries.SetLibraryOnHome(r.Context(), lib.ID, *req.OnHome); err != nil {
			s.internalError(w, "set up the library", err)
			return
		}
	}
	writeJSON(w, http.StatusCreated, lib)
}

// checkFolders cleans a library's folders and says what's wrong with them,
// if anything: each must be an absolute path, listed once and not inside
// another of them; a folder new to the library (not in had) must be on the
// server and not in, around or the same as another library's folder, so no
// file is in two libraries. libraryID is the library being changed (0 for
// a new one).
func (s *Server) checkFolders(ctx context.Context, libraryID int64, in, had []string) ([]string, string, error) {
	if len(in) == 0 {
		return nil, "A library needs at least one folder", nil
	}
	paths := make([]string, 0, len(in))
	for _, p := range in {
		p = strings.TrimSpace(p)
		if !filepath.IsAbs(p) {
			return nil, "Folders must be full paths, starting with /: " + p, nil
		}
		p = filepath.Clean(p)
		if slices.Contains(paths, p) {
			continue
		}
		if !slices.Contains(had, p) && !s.opt.IsDir(p) {
			return nil, "Folder not found on the server: " + p, nil
		}
		paths = append(paths, p)
	}
	for _, a := range paths {
		for _, b := range paths {
			if a != b && inFolder(a, b) {
				return nil, fmt.Sprintf("%s is inside %s, which already covers it", a, b), nil
			}
		}
	}
	libs, err := s.opt.Libraries.Libraries(ctx)
	if err != nil {
		return nil, "", err
	}
	for _, p := range paths {
		if slices.Contains(had, p) {
			continue
		}
		for _, l := range libs {
			if l.ID == libraryID {
				continue
			}
			for _, q := range l.Paths {
				switch {
				case p == q:
					return nil, fmt.Sprintf("%s is already a folder of %s", p, l.Name), nil
				case inFolder(p, q):
					return nil, fmt.Sprintf("%s is inside %s, a folder of %s", p, q, l.Name), nil
				case inFolder(q, p):
					return nil, fmt.Sprintf("%s holds %s, a folder of %s", p, q, l.Name), nil
				}
			}
		}
	}
	return paths, "", nil
}

// inFolder says whether path is inside dir (not dir itself).
func inFolder(path, dir string) bool {
	if dir == "/" {
		return path != "/"
	}
	return strings.HasPrefix(path, dir+"/")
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
	titles = visibleTitles(requestViewer(r), titles)
	// The music video overlay is for subscribers: credits are sent only while
	// the cache is on and a token is set.
	if s.opt.Cache == nil || !s.opt.Cache.Subscribed() {
		for i := range titles {
			titles[i].Credits, titles[i].CacheExtra = nil, nil
		}
	}
	s.listTitles(r, titles)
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
		t.Credits, t.CacheExtra = nil, nil
	}
	s.localTitle(&t)
	withoutExplicit(requestViewer(r), &t)
	writeJSON(w, http.StatusOK, t)
}

// BrowsePage is GET /api/libraries/{id}/browse: a page of titles, with
// the A–Z counts on the first page.
type BrowsePage struct {
	Titles  []catalog.Title       `json:"titles"`
	More    bool                  `json:"more"`
	Letters []catalog.LetterCount `json:"letters,omitempty"`
	Total   int                   `json:"total"`
	// Facets are what the library can be filtered by (first page only).
	Facets *catalog.Facets `json:"facets,omitempty"`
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
	q, msg := browseQuery(r.URL.Query())
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	q.ByArtist = catalog.GroupedByArtist(lib.MediaType)
	q.Region = s.ratingRegion()
	q.Subscribed = s.opt.Cache != nil && s.opt.Cache.Subscribed()
	access, err := s.titleFilter(r.Context(), r)
	if err != nil {
		s.internalError(w, "read access", err)
		return
	}
	q.Access = access
	titles, more, err := s.opt.Libraries.BrowseTitles(r.Context(), lib.ID, q)
	if err != nil {
		s.internalError(w, "browse titles", err)
		return
	}
	if !q.Subscribed {
		for i := range titles {
			titles[i].Credits, titles[i].CacheExtra = nil, nil
		}
	}
	page := BrowsePage{Titles: titles, More: more}
	if q.Offset == 0 {
		letters, err := s.opt.Libraries.LibraryLetters(r.Context(), lib.ID, q)
		if err != nil {
			s.internalError(w, "count letters", err)
			return
		}
		for _, l := range letters {
			page.Total += l.Count
		}
		if q.Sort == catalog.SortTitle {
			page.Letters = letters // the A–Z picker only means something sorted by title
		}
		f, err := s.opt.Libraries.LibraryFacets(r.Context(), lib.ID, q)
		if err != nil {
			s.internalError(w, "list filters", err)
			return
		}
		page.Facets = &f
	}
	s.listTitles(r, page.Titles)
	writeJSON(w, http.StatusOK, page)
}

// browseQuery reads a browse request's paging, order and filters; msg says
// what's wrong with a bad one.
//
//	?from=B&offset=0&limit=60&sort=added&order=desc
//	&genre=Action&genre=Drama&rating=R&rating=PG-13&year_from=1980&year_to=1999
func browseQuery(v url.Values) (q catalog.BrowseQuery, msg string) {
	q.Sort, q.Limit = catalog.SortTitle, 60
	if s := v.Get("sort"); s != "" {
		if !slices.Contains(catalog.BrowseSorts, s) {
			return q, "sort must be one of " + strings.Join(catalog.BrowseSorts, ", ")
		}
		q.Sort = s
	}
	switch v.Get("order") {
	case "", "asc":
	case "desc":
		q.Desc = true
	default:
		return q, "order must be asc or desc"
	}
	q.From = strings.ToUpper(strings.TrimSpace(v.Get("from")))
	if q.From == "#" {
		q.From = ""
	}
	if q.From != "" && (len(q.From) != 1 || q.From[0] < 'A' || q.From[0] > 'Z') {
		return q, "from must be a letter A-Z or #"
	}
	if q.From != "" && q.Sort != catalog.SortTitle {
		return q, "from only applies when sorting by title"
	}
	num := func(name string, min, max int, dst *int) string {
		s := v.Get(name)
		if s == "" {
			return ""
		}
		n, err := strconv.Atoi(s)
		if err != nil || n < min || n > max {
			return fmt.Sprintf("%s must be %d to %d", name, min, max)
		}
		*dst = n
		return ""
	}
	for _, m := range []string{
		num("offset", 0, 1<<30, &q.Offset), num("limit", 1, maxBrowseLimit, &q.Limit),
		num("year_from", 1800, 2200, &q.YearFrom), num("year_to", 1800, 2200, &q.YearTo),
	} {
		if m != "" {
			return q, m
		}
	}
	list := func(name string, dst *[]string) string {
		for _, s := range v[name] {
			if s = strings.TrimSpace(s); s == "" {
				continue
			}
			if len(s) > 100 || len(*dst) >= 50 {
				return name + ": too many or too long"
			}
			*dst = append(*dst, s)
		}
		return ""
	}
	if m := list("genre", &q.Genres); m != "" {
		return q, m
	}
	if m := list("rating", &q.Ratings); m != "" {
		return q, m
	}
	q.Artist, q.Series = strings.TrimSpace(v.Get("artist")), strings.TrimSpace(v.Get("series"))
	if len(q.Artist) > 200 || len(q.Series) > 200 {
		return q, "artist and series are at most 200 characters"
	}
	return q, ""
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
	v := requestViewer(r)
	kept := eds[:0]
	for _, e := range eds {
		if e.Tracks = tracksWithoutExplicit(v, e.Tracks); len(e.Tracks) > 0 {
			kept = append(kept, e)
		}
	}
	writeJSON(w, http.StatusOK, kept)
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

// scanLibrary is POST /api/libraries/{id}/scan: queue a scan, followed by
// matching new titles. Answers 202 with the job (GET /api/jobs follows it);
// asking again while it waits or runs returns the same job.
func (s *Server) scanLibrary(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.library(w, r)
	if !ok {
		return
	}
	j := s.enqueue(lib, "scan", func(ctx context.Context) (any, error) {
		start := time.Now()
		res, err := s.opt.Scan(ctx, lib)
		if err != nil {
			s.opt.Log.Error("scan failed", "library", lib.Name, "error", err)
			return nil, fmt.Errorf("scan failed: %w", err)
		}
		s.opt.Log.Info("scan finished", "library", lib.Name, "seen", res.FilesSeen, "added", res.Added,
			"updated", res.Updated, "unchanged", res.Unchanged, "missing", res.Missing, "errors", len(res.Errors))
		resp := scanResponse{Library: lib, Result: res}
		if s.matcherFor(lib.TheKind()) != nil {
			resp.Match = s.runMatch(ctx, lib)
		}
		resp.DurationMS = time.Since(start).Milliseconds()
		return resp, nil
	})
	writeJSON(w, http.StatusAccepted, j)
}

// matchLibrary matches unmatched titles (to TMDb, MusicBrainz, Open Library
// or Comic Vine) without scanning files, as a job like scanLibrary.
func (s *Server) matchLibrary(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.library(w, r)
	if !ok {
		return
	}
	if s.matcherFor(lib.TheKind()) == nil {
		if catalog.LookedUpOnline(lib.TheKind()) && usesTMDb(lib.TheKind()) {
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
	j := s.enqueue(lib, "match", func(ctx context.Context) (any, error) {
		return s.runMatch(ctx, lib), nil
	})
	writeJSON(w, http.StatusAccepted, j)
}

// rematchLibrary matches every title in a music video, music, book,
// audiobook or comic library again, matched or not (locked titles are left
// alone), as a job. Movies and shows are matched once; a wrong TMDb match is
// fixed by hand.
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
	j := s.enqueue(lib, "rematch", func(ctx context.Context) (any, error) {
		res, err := rematch(ctx, lib.ID)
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
		return out, nil
	})
	writeJSON(w, http.StatusAccepted, j)
}

// usesTMDb reports whether a kind of library's titles are matched to TMDb.
func usesTMDb(kind string) bool {
	return kind == "movie" || kind == "tv" || kind == catalog.KindAdultMovie
}

// matcherFor returns how a kind of library's titles are matched: TMDb for
// movies, adult movies and shows, MusicBrainz for music videos; nil for
// none (personal videos and adult clips are never looked up).
func (s *Server) matcherFor(kind string) func(context.Context, int64) (match.Result, error) {
	if !catalog.LookedUpOnline(kind) {
		return nil
	}
	mediaType := kind
	switch {
	case usesTMDb(kind):
		return s.opt.Match
	case mediaType == "musicvideo":
		return s.opt.MatchMusicVideos
	}
	return s.opt.Lookups[mediaType].Match
}

func (s *Server) runMatch(ctx context.Context, lib catalog.Library) *matchSummary {
	res, err := s.matcherFor(lib.TheKind())(ctx, lib.ID)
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
