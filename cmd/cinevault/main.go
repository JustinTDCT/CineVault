// Command cinevault runs the CineVault media server.
package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"github.com/JustinTDCT/CineVault/internal/acoustid"
	"github.com/JustinTDCT/CineVault/internal/analysis"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/JustinTDCT/CineVault/internal/artistinfo"
	"github.com/JustinTDCT/CineVault/internal/artwork"
	"github.com/JustinTDCT/CineVault/internal/audible"
	"github.com/JustinTDCT/CineVault/internal/auth"
	"github.com/JustinTDCT/CineVault/internal/cachesync"
	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/collections"
	"github.com/JustinTDCT/CineVault/internal/comic"
	"github.com/JustinTDCT/CineVault/internal/comicvine"
	"github.com/JustinTDCT/CineVault/internal/config"
	"github.com/JustinTDCT/CineVault/internal/db"
	"github.com/JustinTDCT/CineVault/internal/googlebooks"
	"github.com/JustinTDCT/CineVault/internal/match"
	"github.com/JustinTDCT/CineVault/internal/mediainfo"
	"github.com/JustinTDCT/CineVault/internal/metakeys"
	"github.com/JustinTDCT/CineVault/internal/musicbrainz"
	"github.com/JustinTDCT/CineVault/internal/openlibrary"
	"github.com/JustinTDCT/CineVault/internal/phash"
	"github.com/JustinTDCT/CineVault/internal/picture"
	"github.com/JustinTDCT/CineVault/internal/probe"
	"github.com/JustinTDCT/CineVault/internal/remote"
	"github.com/JustinTDCT/CineVault/internal/scan"
	"github.com/JustinTDCT/CineVault/internal/server"
	"github.com/JustinTDCT/CineVault/internal/subfetch"
	"github.com/JustinTDCT/CineVault/internal/subsync"
	"github.com/JustinTDCT/CineVault/internal/subtitles"
	"github.com/JustinTDCT/CineVault/internal/thumb"
	"github.com/JustinTDCT/CineVault/internal/tmdb"
	"github.com/JustinTDCT/CineVault/internal/transcode"
	"github.com/JustinTDCT/CineVault/internal/tvdb"
	"github.com/JustinTDCT/CineVault/internal/updates"
	"github.com/JustinTDCT/CineVault/internal/webui"
	"github.com/JustinTDCT/CineVault/pkg/cacheapi"
	"github.com/JustinTDCT/CineVault/pkg/imagecache"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

// commit is the git commit the build came from, set the same way.
var commit = ""

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(log); err != nil {
		log.Error("cinevault stopped", "error", err)
		os.Exit(1)
	}
}

// settingSources keeps the metadata source choices (Settings → General).
const settingSources = "metadata.sources"

// settingDisplay keeps the display choices: the rating region.
const settingDisplay = "display"

// settingMaps keeps where the Pictures map's tiles come from (off until an
// admin chooses).
const settingMaps = "maps"

// settingUpdates says whether the server checks GitHub for updates.
const settingUpdates = "updates"

// settingRemote keeps Settings → Remote access (HTTPS, home networks).
const settingRemote = "remote"

// settingHome keeps Home's layout: which rows show, in what order.
const settingHome = "home"

func run(log *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	dbAddr, _ := config.DatabaseAddress(cfg.DatabaseURL)

	log.Info("starting cinevault", "version", version, "commit", commit, "listen", cfg.Listen)

	startCtx, cancelStart := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancelStart()
	database, err := db.Open(startCtx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("database at %s: %w", dbAddr, err)
	}
	defer database.Close()

	mig, err := database.Migrate(startCtx)
	if err != nil {
		return err
	}
	for _, m := range mig.Applied {
		log.Info("applied database migration", "version", m.Version, "name", m.Name)
	}
	log.Info("database ready", "address", dbAddr, "schema_version", mig.Current)

	caps := probeCapabilities(cfg)
	logCapabilities(log, caps)

	comics := &comic.Reader{CacheDir: filepath.Join(cfg.CacheDir, "comics")}
	if comics.Available() {
		log.Info("comics", "cbr_cb7", "bsdtar")
	} else {
		log.Warn("comics: CBR and CB7 files need bsdtar; CBZ works without it", "install", "sudo apt install libarchive-tools")
	}
	scanner := scan.Scanner{
		Store:  database,
		Prober: mediainfo.FFprobe{Path: cfg.FFprobePath, Run: probe.ExecRunner},
		Comics: comics,
	}

	pref, err := transcode.ParsePreference(cfg.TranscodeMode, cfg.TranscodeGPU)
	if err != nil {
		return err
	}
	enc, note, encOK := transcode.SelectH264(caps.FFmpeg.Encoders, pref)
	switch {
	case !encOK:
		log.Warn("playback: no working H.264 encoder; only files the player supports will play", "reason", note)
	case note != "":
		log.Warn("playback", "encoder", enc.Name, "device", enc.DeviceName, "note", note)
	default:
		log.Info("playback", "encoder", enc.Name, "device", enc.DeviceName, "mode", pref.Mode)
	}
	streamer := &transcode.Manager{
		FFmpeg: cfg.FFmpegPath, WorkDir: cfg.TranscodeDir, Log: log,
		PauseAhead: cfg.PauseAhead, ResumeAhead: cfg.ResumeAhead, KeepBehind: cfg.KeepBehind,
	}
	if err := prepareTranscodeDir(cfg.TranscodeDir); err != nil {
		return err
	}

	// Metadata keys (decision 0004): yours from Settings → Metadata, else
	// the environment's, else this release's built-in ones.
	keys := metakeys.New(database, os.Getenv)
	if err := keys.Load(startCtx); err != nil {
		return fmt.Errorf("metadata keys: %w", err)
	}

	cache := &cachesync.Service{
		Store: database,
		Client: &cacheapi.Client{
			BaseURL: cfg.CacheURL, Token: cfg.CacheToken, UserAgent: "CineVault/" + version,
		},
		Log: log,
	}
	initCtx, cancelInit := context.WithTimeout(context.Background(), 5*time.Second)
	err = cache.Init(initCtx)
	cancelInit()
	if err != nil {
		return fmt.Errorf("cache settings: %w", err)
	}
	switch {
	case !cache.Enabled():
		log.Info("cinevault cache", "url", cfg.CacheURL, "enabled", false, "note", "turned off in Settings")
	case cache.Subscribed():
		log.Info("cinevault cache", "url", cfg.CacheURL, "subscribed", true)
	default:
		log.Info("cinevault cache", "url", cfg.CacheURL, "subscribed", false, "note", "no token in Settings or CINEVAULT_CACHE_TOKEN; titles are only shared with the cache, if sharing is on")
	}

	// Every picture pages show is downloaded once and served from here.
	images, err := imageStore(database, filepath.Join(cfg.CacheDir, "images"), "CineVault/"+version, log)
	if err != nil {
		return fmt.Errorf("image store: %w", err)
	}
	warm := imageWarmer(database, images, log)
	// Shortly after start, then whenever titles are matched.
	time.AfterFunc(30*time.Second, warm)

	var matchFn func(context.Context, int64) (match.Result, error)
	// Fix Match (one title by hand) uses the same sources as the libraries.
	fixer := match.Fixer{Store: database, Finders: map[string]match.Finder{}}
	// The Edit dialog's poster and background choices.
	art := artwork.Finder{}
	// Shows' episode orders: TMDb's, plus TheTVDB's with a key.
	var episodeOrders server.EpisodeOrders
	// Collections made from TMDb's (Settings → General), on by default.
	const settingCollections = "collections"
	collectionsAuto := func(ctx context.Context) bool {
		v := struct {
			Auto *bool `json:"auto"`
		}{}
		if _, err := database.Setting(ctx, settingCollections, &v); err != nil || v.Auto == nil {
			return err == nil
		}
		return *v.Auto
	}
	autoCollections := &collections.Auto{Store: database, Enabled: collectionsAuto, Log: log}
	if keys.Get("tmdb") != "" {
		tmdbClient := tmdb.New("")
		tmdbClient.TokenFunc = keys.Func("tmdb")
		autoCollections.TMDb = tmdbClient
		fixer.TMDb = tmdbClient
		art.TMDb = tmdbClient
		orders := &match.Orders{Store: database, TMDb: tmdbClient}
		if keys.Get("tvdb") != "" {
			orders.TVDB = &tvdb.Client{KeyFunc: keys.Func("tvdb"), PINFunc: keys.Func("tvdb_pin"), UserAgent: "CineVault/" + version}
		}
		episodeOrders = orders
		fixer.Orders = orders
		matcher := match.Matcher{Store: database, Source: tmdbClient, Orders: orders}
		matchFn = func(ctx context.Context, libraryID int64) (match.Result, error) {
			res, err := matcher.MatchLibrary(ctx, libraryID)
			if err == nil {
				// Look the new titles up in the cache without holding up the scan.
				go func() {
					c, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
					defer cancel()
					cache.LookupNew(c)
					warm()
					warm()
				}()
				// Movies just matched may belong to TMDb collections.
				autoCollections.Kick()
			}
			return res, err
		}
		log.Info("metadata", "source", "TMDb", "tvdb_orders", keys.Get("tvdb") != "")
	} else {
		log.Warn("metadata: no TMDb key (Settings → Metadata, or CINEVAULT_TMDB_TOKEN); titles won't be matched to TMDb until one is set and the server restarts")
	}

	// Music videos are matched to MusicBrainz (no key needed), which gives
	// the CineVault Cache its key for them (cache decision 11).
	mbClient := &musicbrainz.Client{UserAgent: "CineVault/" + version + " ( https://github.com/JustinTDCT/CineVault )"}
	// Music videos' genres and albums' full release dates, filled in from
	// MusicBrainz in the background: a minute after start, after each match
	// and every hour, one run at a time; after an error, again in 15 minutes.
	var filling atomic.Bool
	var fill func()
	fill = func() {
		if !filling.CompareAndSwap(false, true) {
			return
		}
		go func() {
			defer filling.Store(false)
			c, cancel := context.WithTimeout(context.Background(), 6*time.Hour)
			defer cancel()
			res, err := match.Filler{Store: database, MB: mbClient}.Run(c)
			if res.Videos+res.Albums > 0 || err != nil {
				log.Info("filled in from MusicBrainz", "music_videos", res.Videos, "albums", res.Albums, "error", err)
			}
			if err != nil {
				time.AfterFunc(15*time.Minute, fill)
			}
		}()
	}
	time.AfterFunc(time.Minute, fill)
	go func() {
		for range time.Tick(time.Hour) {
			fill()
		}
	}()
	mvMatcher := match.MusicVideoMatcher{Store: database, Source: mbClient}
	fixer.MusicVideos = mbClient
	art.CoverArt = mbClient
	lookupAfter := func(res match.Result, err error) (match.Result, error) {
		if err == nil && res.Matched > 0 {
			go func() {
				c, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
				defer cancel()
				cache.LookupNew(c)
				warm()
			}()
		}
		return res, err
	}
	matchMusicVideos := func(ctx context.Context, libraryID int64) (match.Result, error) {
		return lookupAfter(mvMatcher.MatchLibrary(ctx, libraryID))
	}
	rematchMusicVideos := func(ctx context.Context, libraryID int64) (match.Result, error) {
		return lookupAfter(mvMatcher.RematchLibrary(ctx, libraryID))
	}

	// Albums (MusicBrainz, sharing the music video client's limiter), books
	// and audiobooks (Open Library), comic series (Comic Vine, with a key).
	agent := "CineVault/" + version + " ( https://github.com/JustinTDCT/CineVault )"
	lookups := map[string]server.Lookup{}
	addLookup := func(mediaType string, f match.Finder) {
		fixer.Finders[mediaType] = f
		m := match.LookupMatcher{Store: database, Finder: f}
		lookups[mediaType] = server.Lookup{
			Match: func(ctx context.Context, id int64) (match.Result, error) {
				return lookupAfter(m.MatchLibrary(ctx, id))
			},
			Rematch: func(ctx context.Context, id int64) (match.Result, error) {
				return lookupAfter(m.RematchLibrary(ctx, id))
			},
		}
	}
	addLookup("music", match.AlbumFinder{MB: mbClient})
	// Albums matched to the same MusicBrainz album are joined into one
	// after every music match, and once now for what's already there.
	joinAfter := func(run func(context.Context, int64) (match.Result, error)) func(context.Context, int64) (match.Result, error) {
		return func(ctx context.Context, id int64) (match.Result, error) {
			res, err := run(ctx, id)
			if err == nil {
				if n, jerr := database.JoinAlbums(ctx, id); jerr != nil {
					log.Warn("join albums", "library_id", id, "error", jerr)
				} else if n > 0 {
					log.Info("joined albums", "library_id", id, "joined", n)
				}
			}
			return res, err
		}
	}
	music := lookups["music"]
	music.Match, music.Rematch = joinAfter(music.Match), joinAfter(music.Rematch)
	lookups["music"] = music
	go func() {
		c, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		if n, err := database.JoinAlbums(c, 0); err != nil {
			log.Warn("join albums", "error", err)
		} else if n > 0 {
			log.Info("joined albums", "joined", n)
		}
	}()
	olClient := &openlibrary.Client{UserAgent: agent}
	art.OpenLibrary = olClient
	// Books and audiobooks try one source after another (docs/decisions/0002):
	// Audible by the files' ASIN (audiobooks, only when turned on), Open
	// Library (by ISBN, then title), then Google Books. Only Open Library
	// matches go to the cache.
	books := match.BookFinder{OL: olClient}
	google := match.GoogleBooksFinder{GB: &googlebooks.Client{KeyFunc: keys.Func("googlebooks"), UserAgent: agent}}
	var audibleOn atomic.Bool
	var sources server.MetadataSources
	srcCtx, cancelSrc := context.WithTimeout(context.Background(), 5*time.Second)
	if _, err := database.Setting(srcCtx, settingSources, &sources); err != nil {
		log.Warn("load metadata sources", "error", err)
	}
	cancelSrc()
	audibleOn.Store(sources.Audible)
	// Where the Pictures map's tiles come from (off until chosen).
	var updatesOn atomic.Bool
	updatesOn.Store(true)
	{
		c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		var u struct {
			Checking bool `json:"checking"`
		}
		if ok, err := database.Setting(c, settingUpdates, &u); err == nil && ok {
			updatesOn.Store(u.Checking)
		}
		cancel()
	}
	checker := &updates.Checker{Repo: "JustinTDCT/CineVault", Branch: "main", Version: version, Commit: commit,
		UserAgent: "CineVault/" + version, MinGap: 10 * time.Minute, Enabled: updatesOn.Load}
	var mapsSet atomic.Value
	mapsSet.Store(server.MapSettings{Tiles: "off"})
	{
		var m server.MapSettings
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if ok, err := database.Setting(c, settingMaps, &m); err != nil {
			log.Warn("load the map setting", "error", err)
		} else if ok {
			mapsSet.Store(m)
		}
		cancel()
	}

	// Remote access: HTTPS and which addresses count as home.
	var remoteSet atomic.Value
	remoteSet.Store(remote.Settings{}.Defaulted())
	{
		var rs remote.Settings
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if ok, err := database.Setting(c, settingRemote, &rs); err != nil {
			log.Warn("load remote access settings", "error", err)
		} else if ok {
			remoteSet.Store(rs.Defaulted())
		}
		cancel()
	}
	certs := &remote.Certs{Dir: filepath.Join(cfg.DataDir, "tls"), Log: log}
	listeners := &remote.Listeners{Certs: certs, Log: log}
	router := &remote.Router{Log: log}
	applyRemote := func(rs remote.Settings) {
		router.Apply(rs)
		if err := certs.Apply(rs); err != nil && rs.ServesTLS() {
			log.Warn("https: certificate", "error", err)
		}
		listeners.Apply(rs)
		go func() {
			_ = certs.PointNow(context.Background())
			if rs.Mode == remote.ModeLetsEncrypt {
				_ = certs.Renew(context.Background(), false)
			}
		}()
	}
	var display atomic.Value
	display.Store(server.Display{RatingRegion: server.DefaultRatingRegion})
	{
		var d server.Display
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if ok, err := database.Setting(c, settingDisplay, &d); err != nil {
			log.Warn("load display settings", "error", err)
		} else if ok && d.RatingRegion != "" {
			display.Store(d)
			catalog.SetExplicitAge(d.ExplicitAge)
		}
		cancel()
	}
	audibleFinder := match.AudibleFinder{A: &audible.Client{UserAgent: agent}, On: audibleOn.Load}
	addLookup("book", match.Tiered{Tiers: []match.Finder{books, google}})
	addLookup("audiobook", match.Tiered{Tiers: []match.Finder{audibleFinder, books, google}})
	log.Info("metadata", "books", "Open Library, Google Books", "google_books_key", keys.Get("googlebooks") != "", "audible", sources.Audible)
	// Comic issues' release dates from Comic Vine, for issues whose files
	// don't say: a minute after start, after each match and every hour, one
	// run at a time; after an error, again in 15 minutes.
	var dateIssues func()
	dateIssues = func() {}
	if keys.Get("comicvine") != "" {
		cv := &comicvine.Client{KeyFunc: keys.Func("comicvine"), UserAgent: agent}
		addLookup("comic", match.ComicFinder{CV: cv})
		log.Info("metadata", "source", "Comic Vine")
		var dating atomic.Bool
		dateIssues = func() {
			if !dating.CompareAndSwap(false, true) {
				return
			}
			go func() {
				defer dating.Store(false)
				c, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
				defer cancel()
				n, err := match.IssueDater{Store: database, CV: cv}.Run(c)
				if n > 0 || err != nil {
					log.Info("comic issue dates from Comic Vine", "series", n, "error", err)
				}
				if err != nil {
					time.AfterFunc(15*time.Minute, dateIssues)
				}
			}()
		}
		time.AfterFunc(time.Minute, dateIssues)
		go func() {
			for range time.Tick(time.Hour) {
				dateIssues()
			}
		}()
	} else {
		log.Info("metadata: CINEVAULT_COMICVINE_KEY not set; comic series aren't matched to Comic Vine")
	}

	// Accounts (decisions 11–13): until the owner exists, a one-time setup
	// code is printed here, and making the owner needs it.
	var setupCode atomic.Value
	setupCode.Store("")
	{
		c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		n, err := database.CountUsers(c)
		cancel()
		if err != nil {
			return fmt.Errorf("count accounts: %w", err)
		}
		if n == 0 {
			code, err := auth.NewSetupCode()
			if err != nil {
				return err
			}
			setupCode.Store(code)
			log.Warn("no owner account yet: open the web app and make one with this setup code", "setup_code", code)
		}
	}
	// When a chosen profile goes back to "Who's watching?" (Settings →
	// Users), kept in memory: it's read on every request.
	const settingProfileLock = "profile_lock"
	var profileLock atomic.Pointer[auth.ProfileLock]
	{
		l := auth.DefaultProfileLock
		if _, err := database.Setting(context.Background(), settingProfileLock, &l); err != nil {
			log.Warn("profile lock setting", "error", err)
		}
		profileLock.Store(&l)
	}
	accounts := &server.Accounts{Store: database,
		SetupCode: func() string { return setupCode.Load().(string) },
		SetupDone: func() { setupCode.Store("") },
		Lock:      func(context.Context) auth.ProfileLock { return *profileLock.Load() },
		SaveLock: func(ctx context.Context, l auth.ProfileLock) error {
			if err := database.SaveSetting(ctx, settingProfileLock, l); err != nil {
				return err
			}
			profileLock.Store(&l)
			return nil
		}}

	// Settings → Analysis: each task on or off for the server ("analysis"
	// setting); each library can choose for itself. Identifying songs and music videos
	// by their sound (fpcalc + AcoustID) and gathering pHashes are built.
	const settingAnalysis = "analysis"
	analysisSettings := func(ctx context.Context) (analysis.Settings, error) {
		v := analysis.Settings{}
		_, err := database.Setting(ctx, settingAnalysis, &v)
		return v, err
	}
	analysisOpt := &server.Analysis{
		Settings: analysisSettings,
		Save: func(ctx context.Context, s analysis.Settings) error {
			return database.SaveSetting(ctx, settingAnalysis, s)
		},
	}
	printsOn := func(ctx context.Context) bool {
		s, err := analysisSettings(ctx)
		return err == nil && s.On(analysis.Fingerprint)
	}
	prints := &acoustid.Worker{Store: database, Enabled: printsOn, Log: log,
		ByType: func(ctx context.Context) map[string]bool {
			s, err := analysisSettings(ctx)
			if err != nil {
				return map[string]bool{}
			}
			return s.ByKind(analysis.Fingerprint)
		},
		Anywhere: func(ctx context.Context, byType map[string]bool) bool {
			on, err := database.AnalysisAnywhere(ctx, analysis.Fingerprint, byType)
			return err == nil && on
		},
		Client: &acoustid.Client{AppKey: keys.Func("acoustid_app"), UserKey: keys.Func("acoustid"),
			UserAgent: "CineVault/" + version}}

	// Gather pHash: perceptual hashes of each video, in the background once
	// scans and matches are done. Which libraries gather automatically (and
	// deep scan) comes from the server's and each library's settings; Run now queues
	// files whatever they say.
	phashPlan := func(ctx context.Context) (phash.Plan, error) {
		c, err := analysisSettings(ctx)
		if err != nil {
			return phash.Plan{}, err
		}
		libs, err := database.Libraries(ctx)
		if err != nil {
			return phash.Plan{}, err
		}
		var p phash.Plan
		for _, l := range libs {
			k := l.TheKind()
			if !slices.Contains(analysis.PHashKinds, k) || !analysis.On(c, l.Analysis, analysis.PHash) {
				continue
			}
			p.Quick = append(p.Quick, l.ID)
			if analysis.On(c, l.Analysis, analysis.PHashDeep) {
				p.Deep = append(p.Deep, l.ID)
			}
		}
		return p, nil
	}
	var api *server.Server
	// Subtitle downloads through the CineVault Cache (Subtitle downloads
	// spec): Settings → Subtitles, a background job, Find subtitles….
	const settingSubtitles = "subtitle_downloads"
	subSettings := func(ctx context.Context) (subfetch.Settings, error) {
		st := subfetch.DefaultSettings()
		_, err := database.Setting(ctx, settingSubtitles, &st)
		return st, err
	}
	saveSubSettings := func(ctx context.Context, st subfetch.Settings) error {
		return database.SaveSetting(ctx, settingSubtitles, st)
	}
	subFinder := &subtitles.Finder{FFmpeg: cfg.FFmpegPath, FFprobe: cfg.FFprobePath, Dir: filepath.Join(cfg.CacheDir, "subtitles")}
	subSync := &subfetch.SyncQueue{Store: database, Log: log, Sync: func(ctx context.Context, video string, srt []byte) ([]byte, int, error) {
		return subsync.Sync(ctx, cfg.FFmpegPath, video, srt)
	}}
	subFetcher := &subfetch.Fetcher{Store: database, DataDir: cfg.DataDir, Sync: subSync, Cache: func() subfetch.Cache {
		if c := cache.SubscribedClient(); c != nil {
			return c
		}
		return nil
	}}
	subJob := &subfetch.Worker{Fetcher: subFetcher, Store: database, Finder: subFinder, Settings: subSettings, Log: log,
		Busy: func() bool { return api != nil && api.Busy() }}

	hashes := &phash.Worker{Store: database, Hasher: phash.FFmpeg{Path: cfg.FFmpegPath}, Plan: phashPlan, Log: log,
		Busy: func() bool { return api != nil && api.Busy() }}
	analysisOpt.PHash = &server.PHashGathering{
		Status: func(ctx context.Context) (server.PHashStatus, error) {
			p, err := phashPlan(ctx)
			if err != nil {
				return server.PHashStatus{}, err
			}
			c, err := database.PHashCounts(ctx, p)
			return server.PHashStatus{Files: c, Worker: hashes.Status()}, err
		},
		Queue: database.QueuePHash,
	}
	if why := prints.Why(context.Background(), time.Now()); why != "" {
		log.Info("fingerprints: songs and music videos aren't identified by their sound", "why", why)
	}
	fingerprints := &server.Fingerprints{
		Enabled: printsOn,
		SetEnabled: func(ctx context.Context, on bool) error {
			s, err := analysisSettings(ctx)
			if err != nil {
				return err
			}
			s[analysis.Fingerprint] = on
			return database.SaveSetting(ctx, settingAnalysis, s)
		},
		Status: func(ctx context.Context) (server.FingerprintStatus, error) {
			c, err := database.FingerprintCounts(ctx)
			return server.FingerprintStatus{Enabled: printsOn(ctx), Waiting: prints.Why(ctx, time.Now()), Files: c, Worker: prints.Status()}, err
		},
	}

	api = server.New(server.Options{
		Fingerprints: fingerprints,
		Analysis:     analysisOpt,
		Collections:  database,
		CollectionSettings: &server.CollectionSettings{
			Auto: collectionsAuto,
			SetAuto: func(ctx context.Context, on bool) error {
				return database.SaveSetting(ctx, settingCollections, map[string]bool{"auto": on})
			},
			Kick: autoCollections.Kick,
		},
		Accounts:           accounts,
		Version:            version,
		Commit:             commit,
		MetadataKeys:       keys,
		DBAddr:             dbAddr,
		Caps:               caps,
		SchemaVersion:      mig.Current,
		PingDB:             database.Ping,
		EditionTypes:       database.EditionTypes,
		Libraries:          database,
		Scan:               scanner.Scan,
		Match:              matchFn,
		MatchMusicVideos:   matchMusicVideos,
		RematchMusicVideos: rematchMusicVideos,
		Lookups:            lookups,
		EpisodeOrders:      episodeOrders,
		Home:               database,
		Watching:           database,
		Duplicates:         database,
		Channels:           database,
		HomeLayout: &server.HomeSettings{
			Get: func(ctx context.Context) (catalog.HomeLayout, error) {
				var l catalog.HomeLayout
				_, err := database.Setting(ctx, settingHome, &l)
				return l, err
			},
			Set: func(ctx context.Context, l catalog.HomeLayout) error {
				return database.SaveSetting(ctx, settingHome, l)
			},
			GetFor: database.UserHomeLayout,
			SetFor: database.SetUserHomeLayout,
		},
		Remote: &server.RemoteControl{
			Get: func() remote.Settings { return remoteSet.Load().(remote.Settings) },
			Set: func(ctx context.Context, rs remote.Settings) error {
				if err := database.SaveSetting(ctx, settingRemote, rs); err != nil {
					return err
				}
				remoteSet.Store(rs)
				applyRemote(rs)
				return nil
			},
			Certs:     certs,
			Listeners: listeners,
			Router:    router,
		},
		Devices: database,
		Music:   database,
		Artists: &artistinfo.Finder{MB: mbClient, UserAgent: "CineVault/" + version + " ( https://github.com/JustinTDCT/CineVault )"},
		AlbumTyper: func(ctx context.Context, id string) (string, string, bool, error) {
			g, ok, err := mbClient.ReleaseGroup(ctx, id)
			return g.Type(), g.ArtistID, ok, err
		},
		Display: &server.DisplaySettings{
			Get: func() server.Display { return display.Load().(server.Display) },
			Set: func(ctx context.Context, d server.Display) error {
				if err := database.SaveSetting(ctx, settingDisplay, d); err != nil {
					return err
				}
				display.Store(d)
				return nil
			},
		},
		Sources: &server.SourceSettings{
			Get: func() server.MetadataSources { return server.MetadataSources{Audible: audibleOn.Load()} },
			Set: func(ctx context.Context, s server.MetadataSources) error {
				if err := database.SaveSetting(ctx, settingSources, s); err != nil {
					return err
				}
				audibleOn.Store(s.Audible)
				log.Info("metadata sources changed", "audible", s.Audible)
				return nil
			},
		},
		Fix:      fixer,
		ArtStore: database,
		Files:    database,
		Pictures: &server.Pictures{List: database.Pictures, File: database.PictureFile,
			Render: &picture.Renderer{FFmpeg: cfg.FFmpegPath, Dir: filepath.Join(cfg.CacheDir, "pictures")},
			Points: database.PicturePoints, Edit: database.EditPictures,
			Maps: func() server.MapSettings { return mapsSet.Load().(server.MapSettings) },
			SetMaps: func(ctx context.Context, m server.MapSettings) error {
				if err := database.SaveSetting(ctx, settingMaps, m); err != nil {
					return err
				}
				mapsSet.Store(m)
				return nil
			}},
		Recommend:  database,
		HomeVideos: database,
		Books:      database,
		Updates: &server.Updates{Status: checker.Status, SetChecking: func(ctx context.Context, on bool) error {
			if err := database.SaveSetting(ctx, settingUpdates, map[string]bool{"checking": on}); err != nil {
				return err
			}
			updatesOn.Store(on)
			return nil
		}},
		Images:          images,
		Artwork:         art,
		AfterJob:        func() { hashes.Wake(); subJob.Wake(); api.ChannelsChanged() },
		AnalysisChanged: hashes.Wake,
		AfterMatch: func() {
			c, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
			defer cancel()
			cache.LookupNew(c)
			warm()
			fill()
			dateIssues()
		},
		UI: webui.Handler(),
		Playback: &server.Playback{
			Versions: database, Streamer: streamer,
			Encoder: enc, EncoderOK: encOK, Note: note, MaxHeight: 1080,
			Thumbs:    thumb.New(cfg.FFmpegPath, filepath.Join(cfg.CacheDir, "thumbs")),
			Comics:    comics,
			Subtitles: subFinder,
		},
		SubtitleDownloads: &server.SubtitleDownloads{Settings: subSettings, Save: saveSubSettings, Fetcher: subFetcher,
			Store: database, Worker: subJob, Subscribed: cache.Subscribed},
		Cache:         cache,
		TitleCacheKey: database.TitleCacheKey,
		Log:           log,
	})
	// The same handler answers HTTPS (and Let's Encrypt's checks, on any port).
	handler := certs.ChallengeHandler(api.Handler())
	listeners.Handler = handler
	applyRemote(remoteSet.Load().(remote.Settings))
	defer listeners.Close()
	defer router.Close()
	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Titles that weren't found are looked up again on each library's
	// schedule (a week by default): checked hourly, from 10 minutes in.
	go func() {
		select {
		case <-time.After(10 * time.Minute):
		case <-ctx.Done():
			return
		}
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for {
			api.RetryNotFound(ctx)
			if n, err := database.DeleteExpiredSessions(ctx); err != nil {
				log.Warn("remove expired sign-ins", "error", err)
			} else if n > 0 {
				log.Info("removed expired sign-ins", "count", n)
			}
			select {
			case <-t.C:
			case <-ctx.Done():
				return
			}
		}
	}()
	reaperDone := make(chan struct{})
	go func() { streamer.RunReaper(ctx); close(reaperDone) }()
	go cache.Run(ctx)
	go prints.Run(ctx)
	go hashes.Run(ctx)
	go subJob.Run(ctx)
	go subSync.Run(ctx)
	go autoCollections.Run(ctx)
	go api.RunChannels(ctx)
	go certs.Run(ctx)
	go certs.KeepPointed(ctx)
	defer func() { stop(); <-reaperDone }() // stops FFmpeg and removes session files

	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.Info("listening", "url", "http://"+displayAddr(cfg.Listen)+"/")

	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		log.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
	return nil
}

func probeCapabilities(cfg config.Config) server.Capabilities {
	ctx, cancel := context.WithTimeout(context.Background(), cfg.ProbeTimeout)
	defer cancel()
	gpus := probe.NvidiaGPUs(ctx, probe.ExecRunner)
	return server.Capabilities{
		FFmpeg: probe.FFmpeg(ctx, probe.ExecRunner, cfg.FFmpegPath, gpus),
		GPUs:   gpus,
	}
}

func logCapabilities(log *slog.Logger, caps server.Capabilities) {
	for _, g := range caps.GPUs {
		log.Info("gpu", "index", g.Index, "name", g.Name, "driver", g.Driver, "memory_mib", g.MemoryMiB)
	}
	if !caps.FFmpeg.Found {
		log.Warn("ffmpeg unavailable; transcoding disabled", "error", caps.FFmpeg.Error)
		return
	}
	var usable, unusable []string
	for _, e := range caps.FFmpeg.Encoders {
		name := e.Name
		if e.Kind == probe.KindNVENC && e.GPU >= 0 {
			name = fmt.Sprintf("%s@gpu%d", e.Name, e.GPU)
		}
		if e.Usable {
			usable = append(usable, name)
		} else {
			unusable = append(unusable, name)
		}
	}
	log.Info("ffmpeg", "version", caps.FFmpeg.Version,
		"encoders", strings.Join(usable, ","),
		"listed_but_not_working", strings.Join(unusable, ","))
}

func displayAddr(listen string) string {
	if strings.HasPrefix(listen, ":") {
		return "localhost" + listen
	}
	return listen
}

// prepareTranscodeDir creates the folder for streaming segments and removes
// session folders left by a previous run. Only folders named like session IDs
// (32 hex characters) are removed, so a misconfigured path can't lose data.
func prepareTranscodeDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("transcode folder %s: %w", dir, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("transcode folder %s: %w", dir, err)
	}
	for _, e := range entries {
		if e.IsDir() && sessionDirName.MatchString(e.Name()) {
			_ = os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
	return nil
}

var sessionDirName = regexp.MustCompile(`^[0-9a-f]{32}$`)

// imageStore opens the image store; its signing key is kept in settings, so
// local image URLs stay valid across restarts.
func imageStore(database *db.DB, dir, agent string, log *slog.Logger) (*imagecache.Store, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var key string
	ok, err := database.Setting(ctx, "images.secret", &key)
	if err != nil {
		return nil, err
	}
	secret, _ := base64.StdEncoding.DecodeString(key)
	if !ok || len(secret) < 32 {
		secret = make([]byte, 32)
		if _, err := rand.Read(secret); err != nil {
			return nil, err
		}
		if err := database.SaveSetting(ctx, "images.secret", base64.StdEncoding.EncodeToString(secret)); err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	// A home server may use art from a LAN address a person entered.
	return &imagecache.Store{Dir: dir, Secret: secret, Prefix: "/api/images/", UserAgent: agent, AllowPrivate: true, Log: log}, nil
}

// imageWarmer returns a function that downloads, in the background, every
// title's art not stored yet, so it shows without the internet later. A
// run already going is left to finish.
func imageWarmer(database *db.DB, images *imagecache.Store, log *slog.Logger) func() {
	var running sync.Mutex
	return func() {
		if !running.TryLock() {
			return
		}
		go func() {
			defer running.Unlock()
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Hour)
			defer cancel()
			libs, err := database.Libraries(ctx)
			if err != nil {
				return
			}
			var urls []string
			for _, l := range libs {
				ts, err := database.LibraryTitles(ctx, l.ID)
				if err != nil {
					return
				}
				urls = append(urls, server.TitleImageURLs(ts)...)
			}
			if n := images.Warm(ctx, urls, 200*time.Millisecond); n > 0 {
				size, files := images.Size()
				log.Info("images stored", "new", n, "files", files, "mb", size>>20)
			}
		}()
	}
}
