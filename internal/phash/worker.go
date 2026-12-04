package phash

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// Job is one file to hash, and what it still needs.
type Job struct {
	VersionID int64
	Path      string
	SizeBytes int64
	Duration  float64
	NeedQuick bool
	NeedDeep  bool
	// Still is a picture: one hash of the whole image, never a deep scan.
	Still bool
}

// Result is what hashing a file found. Quick and Deep are nil when not
// done this time; Err is set when the file couldn't be hashed.
type Result struct {
	VersionID int64
	SizeBytes int64
	Duration  float64
	Quick     []uint64
	Deep      []uint64
	DeepStep  float64
	Err       error
}

// Plan is which libraries gather pHashes automatically: Quick, and Deep
// (also deep scanned). Files queued by hand (Run now) are hashed whatever
// it says.
type Plan struct {
	Quick []int64
	Deep  []int64
}

// Store finds files to hash and saves the hashes.
type Store interface {
	PHashDue(ctx context.Context, plan Plan, limit int) ([]Job, error)
	SavePHash(ctx context.Context, r Result) error
}

// Hasher reads a file's frames and hashes them.
type Hasher interface {
	Quick(ctx context.Context, path string, duration float64) ([]uint64, error)
	// Still hashes a picture.
	Still(ctx context.Context, path string) (uint64, error)
	Deep(ctx context.Context, path string, duration, step float64) ([]uint64, error)
}

// Worker hashes files one at a time in the background, after ingestion:
// it waits while a scan or match runs, so files are usable as soon as
// they're scanned and hashing never holds up adding them.
type Worker struct {
	Store  Store
	Hasher Hasher
	// Plan says which libraries gather automatically, from Settings →
	// Analysis (server, kind of library, library).
	Plan func(ctx context.Context) (Plan, error)
	// Busy says whether scans or matches are running; the worker waits
	// for them. nil: never busy.
	Busy func() bool
	Log  *slog.Logger
	// Every is how often it looks for files when not woken (default 10
	// minutes); Pause how often it checks whether scans have finished
	// (default 15 seconds).
	Every, Pause time.Duration

	wake   chan struct{}
	once   sync.Once
	mu     sync.Mutex
	status Status
}

// Status is what the worker is doing, for Settings.
type Status struct {
	LastRun   time.Time `json:"last_run,omitzero"`
	LastError string    `json:"last_error,omitempty"`
	// Done is files hashed since the server started.
	Done int `json:"done"`
	// Current is the file being hashed now ("" when idle), and Deep whether
	// it's a deep scan.
	Current string `json:"current,omitempty"`
	Deep    bool   `json:"deep,omitempty"`
	// Waiting is why it's paused ("A scan is running"), or "".
	Waiting string `json:"waiting,omitempty"`
}

func (w *Worker) init() { w.once.Do(func() { w.wake = make(chan struct{}, 1) }) }

// Wake makes the worker look for files now: after a scan, or when files
// are queued by hand.
func (w *Worker) Wake() {
	w.init()
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// Status returns what the worker is doing.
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

// Run hashes files until ctx ends.
func (w *Worker) Run(ctx context.Context) {
	w.init()
	every := w.Every
	if every <= 0 {
		every = 10 * time.Minute
	}
	for {
		for {
			n, err := w.RunOnce(ctx, 20)
			if err != nil && ctx.Err() == nil && w.Log != nil {
				w.Log.Warn("phash", "error", err)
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

// waitIdle waits while scans run. It reports false when ctx ends.
func (w *Worker) waitIdle(ctx context.Context) bool {
	pause := w.Pause
	if pause <= 0 {
		pause = 15 * time.Second
	}
	for w.Busy != nil && w.Busy() {
		w.set(func(s *Status) { s.Waiting = "A scan or match is running" })
		select {
		case <-ctx.Done():
			return false
		case <-time.After(pause):
		}
	}
	w.set(func(s *Status) { s.Waiting = "" })
	return true
}

// RunOnce hashes up to limit files and says how many it did.
func (w *Worker) RunOnce(ctx context.Context, limit int) (int, error) {
	if !w.waitIdle(ctx) {
		return 0, ctx.Err()
	}
	var plan Plan
	if w.Plan != nil {
		p, err := w.Plan(ctx)
		if err != nil {
			return 0, err
		}
		plan = p
	}
	jobs, err := w.Store.PHashDue(ctx, plan, limit)
	if err != nil {
		return 0, err
	}
	done := 0
	var last error
	for _, j := range jobs {
		if !w.waitIdle(ctx) {
			break
		}
		r := w.hash(ctx, j)
		if ctx.Err() != nil {
			break // stopping: this file is hashed again next time
		}
		if r.Err != nil {
			last = r.Err
			if w.Log != nil {
				w.Log.Info("phash: couldn't hash a file", "path", j.Path, "error", r.Err)
			}
		}
		if err := w.Store.SavePHash(ctx, r); err != nil {
			return done, err
		}
		done++
	}
	w.set(func(s *Status) {
		s.LastRun, s.Done, s.Current, s.Deep = time.Now(), s.Done+done, "", false
		s.LastError = ""
		if last != nil {
			s.LastError = last.Error()
		}
	})
	if done > 0 && w.Log != nil {
		w.Log.Info("phash", "files", done)
	}
	return done, nil
}

func (w *Worker) hash(ctx context.Context, j Job) Result {
	r := Result{VersionID: j.VersionID, SizeBytes: j.SizeBytes, Duration: j.Duration}
	if j.Still {
		w.set(func(s *Status) { s.Current, s.Deep = j.Path, false })
		h, err := w.Hasher.Still(ctx, j.Path)
		r.Quick, r.Err = []uint64{h}, err
		if err != nil {
			r.Quick = nil
		}
		return r
	}
	if j.NeedQuick {
		w.set(func(s *Status) { s.Current, s.Deep = j.Path, false })
		r.Quick, r.Err = w.Hasher.Quick(ctx, j.Path, j.Duration)
		if r.Err != nil {
			return r
		}
	}
	if j.NeedDeep {
		w.set(func(s *Status) { s.Current, s.Deep = j.Path, true })
		r.DeepStep = DeepStep(j.Duration)
		r.Deep, r.Err = w.Hasher.Deep(ctx, j.Path, j.Duration, r.DeepStep)
	}
	return r
}
