package acoustid

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

// Job is one file to fingerprint, with what its title is already matched
// to (Pick prefers those).
type Job struct {
	VersionID      int64
	Path           string
	TitleRecording string // a music video title's MusicBrainz recording
	ReleaseGroup   string // an album title's MusicBrainz release group
	Song           string // the song's name (a track's, or a music video title's)
}

// Fingerprint states, as saved.
const (
	StateMatched  = "matched"
	StateNotFound = "not_found"
	// StateAmbiguous: AcoustID knows several recordings and none is named
	// like the song; tried again after a week.
	StateAmbiguous = "ambiguous"
	StateFailed    = "failed"
)

// Store finds files to fingerprint and saves what was found.
type Store interface {
	// FingerprintDue finds files in libraries where it's on: their own
	// choice, else their kind's in byType ("music", "musicvideo").
	FingerprintDue(ctx context.Context, byType map[string]bool, limit int) ([]Job, error)
	SaveFingerprint(ctx context.Context, versionID int64, recordingID, state string) error
}

// Worker fingerprints songs and music videos in the background, when it's
// turned on, fpcalc is installed and the keys are set.
type Worker struct {
	Store  Store
	Fpcalc Fpcalc
	Client *Client
	// Enabled is the server's "Identify songs by their sound" setting
	// (Settings → Analysis); libraries can override it.
	Enabled func(ctx context.Context) bool
	// ByType is the setting for each kind of library (Settings → Analysis
	// → By kind of library), before libraries' own choices; nil: the
	// server's setting for every kind.
	ByType func(ctx context.Context) map[string]bool
	// Anywhere says whether any library with songs or music videos has it
	// on, given ByType; nil: whether any kind has it on.
	Anywhere func(ctx context.Context, byType map[string]bool) bool
	Log      *slog.Logger
	// Every is how often it looks for files (default 5 minutes).
	Every time.Duration

	mu     sync.Mutex
	status Status
}

// Status is what the worker last did, for Settings.
type Status struct {
	LastRun   time.Time `json:"last_run,omitzero"`
	LastError string    `json:"last_error,omitempty"`
	Done      int       `json:"done"` // files fingerprinted since the server started
}

// Status returns what the worker last did.
func (w *Worker) Status() Status {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.status
}

// Why says why the worker isn't fingerprinting, or "" when it can.
func (w *Worker) Why(ctx context.Context, now time.Time) string {
	switch {
	case !w.anywhere(ctx):
		return "turned off"
	case !w.Fpcalc.Available():
		return "fpcalc isn't installed (Chromaprint: libchromaprint-tools)"
	case !w.Client.Ready(now):
		if UserKeyRequired(now) && w.Client.AppKey != nil && w.Client.AppKey() != "" {
			return "no AcoustID user key (Settings → Metadata)"
		}
		return "no AcoustID application key"
	}
	return ""
}

func (w *Worker) serverOn(ctx context.Context) bool { return w.Enabled == nil || w.Enabled(ctx) }

func (w *Worker) byType(ctx context.Context) map[string]bool {
	if w.ByType != nil {
		return w.ByType(ctx)
	}
	on := w.serverOn(ctx)
	return map[string]bool{"music": on, "musicvideo": on}
}

func (w *Worker) anywhere(ctx context.Context) bool {
	by := w.byType(ctx)
	if w.Anywhere == nil {
		for _, on := range by {
			if on {
				return true
			}
		}
		return false
	}
	return w.Anywhere(ctx, by)
}

// Run fingerprints until ctx ends.
func (w *Worker) Run(ctx context.Context) {
	every := w.Every
	if every <= 0 {
		every = 5 * time.Minute
	}
	for {
		if _, err := w.RunOnce(ctx, 200); err != nil && ctx.Err() == nil && w.Log != nil {
			w.Log.Warn("fingerprints", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}

// RunOnce fingerprints up to limit files, and says how many it did.
func (w *Worker) RunOnce(ctx context.Context, limit int) (int, error) {
	if w.Why(ctx, time.Now()) != "" {
		return 0, nil
	}
	jobs, err := w.Store.FingerprintDue(ctx, w.byType(ctx), limit)
	if err != nil {
		return 0, err
	}
	done := 0
	var last error
	for _, j := range jobs {
		if ctx.Err() != nil {
			break
		}
		state, rec := StateFailed, ""
		fp, err := w.Fpcalc.Fingerprint(ctx, j.Path)
		if err == nil {
			var m Match
			var found bool
			m, found, err = w.Client.Lookup(ctx, fp)
			if errors.Is(err, ErrKey) {
				w.note(err, done)
				return done, err // every lookup would fail the same way
			}
			if err != nil {
				last = err
				continue // AcoustID trouble: try this file next round
			}
			state = StateNotFound
			if found {
				var ambiguous bool
				rec, ambiguous = Pick(m, j, fp.Duration)
				switch {
				case rec != "":
					state = StateMatched
				case ambiguous:
					state = StateAmbiguous
				}
			}
		} else {
			last = err
		}
		if err := w.Store.SaveFingerprint(ctx, j.VersionID, rec, state); err != nil {
			return done, err
		}
		done++
	}
	w.note(last, done)
	if done > 0 && w.Log != nil {
		w.Log.Info("fingerprints", "files", done)
	}
	return done, nil
}

func (w *Worker) note(err error, done int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.status.LastRun = time.Now()
	w.status.Done += done
	w.status.LastError = ""
	if err != nil {
		w.status.LastError = err.Error()
	}
}
