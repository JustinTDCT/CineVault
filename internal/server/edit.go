package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/JustinTDCT/CineVault/internal/analysis"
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
		// Name and Paths rename the library and change its folders.
		Name                *string  `json:"name"`
		Paths               []string `json:"paths"`
		PreferLocalMetadata *bool    `json:"prefer_local_metadata"`
		RetryNotFoundDays   *int     `json:"retry_not_found_days"`
		// UnratedMinAge: null hides unrated titles from accounts with an
		// age limit; 0 to 21 counts them as that age.
		UnratedMinAge json.RawMessage `json:"unrated_min_age"`
		// Analysis turns tasks on or off for this library; null follows
		// the server (Settings → Analysis).
		Analysis map[string]*bool `json:"analysis"`
		// OnHome: its titles in Home's Spotlight and Recently added.
		OnHome *bool `json:"on_home"`
		// SubtitleLanguages: null for the server's, or a list.
		SubtitleLanguages json.RawMessage `json:"subtitle_languages"`
		// UploadFolder (Pictures libraries; camera upload scaffold): where
		// uploads will go, inside the library and writable; "" none.
		UploadFolder *string `json:"upload_folder"`
		// ReleasedDays: how far back Recommended's "Recently released"
		// reaches, 1-3650 days; 0 the default (30).
		ReleasedDays *int `json:"released_days"`
		// VideoEvents and VideoDates (personal videos and adult clips):
		// folders as events, and recorded-on dates.
		VideoEvents *bool `json:"video_events"`
		VideoDates  *bool `json:"video_dates"`
		// BookSeries (books and audiobooks): the Series tab.
		BookSeries *bool `json:"book_series"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil ||
		(body.Name == nil && body.Paths == nil && body.PreferLocalMetadata == nil && body.RetryNotFoundDays == nil && body.UnratedMinAge == nil && len(body.Analysis) == 0 && body.OnHome == nil && body.SubtitleLanguages == nil && body.UploadFolder == nil && body.ReleasedDays == nil && body.VideoEvents == nil && body.VideoDates == nil && body.BookSeries == nil) {
		writeError(w, http.StatusBadRequest, "Send {\"name\": \"…\"}, {\"paths\": [\"/…\"]}, {\"prefer_local_metadata\": true|false}, {\"retry_not_found_days\": 0-365}, {\"unrated_min_age\": null|0-21}, {\"on_home\": true|false} or {\"analysis\": {\"<task>\": true|false|null}}")
		return
	}
	unrated, msg := libraryExtrasProblem(lib.TheKind(), body.RetryNotFoundDays, body.UnratedMinAge, body.Analysis)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	name, paths := lib.Name, lib.Paths
	if body.Name != nil {
		if name = strings.TrimSpace(*body.Name); name == "" {
			writeError(w, http.StatusBadRequest, "A library needs a name")
			return
		}
	}
	if body.Paths != nil {
		var msg string
		var err error
		if paths, msg, err = s.checkFolders(r.Context(), lib.ID, body.Paths, lib.Paths); err != nil {
			s.internalError(w, "check folders", err)
			return
		} else if msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
	}
	if body.UploadFolder != nil {
		if msg := uploadFolderProblem(lib, *body.UploadFolder); msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
	}
	if body.ReleasedDays != nil && (*body.ReleasedDays < 0 || *body.ReleasedDays > 3650) {
		writeError(w, http.StatusBadRequest, "Recently released is 1 to 3650 days (0 for the default, 30).")
		return
	}
	if (body.VideoEvents != nil || body.VideoDates != nil) && lib.TheKind() != catalog.KindPersonal && lib.TheKind() != catalog.KindAdultClip {
		writeError(w, http.StatusBadRequest, "Events and recorded-on dates are for personal video and adult clip libraries.")
		return
	}
	if body.BookSeries != nil && lib.MediaType != "book" && lib.MediaType != "audiobook" {
		writeError(w, http.StatusBadRequest, "The Series tab is for book and audiobook libraries.")
		return
	}
	out := lib
	var err error
	if body.BookSeries != nil {
		st, ok := s.opt.Libraries.(interface {
			SetLibraryBookSeries(ctx context.Context, libraryID int64, on bool) (catalog.Library, error)
		})
		if !ok {
			writeError(w, http.StatusNotImplemented, "This server can't save that.")
			return
		}
		if out, err = st.SetLibraryBookSeries(r.Context(), lib.ID, *body.BookSeries); err != nil {
			s.internalError(w, "save the library", err)
			return
		}
	}
	if body.VideoEvents != nil || body.VideoDates != nil {
		st, ok := s.opt.Libraries.(interface {
			SetLibraryVideoSwitches(ctx context.Context, libraryID int64, events, dates *bool) (catalog.Library, error)
		})
		if !ok {
			writeError(w, http.StatusNotImplemented, "This server can't save that.")
			return
		}
		if out, err = st.SetLibraryVideoSwitches(r.Context(), lib.ID, body.VideoEvents, body.VideoDates); err != nil {
			s.internalError(w, "save the library", err)
			return
		}
	}
	if body.ReleasedDays != nil {
		st, ok := s.opt.Libraries.(interface {
			SetLibraryReleasedDays(ctx context.Context, libraryID int64, days int) (catalog.Library, error)
		})
		if !ok {
			writeError(w, http.StatusNotImplemented, "This server can't save that.")
			return
		}
		if out, err = st.SetLibraryReleasedDays(r.Context(), lib.ID, *body.ReleasedDays); err != nil {
			s.internalError(w, "save the library", err)
			return
		}
	}
	if body.UploadFolder != nil {
		st, ok := s.opt.Libraries.(interface {
			SetLibraryUploadFolder(ctx context.Context, libraryID int64, folder string) (catalog.Library, error)
		})
		if !ok {
			writeError(w, http.StatusNotImplemented, "Uploads aren't available on this server.")
			return
		}
		if out, err = st.SetLibraryUploadFolder(r.Context(), lib.ID, filepath.Clean(strings.TrimSpace(*body.UploadFolder))); err != nil {
			s.internalError(w, "save the library", err)
			return
		}
		if strings.TrimSpace(*body.UploadFolder) == "" {
			out.UploadFolder = ""
		}
	}
	if name != lib.Name || !slices.Equal(paths, lib.Paths) {
		out, err = s.opt.Libraries.SetLibraryFolders(r.Context(), lib.ID, name, paths)
		if errors.Is(err, catalog.ErrConflict) {
			writeError(w, http.StatusConflict, "There's already a library named "+strconv.Quote(name))
			return
		}
		if err != nil {
			s.internalError(w, "save the library", err)
			return
		}
	}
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
	if len(body.Analysis) > 0 {
		if out, err = s.opt.Libraries.SetLibraryAnalysis(r.Context(), lib.ID, body.Analysis); err != nil {
			s.internalError(w, "save the library", err)
			return
		}
	}
	if body.UnratedMinAge != nil {
		if out, err = s.opt.Libraries.SetUnratedMinAge(r.Context(), lib.ID, unrated); err != nil {
			s.internalError(w, "save the library", err)
			return
		}
	}
	if body.OnHome != nil {
		if out, err = s.opt.Libraries.SetLibraryOnHome(r.Context(), lib.ID, *body.OnHome); err != nil {
			s.internalError(w, "save the library", err)
			return
		}
	}
	if body.SubtitleLanguages != nil {
		langs, msg := subtitleLanguageList(body.SubtitleLanguages)
		if msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
		if out, err = s.opt.Libraries.SetLibrarySubtitleLanguages(r.Context(), lib.ID, langs); err != nil {
			s.internalError(w, "save the library", err)
			return
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// libraryExtrasProblem checks the settings a library is made or changed
// with: how often titles not found are looked up again, what unrated
// titles count as (returned), and analysis tasks it chooses itself. It
// says what's wrong, or "".
func libraryExtrasProblem(mediaType string, retryDays *int, unratedRaw json.RawMessage, tasks map[string]*bool) (*int, string) {
	for id, v := range tasks {
		if v == nil {
			if _, ok := analysis.Find(id); ok {
				continue // following the server is always allowed
			}
		}
		if msg := analysisTaskProblem(id, mediaType); msg != "" {
			return nil, msg
		}
	}
	if d := retryDays; d != nil && (*d < 0 || *d > 365) {
		return nil, "retry_not_found_days must be 0 (never) to 365"
	}
	var unrated *int
	if unratedRaw != nil && string(unratedRaw) != "null" {
		if err := json.Unmarshal(unratedRaw, &unrated); err != nil || *unrated < 0 || *unrated > 21 {
			return nil, "unrated_min_age is null (hidden from accounts with an age limit) or an age from 0 to 21"
		}
	}
	return unrated, ""
}

// rateTitles is POST /api/libraries/{id}/rate?<browse filters>
// {"rating": "18+"}: rates, by hand, every title the library page shows
// with those filters (all pages), in the server's rating region. "" takes
// the hand rating away.
func (s *Server) rateTitles(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.library(w, r)
	if !ok {
		return
	}
	q, msg := browseQuery(r.URL.Query())
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	var body struct {
		Rating *string `json:"rating"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil || body.Rating == nil {
		writeError(w, http.StatusBadRequest, `Send {"rating": "18+"}: a rating such as "All ages", "13+", "PG-13", or "" to take it away`)
		return
	}
	region := s.ratingRegion()
	rating := strings.TrimSpace(*body.Rating)
	if _, known := catalog.RatingAgeFor(region, rating); rating != "" && !known {
		writeError(w, http.StatusBadRequest, "That isn't a rating with an age: use one such as \"All ages\", \"13+\" or \"PG-13\".")
		return
	}
	q.ByArtist = catalog.GroupedByArtist(lib.MediaType)
	q.Region = region
	q.Subscribed = s.subscribed()
	n, err := s.opt.Libraries.RateTitles(r.Context(), lib.ID, q, region, rating)
	if err != nil {
		s.internalError(w, "rate titles", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"rated": n})
}

// uploadFolderProblem checks a Pictures library's uploads folder (camera
// upload scaffold): inside one of its folders, there, and writable by the
// server. "" means it's fine (or cleared).
func uploadFolderProblem(lib catalog.Library, folder string) string {
	folder = strings.TrimSpace(folder)
	if folder == "" {
		return ""
	}
	if lib.MediaType != "picture" {
		return "Only Pictures libraries take uploads."
	}
	if !filepath.IsAbs(folder) {
		return "The uploads folder must be a full path, starting with /."
	}
	folder = filepath.Clean(folder)
	inside := false
	for _, p := range lib.Paths {
		if rel, err := filepath.Rel(p, folder); err == nil && rel != ".." && !strings.HasPrefix(rel, "../") {
			inside = true
		}
	}
	if !inside {
		return "The uploads folder must be inside one of the library's folders, so what's uploaded shows up in it."
	}
	if st, err := os.Stat(folder); err != nil || !st.IsDir() {
		return "There's no folder at " + folder + " on the server. Make it first."
	}
	f, err := os.CreateTemp(folder, ".cinevault-write-check-*")
	if err != nil {
		return "The server can't write to " + folder + ". Uploads need a folder it can write to (a read-only share won't do)."
	}
	f.Close()
	os.Remove(f.Name())
	return ""
}
