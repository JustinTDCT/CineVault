// Package server is CineVault's HTTP API.
package server

import (
	"context"
	"encoding/json"
	"github.com/JustinTDCT/CineVault/internal/auth"
	"log/slog"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/JustinTDCT/CineVault/internal/cachesync"
	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/match"
	"github.com/JustinTDCT/CineVault/internal/probe"
	"github.com/JustinTDCT/CineVault/internal/scan"
	"github.com/JustinTDCT/CineVault/pkg/cacheapi"
	"github.com/JustinTDCT/CineVault/pkg/imagecache"
)

// CacheService is what the cache endpoints need (cachesync.Service).
type CacheService interface {
	Status(ctx context.Context) (cachesync.Status, error)
	LoadSettings(ctx context.Context) (cachesync.Settings, error)
	SaveSettings(ctx context.Context, st cachesync.Settings) error
	SetToken(ctx context.Context, token string) (string, error)
	// Subscribed reports whether the cache is on and a token is set.
	Subscribed() bool
	ClearToken(ctx context.Context) error
	Check(ctx context.Context) (cachesync.CheckResult, error)
	Report(ctx context.Context, key cacheapi.Key, r cacheapi.Report) (cacheapi.ReportResponse, error)
}

// Capabilities is what the host can do for transcoding, probed at startup.
type Capabilities struct {
	FFmpeg probe.FFmpegInfo `json:"ffmpeg"`
	GPUs   []probe.GPU      `json:"gpus"`
}

// Options configures a Server. The function fields keep this package free of
// any database driver, so it can be tested with fakes.
type Options struct {
	// Version and Commit are the running build (VERSION file and git).
	Version string
	Commit  string
	// Fingerprints is "Identify songs by their sound" (fpcalc and AcoustID);
	// nil: not offered.
	Fingerprints *Fingerprints
	// SubtitleDownloads is Settings → Subtitles and Find subtitles…; nil:
	// not offered.
	SubtitleDownloads *SubtitleDownloads
	// Analysis is Settings → Analysis (GET/PUT /api/settings/analysis).
	Analysis *Analysis
	// Collections and their "Make collections from TMDb" setting.
	Collections        CollectionStore
	CollectionSettings *CollectionSettings
	// MetadataKeys is Settings → Metadata's keys; nil hides them.
	MetadataKeys MetadataKeys
	// DBAddr is shown in health errors; it never includes credentials.
	DBAddr string
	Caps   Capabilities
	// SchemaVersion is the database schema version after startup migrations.
	SchemaVersion int
	// PingDB checks the database is reachable.
	PingDB func(ctx context.Context) error
	// EditionTypes returns the whole Edition List.
	EditionTypes func(ctx context.Context) ([]catalog.EditionType, error)
	// Libraries stores libraries and reads their titles.
	Libraries LibraryStore
	// Scan scans one library.
	Scan func(ctx context.Context, lib catalog.Library) (scan.Result, error)
	// Match matches a library's titles to TMDb; nil when no TMDb token is set.
	Match func(ctx context.Context, libraryID int64) (match.Result, error)
	// MatchMusicVideos matches a music video library to MusicBrainz; nil
	// turns it off.
	MatchMusicVideos func(ctx context.Context, libraryID int64) (match.Result, error)
	// RematchMusicVideos matches every music video in a library again.
	RematchMusicVideos func(ctx context.Context, libraryID int64) (match.Result, error)
	// Lookups match the other media types: "music" (MusicBrainz), "book" and
	// "audiobook" (Open Library), "comic" (Comic Vine, only with a key).
	Lookups map[string]Lookup
	// Sources are the metadata source choices; nil hides them.
	Sources *SourceSettings
	// Accounts turns sign-in on: every /api call then needs a signed-in
	// device and a chosen profile. Nil leaves the API open (tests).
	Accounts *Accounts
	// Display holds the rating region; nil means the default (US).
	Display *DisplaySettings
	// Home reads Home's rows; nil disables GET /api/home. HomeLayout keeps
	// which rows show, in what order; nil means the default layout.
	Home       HomeStore
	HomeLayout *HomeSettings
	// Duplicates keeps the Duplicates page's runs and decisions; nil turns
	// it off. RemoveFile deletes a file from disk (os.Remove by default).
	Duplicates DuplicateStore
	// Channels keeps channels (subscribers only); nil turns them off.
	Channels ChannelStore
	// Remote is Settings → Remote access (HTTPS, home networks); Devices
	// keeps where signed-in devices were seen. Nil turns them off.
	// Music: the Songs view, artist pages, song plays and playlists
	// (Music spec); Artists finds artists' photos and bios and AlbumTyper
	// albums' types (both may be nil).
	Music      MusicStore
	Artists    ArtistFinder
	AlbumTyper AlbumTyper
	Remote     *RemoteControl
	Devices    DeviceStore
	RemoveFile func(path string) error
	// Watching keeps each person's watched marks, watchlist, Remove from
	// Continue and play history; nil turns them off.
	Watching WatchingStore
	// EpisodeOrders lists and changes shows' episode orders; nil without
	// TMDb.
	EpisodeOrders EpisodeOrders
	// Fix searches and fixes one title's match by hand; nil turns it off.
	// AfterMatch runs (in the background) after a title's match changed, so
	// the cache can look it up.
	Fix        TitleMatcher
	AfterMatch func()
	// AfterJob runs (in the background) when a scan or match finishes,
	// so work that waits for ingestion (pHashes) starts.
	AfterJob func()
	// AnalysisChanged runs (in the background) when analysis settings
	// change or files are queued for Run now.
	AnalysisChanged func()
	// ArtStore keeps art a person chose or uploaded; Artwork lists what the
	// sources have. Nil ArtStore turns art editing off.
	ArtStore ArtStore
	Artwork  ArtFinder
	// Files moves files between editions and titles by hand; nil turns it
	// off.
	Files FileMover
	// Pictures serves Pictures libraries; nil turns them off.
	Pictures *Pictures
	// Updates is the update check; nil leaves it out.
	Updates *Updates
	// Recommend reads libraries' Recommended rows; nil leaves them out.
	Recommend RecommendStore
	// HomeVideos serves personal videos' and adult clips' events and
	// edits; nil leaves them out.
	HomeVideos HomeVideoStore
	// Books serves book and audiobook series and author pages; nil leaves
	// them out.
	Books BookStore
	// Images keeps every picture pages show on this server; nil sends the
	// sources' own addresses.
	Images *imagecache.Store
	// IsDir checks that a library folder exists; defaults to os.Stat.
	IsDir func(path string) bool
	// UI serves the web app for every other GET request; nil for none.
	UI http.Handler
	// Playback plays files; nil disables it.
	Playback *Playback
	// Cache is the CineVault Cache client; nil disables its endpoints.
	Cache CacheService
	// TitleCacheKey gives a title's cache key, false when it has none.
	TitleCacheKey func(ctx context.Context, titleID int64) (cacheapi.Key, bool, error)
	Log           *slog.Logger
}

// LibraryStore is what the library endpoints need from the database.
type LibraryStore interface {
	CreateLibrary(ctx context.Context, lib catalog.Library) (catalog.Library, error)
	Libraries(ctx context.Context) ([]catalog.Library, error)
	Library(ctx context.Context, id int64) (catalog.Library, error)
	LibraryTitles(ctx context.Context, libraryID int64) ([]catalog.Title, error)
	// BrowseTitles returns a page of a library in the query's order and
	// filters, and whether more follow; LibraryLetters counts the titles
	// that pass the filters by letter; LibraryFacets lists what the
	// library's titles can be filtered by.
	BrowseTitles(ctx context.Context, libraryID int64, q catalog.BrowseQuery) ([]catalog.Title, bool, error)
	LibraryLetters(ctx context.Context, libraryID int64, q catalog.BrowseQuery) ([]catalog.LetterCount, error)
	LibraryFacets(ctx context.Context, libraryID int64, q catalog.BrowseQuery) (catalog.Facets, error)
	// Title returns one title, or catalog.ErrNotFound.
	Title(ctx context.Context, id int64) (catalog.Title, error)
	// TitleEpisodes returns a show's seasons and episodes, or catalog.ErrNotFound.
	TitleEpisodes(ctx context.Context, titleID int64) ([]catalog.Season, error)
	// AlbumTracks returns an album's tracks per edition, or catalog.ErrNotFound.
	AlbumTracks(ctx context.Context, titleID int64) ([]catalog.AlbumEdition, error)
	// Progress and SaveProgress keep where playback of a title stopped.
	Progress(ctx context.Context, titleID int64) (catalog.Progress, bool, error)
	SaveProgress(ctx context.Context, titleID int64, p catalog.Progress) (catalog.Progress, error)
	// EditTitle saves a person's edit and locks the fields it changes.
	EditTitle(ctx context.Context, titleID int64, e catalog.TitleEdit) error
	// SetTitleLocks replaces a title's whole-title and field locks.
	SetTitleLocks(ctx context.Context, titleID int64, l catalog.TitleLocks) (catalog.TitleLocks, error)
	// SetPreferLocalMetadata sets whether a library's files win over lookups.
	SetPreferLocalMetadata(ctx context.Context, libraryID int64, prefer bool) (catalog.Library, error)
	// RateTitles rates every title a browse query finds by hand.
	RateTitles(ctx context.Context, libraryID int64, q catalog.BrowseQuery, region, rating string) (int, error)
	// SetLibrarySubtitleLanguages sets a library's subtitle languages (nil:
	// the server's).
	SetLibrarySubtitleLanguages(ctx context.Context, libraryID int64, langs []string) (catalog.Library, error)
	// SetLibraryOnHome sets whether a library's titles show on Home.
	SetLibraryOnHome(ctx context.Context, libraryID int64, on bool) (catalog.Library, error)
	// SetUnratedMinAge sets what a library's unrated titles count as.
	SetUnratedMinAge(ctx context.Context, libraryID int64, age *int) (catalog.Library, error)
	// SpaceUsed is each library's space as of its last scan, and the
	// total with each file once.
	SpaceUsed(ctx context.Context) (catalog.SpaceUsed, error)
	// SetLibraryFolders renames a library and sets its folders
	// (catalog.ErrConflict: the name is taken).
	SetLibraryFolders(ctx context.Context, libraryID int64, name string, paths []string) (catalog.Library, error)
	// SetLibraryAnalysis turns analysis tasks on or off for a library
	// (nil: follow the server).
	SetLibraryAnalysis(ctx context.Context, libraryID int64, set map[string]*bool) (catalog.Library, error)
	// SetRetryNotFoundDays sets how often "not found" titles are retried.
	SetRetryNotFoundDays(ctx context.Context, libraryID int64, days int) (catalog.Library, error)
	// LibrariesDueForRetry and RetryNotFound look "not found" titles up
	// again on each library's schedule.
	LibrariesDueForRetry(ctx context.Context) ([]catalog.Library, error)
	RetryNotFound(ctx context.Context, libraryID int64, days int) (int, error)
	// SetPosterOverlays saves a library's overlay layout (nil: the default).
	SetPosterOverlays(ctx context.Context, libraryID int64, layout []byte) (catalog.Library, error)
	// DeleteLibrary deletes a library and its titles, first keeping what
	// keep asks for; catalog.ErrNotFound for an unknown library.
	DeleteLibrary(ctx context.Context, libraryID int64, keep catalog.Keep) (catalog.Deleted, error)
	// Kept is what deleted libraries left waiting; ForgetKept drops it.
	Kept(ctx context.Context) (catalog.Kept, error)
	ForgetKept(ctx context.Context) error
}

// Lookup matches one media type's libraries to an outside source.
type Lookup struct {
	// Match matches unmatched titles.
	Match func(ctx context.Context, libraryID int64) (match.Result, error)
	// Rematch matches every title again (locked ones excepted).
	Rematch func(ctx context.Context, libraryID int64) (match.Result, error)
}

// Server serves the CineVault API.
type Server struct {
	opt Options
	// scanning is held while a scan or match runs, so hand matches wait.
	scanning sync.Mutex
	jobs     jobQueue
	dups     dupRunner
	chans    channelLoop
	// outside slows failed sign-ins from one outside address.
	outside *auth.Limiter
	// dupsWait makes Find duplicates answer when it's done (tests).
	dupsWait *struct{}
}

// New creates a Server.
func New(opt Options) *Server {
	if opt.Log == nil {
		opt.Log = slog.Default()
	}
	if opt.IsDir == nil {
		opt.IsDir = func(path string) bool {
			st, err := os.Stat(path)
			return err == nil && st.IsDir()
		}
	}
	return &Server{opt: opt}
}

// Handler returns the HTTP routes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.health)
	mux.HandleFunc("GET /api/edition-types", s.editionTypes)
	mux.HandleFunc("GET /api/libraries", s.listLibraries)
	mux.HandleFunc("GET /api/libraries/usage", s.spaceUsed)
	mux.HandleFunc("POST /api/libraries", s.createLibrary)
	mux.HandleFunc("PATCH /api/libraries/{id}", s.updateLibrary)
	mux.HandleFunc("DELETE /api/libraries/{id}", s.deleteLibrary)
	mux.HandleFunc("PUT /api/libraries/{id}/overlays", s.setPosterOverlays)
	mux.HandleFunc("GET /api/folders", s.listFolders)
	if s.opt.MetadataKeys != nil {
		mux.HandleFunc("GET /api/settings/metadata-keys", s.getMetadataKeys)
		mux.HandleFunc("PUT /api/settings/metadata-keys/{id}", s.putMetadataKey)
		mux.HandleFunc("DELETE /api/settings/metadata-keys/{id}", s.deleteMetadataKey)
	}
	mux.HandleFunc("GET /api/home", s.getHome)
	mux.HandleFunc("GET /api/settings/home", s.getHomeLayout)
	mux.HandleFunc("PUT /api/settings/home", s.putHomeLayout)
	mux.HandleFunc("GET /api/settings/fingerprints", s.getFingerprints)
	mux.HandleFunc("PUT /api/settings/fingerprints", s.putFingerprints)
	s.routeAnalysis(mux)
	mux.HandleFunc("GET /api/collections", s.listCollections)
	mux.HandleFunc("POST /api/collections", s.createCollection)
	mux.HandleFunc("GET /api/collections/{id}", s.getCollection)
	mux.HandleFunc("PATCH /api/collections/{id}", s.editCollection)
	mux.HandleFunc("DELETE /api/collections/{id}", s.deleteCollection)
	mux.HandleFunc("POST /api/collections/{id}/entries", s.addToCollection)
	mux.HandleFunc("DELETE /api/collections/{id}/entries/{entry}", s.removeFromCollection)
	mux.HandleFunc("POST /api/collections/{id}/orders", s.saveCollectionOrder)
	mux.HandleFunc("PUT /api/collections/{id}/orders/{order}", s.saveCollectionOrder)
	mux.HandleFunc("DELETE /api/collections/{id}/orders/{order}", s.deleteCollectionOrder)
	mux.HandleFunc("PUT /api/collections/{id}/choice", s.chooseCollectionOrder)
	mux.HandleFunc("GET /api/settings/profile-lock", s.getProfileLock)
	mux.HandleFunc("PUT /api/settings/profile-lock", s.putProfileLock)
	mux.HandleFunc("GET /api/settings/collections", s.getCollectionSettings)
	mux.HandleFunc("PUT /api/settings/collections", s.putCollectionSettings)
	mux.HandleFunc("POST /api/libraries/{id}/rate", s.rateTitles)
	mux.HandleFunc("GET /api/me/home", s.getMyHome)
	mux.HandleFunc("PUT /api/me/home", s.putMyHome)
	mux.HandleFunc("DELETE /api/me/home", s.putMyHome)
	mux.HandleFunc("GET /api/settings/display", s.getDisplay)
	mux.HandleFunc("PUT /api/settings/display", s.putDisplay)
	mux.HandleFunc("GET /api/settings/sources", s.getSources)
	mux.HandleFunc("PUT /api/settings/sources", s.putSources)
	mux.HandleFunc("GET /api/jobs", s.listJobs)
	mux.HandleFunc("GET /api/titles/{id}/episode-orders", s.episodeOrders)
	mux.HandleFunc("PUT /api/titles/{id}/episode-order", s.setEpisodeOrder)
	mux.HandleFunc("DELETE /api/jobs/{id}", s.stopJob)
	mux.HandleFunc("GET /api/kept", s.kept)
	mux.HandleFunc("DELETE /api/kept", s.forgetKept)
	mux.HandleFunc("PATCH /api/titles/{id}", s.editTitle)
	mux.HandleFunc("GET /api/titles/{id}", s.getTitle)
	s.routeFiles(mux)
	s.routePictures(mux)
	s.routeUpdates(mux)
	s.routeRecommend(mux)
	s.routeHomeVideos(mux)
	s.routeBooks(mux)
	mux.HandleFunc("GET /api/titles/{id}/match", s.searchTitleMatch)
	mux.HandleFunc("POST /api/titles/{id}/match", s.applyTitleMatch)
	mux.HandleFunc("POST /api/titles/{id}/refresh", s.refreshTitleMatch)
	mux.HandleFunc("GET /api/titles/{id}/art", s.titleArt)
	mux.HandleFunc("PUT /api/titles/{id}/art", s.setTitleArt)
	mux.HandleFunc("DELETE /api/titles/{id}/art", s.clearTitleArt)
	mux.HandleFunc("POST /api/titles/{id}/art/upload", s.uploadTitleArt)
	mux.HandleFunc("GET /api/art/{id}", s.serveArt)
	if s.opt.Images != nil {
		mux.Handle("GET "+s.opt.Images.Prefix, s.opt.Images.Handler())
	}
	mux.HandleFunc("PUT /api/titles/{id}/locks", s.setTitleLocks)
	mux.HandleFunc("GET /api/libraries/{id}/titles", s.libraryTitles)
	mux.HandleFunc("GET /api/libraries/{id}/browse", s.browseLibrary)
	mux.HandleFunc("POST /api/libraries/{id}/scan", s.scanLibrary)
	mux.HandleFunc("POST /api/libraries/{id}/match", s.matchLibrary)
	mux.HandleFunc("POST /api/libraries/{id}/rematch", s.rematchLibrary)
	mux.HandleFunc("GET /api/titles/{id}/episodes", s.titleEpisodes)
	mux.HandleFunc("POST /api/playback", s.startPlayback)
	mux.HandleFunc("GET /api/playback/{session}/{file}", s.playbackFile)
	mux.HandleFunc("DELETE /api/playback/{session}", s.stopPlayback)
	mux.HandleFunc("GET /api/versions/{id}/file", s.versionFile)
	s.subtitleRoutes(mux)
	s.subtitleDownloadRoutes(mux)
	mux.HandleFunc("GET /api/versions/{id}/thumb", s.versionThumb)
	mux.HandleFunc("GET /api/versions/{id}/cover", s.versionCover)
	mux.HandleFunc("GET /api/versions/{id}/pages/{n}", s.versionPage)
	mux.HandleFunc("GET /api/titles/{id}/tracks", s.albumTracks)
	s.watchingRoutes(mux)
	s.duplicateRoutes(mux)
	s.channelRoutes(mux)
	mux.HandleFunc("GET /api/titles/{id}/progress", s.getProgress)
	mux.HandleFunc("PUT /api/titles/{id}/progress", s.putProgress)
	mux.HandleFunc("GET /api/cache", s.cacheStatus)
	mux.HandleFunc("PUT /api/cache/settings", s.cacheSettings)
	mux.HandleFunc("PUT /api/cache/token", s.cacheSetToken)
	mux.HandleFunc("DELETE /api/cache/token", s.cacheClearToken)
	mux.HandleFunc("POST /api/cache/check", s.cacheCheck)
	mux.HandleFunc("POST /api/titles/{id}/report", s.cacheReport)
	if s.opt.UI != nil {
		// GET only, so a wrong method on an API route still gets 405.
		mux.Handle("GET /", s.opt.UI)
	}
	s.remoteRoutes(mux)
	s.musicRoutes(mux)
	if s.opt.Accounts == nil {
		return mux
	}
	s.accountRoutes(mux)
	return s.guard(mux)
}

type dbStatus struct {
	Reachable     bool   `json:"reachable"`
	SchemaVersion int    `json:"schema_version"`
	Error         string `json:"error,omitempty"`
}

type playbackStatus struct {
	// Encoder is the H.264 encoder used for conversion, e.g. "h264_nvenc".
	Encoder string `json:"encoder,omitempty"`
	Device  string `json:"device,omitempty"`
	Ready   bool   `json:"ready"`
	Note    string `json:"note,omitempty"`
}

type metadataStatus struct {
	// TMDbConfigured is true when a TMDb token is set, so titles get matched.
	TMDbConfigured bool `json:"tmdb_configured"`
	// ComicVineConfigured is true when a Comic Vine key is set, so comic
	// series get matched.
	ComicVineConfigured bool `json:"comicvine_configured"`
}

type healthResponse struct {
	Status    string         `json:"status"`
	Version   string         `json:"version"`
	Commit    string         `json:"commit,omitempty"`
	Time      time.Time      `json:"time"`
	Database  dbStatus       `json:"database"`
	Metadata  metadataStatus `json:"metadata"`
	Playback  playbackStatus `json:"playback"`
	Transcode Capabilities   `json:"transcode"`
}

// health reports "ok" when the database is reachable and FFmpeg was found,
// and "degraded" otherwise. It never exposes credentials.
func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	resp := healthResponse{
		Status:    "ok",
		Version:   s.opt.Version,
		Commit:    s.opt.Commit,
		Time:      time.Now().UTC(),
		Transcode: s.opt.Caps,
		Database:  dbStatus{SchemaVersion: s.opt.SchemaVersion},
		Metadata:  metadataStatus{TMDbConfigured: s.opt.Match != nil, ComicVineConfigured: s.opt.Lookups["comic"].Match != nil},
	}
	if pb := s.opt.Playback; pb != nil {
		resp.Playback = playbackStatus{Ready: pb.EncoderOK, Note: pb.Note}
		if pb.EncoderOK {
			resp.Playback.Encoder, resp.Playback.Device = pb.Encoder.Name, pb.Encoder.DeviceName
		}
	}
	if err := s.opt.PingDB(ctx); err != nil {
		resp.Database.Error = "cannot connect to " + s.opt.DBAddr
		resp.Status = "degraded"
	} else {
		resp.Database.Reachable = true
	}
	if !s.opt.Caps.FFmpeg.Found {
		resp.Status = "degraded"
	}

	code := http.StatusOK
	if resp.Status != "ok" {
		code = http.StatusServiceUnavailable
	}
	writeJSON(w, code, resp)
}

// editionTypes lists the Edition List. Optional query parameters:
// media_type (movie, tv, music, audiobook, book) and include_hidden=true.
func (s *Server) editionTypes(w http.ResponseWriter, r *http.Request) {
	media := r.URL.Query().Get("media_type")
	if media != "" && !catalog.ValidMediaType(media) {
		writeError(w, http.StatusBadRequest, "media_type must be one of movie, tv, music, audiobook, book")
		return
	}
	includeHidden := r.URL.Query().Get("include_hidden") == "true"

	all, err := s.opt.EditionTypes(r.Context())
	if err != nil {
		s.opt.Log.Error("list edition types", "error", err)
		writeError(w, http.StatusInternalServerError, "could not read the Edition List")
		return
	}
	out := []catalog.EditionType{}
	for _, e := range all {
		if (media == "" || e.AppliesTo(media)) && (includeHidden || !e.Hidden) {
			out = append(out, e)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}
