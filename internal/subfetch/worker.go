package subfetch

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"sync"
	"time"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/subtitles"
	"github.com/JustinTDCT/CineVault/pkg/cacheapi"
)

// WorkStore is what the background job needs from the database.
type WorkStore interface {
	Store
	SubtitleTargets(ctx context.Context, serverLanguages []string, limit int) ([]catalog.SubtitleTarget, error)
	SubtitleWants(ctx context.Context, versionID int64) ([]catalog.SubtitleWant, error)
	SetSubtitleWant(ctx context.Context, w catalog.SubtitleWant) error
}

// Tries: a language not found is searched again after these waits, then
// given up (spec §4: 1 day, 3 days, 7 days, then weekly for 8 weeks).
var retryAfter = []time.Duration{24 * time.Hour, 72 * time.Hour, 7 * 24 * time.Hour,
	7 * 24 * time.Hour, 7 * 24 * time.Hour, 7 * 24 * time.Hour, 7 * 24 * time.Hour,
	7 * 24 * time.Hour, 7 * 24 * time.Hour, 7 * 24 * time.Hour, 7 * 24 * time.Hour}

// Worker looks for missing subtitles in the background.
type Worker struct {
	Fetcher  *Fetcher
	Store    WorkStore
	Finder   *subtitles.Finder
	Settings func(ctx context.Context) (Settings, error)
	// Busy says whether scans or matches are running; the job waits.
	Busy func() bool
	Log  *slog.Logger
	Now  func() time.Time
	// Every is how often it looks when not woken (default 15 minutes).
	Every time.Duration

	wake   chan struct{}
	once   sync.Once
	mu     sync.Mutex
	status Status
}

// Status is what the job is doing, for Settings → Subtitles.
type Status struct {
	LastRun   time.Time `json:"last_run,omitzero"`
	LastError string    `json:"last_error,omitempty"`
	// Downloaded is files downloaded since the server started.
	Downloaded int    `json:"downloaded"`
	Current    string `json:"current,omitempty"`
	// Waiting is why it's paused, or "".
	Waiting     string    `json:"waiting,omitempty"`
	PausedUntil time.Time `json:"paused_until,omitzero"`
}

func (w *Worker) init() { w.once.Do(func() { w.wake = make(chan struct{}, 1) }) }

func (w *Worker) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now()
}

// Wake makes the job look now (after a scan, or when settings change).
func (w *Worker) Wake() {
	w.init()
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// Status returns what the job is doing.
func (w *Worker) Status() Status {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.status
}

func (w *Worker) set(f func(s *Status)) {
	w.mu.Lock()
	defer w.mu.Unlock()
	f(&w.status)
}

// Run works until ctx ends.
func (w *Worker) Run(ctx context.Context) {
	w.init()
	every := w.Every
	if every <= 0 {
		every = 15 * time.Minute
	}
	for {
		for {
			n, err := w.RunOnce(ctx, 10)
			if err != nil && ctx.Err() == nil && w.Log != nil {
				w.Log.Warn("subtitles", "error", err)
			}
			if n == 0 || err != nil || ctx.Err() != nil {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-w.wake:
		case <-time.After(every):
		}
	}
}

// RunOnce looks at up to limit files and says how many it looked at.
func (w *Worker) RunOnce(ctx context.Context, limit int) (int, error) {
	st, err := w.Settings(ctx)
	if err != nil {
		return 0, err
	}
	switch {
	case !st.Auto || len(st.Languages) == 0:
		w.set(func(s *Status) { s.Waiting = "Automatic search is off" })
		return 0, nil
	case w.Fetcher.client() == nil:
		w.set(func(s *Status) { s.Waiting = ErrNotSubscribed.Error() })
		return 0, nil
	}
	if until := w.Status().PausedUntil; w.now().Before(until) {
		w.set(func(s *Status) { s.Waiting = "The cache's downloads are used up for now" })
		return 0, nil
	}
	if w.Busy != nil && w.Busy() {
		w.set(func(s *Status) { s.Waiting = "A scan or match is running" })
		return 0, nil
	}
	w.set(func(s *Status) { s.Waiting = "" })
	targets, err := w.Store.SubtitleTargets(ctx, st.Languages, limit)
	if err != nil {
		return 0, err
	}
	done := 0
	for _, t := range targets {
		if ctx.Err() != nil || (w.Busy != nil && w.Busy()) {
			break
		}
		w.set(func(s *Status) { s.Current = t.Path })
		err := w.Look(ctx, t, st)
		w.set(func(s *Status) { s.Current = ""; s.LastRun = w.now() })
		done++
		var e *cacheapi.Error
		switch {
		case cacheapi.IsQuota(err) && errors.As(err, &e):
			until := w.now().Add(max(e.RetryAfter, time.Hour))
			w.set(func(s *Status) { s.PausedUntil, s.LastError = until, "" })
			return done, nil
		case cacheapi.IsAuth(err) || cacheapi.IsInactive(err):
			w.set(func(s *Status) { s.LastError = err.Error() })
			return done, err
		case err != nil && !errors.Is(err, catalog.ErrNotFound):
			w.set(func(s *Status) { s.LastError = err.Error() })
		}
	}
	return done, nil
}

// Look checks one file's wanted languages and downloads what's missing.
func (w *Worker) Look(ctx context.Context, t catalog.SubtitleTarget, st Settings) error {
	downloads, err := w.Store.SubtitleDownloads(ctx, t.VersionID)
	if err != nil {
		return err
	}
	have := map[string]bool{}
	haveForced := map[string]bool{}
	if w.Finder != nil {
		ts, err := w.Finder.List(ctx, t.Path, Tracks(downloads, t.Path)...)
		if err != nil {
			return w.missing(ctx, t, t.Languages, nil, "couldn't read the file's subtitles: "+err.Error())
		}
		have = subtitles.Languages(ts)
		for _, tr := range ts {
			if tr.Forced {
				haveForced[tr.Language] = true
			}
		}
	}
	for _, d := range downloads {
		if d.Forced {
			haveForced[d.Language] = true
		} else {
			have[d.Language] = true
		}
	}
	wants, err := w.Store.SubtitleWants(ctx, t.VersionID)
	if err != nil {
		return err
	}
	tries := map[string]int{}
	for _, x := range wants {
		if !x.Forced && x.CheckedSize == t.Size {
			tries[x.Language] = x.Tries
		}
	}
	var missing []string
	for _, l := range t.Languages {
		if have[l] {
			if err := w.Store.SetSubtitleWant(ctx, catalog.SubtitleWant{VersionID: t.VersionID, Language: l,
				State: catalog.SubtitlePresent, CheckedSize: t.Size}); err != nil {
				return err
			}
			continue
		}
		missing = append(missing, l)
	}
	if len(missing) == 0 {
		return nil
	}
	results, err := w.Fetcher.Search(ctx, t, missing, Preferences{SDH: st.SDH})
	if err != nil {
		if cacheapi.IsQuota(err) || cacheapi.IsAuth(err) || cacheapi.IsInactive(err) {
			return err
		}
		return w.missing(ctx, t, missing, tries, err.Error())
	}
	var notFound []string
	for _, l := range missing {
		best, ok := Best(results, l, false)
		if !ok || best.Score < MinAutoScore {
			notFound = append(notFound, l)
			continue
		}
		if _, err := w.Fetcher.Download(ctx, t, best, st.Sync, false); err != nil {
			if cacheapi.IsQuota(err) {
				return err
			}
			if err := w.missing(ctx, t, []string{l}, tries, "download: "+err.Error()); err != nil {
				return err
			}
			continue
		}
		w.set(func(s *Status) { s.Downloaded++ })
		if w.Log != nil {
			w.Log.Info("subtitle downloaded", "file", filepath.Base(t.Path), "language", l, "score", best.Score)
		}
		if err := w.Store.SetSubtitleWant(ctx, catalog.SubtitleWant{VersionID: t.VersionID, Language: l,
			State: catalog.SubtitlePresent, CheckedSize: t.Size}); err != nil {
			return err
		}
		if st.Forced && !haveForced[l] {
			if f, ok := Best(results, l, true); ok {
				if _, err := w.Fetcher.Download(ctx, t, f, st.Sync, false); err == nil {
					w.set(func(s *Status) { s.Downloaded++ })
				}
			}
		}
	}
	return w.missing(ctx, t, notFound, tries, "")
}

// missing records languages not found, to search again later or give up.
func (w *Worker) missing(ctx context.Context, t catalog.SubtitleTarget, langs []string, tries map[string]int, why string) error {
	for _, l := range langs {
		n := tries[l] + 1
		x := catalog.SubtitleWant{VersionID: t.VersionID, Language: l, State: catalog.SubtitleMissing, Tries: n,
			CheckedSize: t.Size, LastError: why}
		if n > len(retryAfter) {
			x.State = catalog.SubtitleGaveUp
		} else {
			next := w.now().Add(retryAfter[n-1])
			x.NextAt = &next
		}
		if err := w.Store.SetSubtitleWant(ctx, x); err != nil {
			return err
		}
	}
	return nil
}
