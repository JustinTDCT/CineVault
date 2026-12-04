package server

import (
	"context"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/progress"
)

// Scans and matches run in the background, one at a time in the order they
// were asked for, and report how far they've got. Pages poll GET /api/jobs.

// Job is one scan, match or rematch of a library.
type Job struct {
	ID          int64  `json:"id"`
	LibraryID   int64  `json:"library_id"`
	LibraryName string `json:"library_name"`
	MediaType   string `json:"media_type"`
	// Kind is "scan", "match" or "rematch".
	Kind string `json:"kind"`
	// State is "queued", "running", "done", "failed" or "stopped".
	State string `json:"state"`
	// Step is what it's doing ("Reading files", "Matching on MusicBrainz"),
	// Done of Total so far; Total 0 while not known.
	Step       string     `json:"step"`
	Done       int        `json:"done"`
	Total      int        `json:"total"`
	QueuedAt   time.Time  `json:"queued_at"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	// Result is a scan's summary (with its match) or a match's.
	Result any    `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`

	run    func(ctx context.Context) (any, error)
	cancel context.CancelFunc
}

// keepFinished is how long finished jobs stay listed.
const keepFinished = 10 * time.Minute

type jobQueue struct {
	mu     sync.Mutex
	cond   *sync.Cond
	list   []*Job
	nextID int64
	start  sync.Once
	// busy is set while the worker runs a job; tests wait on it.
	busy bool
}

func (q *jobQueue) init() {
	q.mu.Lock()
	if q.cond == nil {
		q.cond = sync.NewCond(&q.mu)
	}
	q.mu.Unlock()
}

// Busy says whether a scan or match is running or waiting, so background
// analysis (pHashes) can wait for ingestion to finish.
func (s *Server) Busy() bool {
	q := &s.jobs
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, j := range q.list {
		if active(j) {
			return true
		}
	}
	return false
}

func active(j *Job) bool { return j.State == "queued" || j.State == "running" }

// enqueue adds a job, or returns the one already waiting or running for the
// same library and kind.
func (s *Server) enqueue(lib catalog.Library, kind string, run func(ctx context.Context) (any, error)) Job {
	q := &s.jobs
	q.init()
	q.start.Do(func() { go s.jobWorker() })
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, j := range q.list {
		if j.LibraryID == lib.ID && j.Kind == kind && active(j) {
			return *j
		}
	}
	q.prune()
	q.nextID++
	j := &Job{ID: q.nextID, LibraryID: lib.ID, LibraryName: lib.Name, MediaType: lib.MediaType, Kind: kind,
		State: "queued", QueuedAt: time.Now().UTC(), run: run}
	q.list = append(q.list, j)
	q.cond.Broadcast()
	return *j
}

// prune drops finished jobs older than keepFinished, and all but the last
// finished one of each library and kind. q.mu is held.
func (q *jobQueue) prune() {
	cut := time.Now().Add(-keepFinished)
	last := map[string]int{}
	for i, j := range q.list {
		if !active(j) {
			last[strconv.FormatInt(j.LibraryID, 10)+j.Kind] = i
		}
	}
	kept := q.list[:0]
	for i, j := range q.list {
		if active(j) || (j.FinishedAt != nil && j.FinishedAt.After(cut) && last[strconv.FormatInt(j.LibraryID, 10)+j.Kind] == i) {
			kept = append(kept, j)
		}
	}
	q.list = kept
}

// jobWorker runs queued jobs one after another, holding the scan lock so
// hand matches wait.
func (s *Server) jobWorker() {
	q := &s.jobs
	for {
		q.mu.Lock()
		var j *Job
		for j == nil {
			for _, x := range q.list {
				if x.State == "queued" {
					j = x
					break
				}
			}
			if j == nil {
				q.busy = false
				q.cond.Broadcast()
				q.cond.Wait()
			}
		}
		q.busy = true
		ctx, cancel := context.WithCancel(context.Background())
		now := time.Now().UTC()
		j.State, j.StartedAt, j.cancel, j.Step = "running", &now, cancel, "Starting"
		q.mu.Unlock()

		s.scanning.Lock()
		ctx = progress.With(ctx, func(step string, done, total int) {
			q.mu.Lock()
			j.Step, j.Done, j.Total = step, done, total
			q.mu.Unlock()
		})
		res, err := j.run(ctx)
		stopped := ctx.Err() != nil
		cancel()
		s.scanning.Unlock()
		if s.opt.AfterJob != nil {
			go s.opt.AfterJob()
		}

		q.mu.Lock()
		end := time.Now().UTC()
		j.FinishedAt, j.Result, j.cancel = &end, res, nil
		switch {
		case stopped:
			j.State, j.Error = "stopped", ""
		case err != nil:
			j.State, j.Error = "failed", err.Error()
		default:
			j.State = "done"
		}
		q.mu.Unlock()
	}
}

// dropQueuedJobs drops a library's queued jobs and reports whether one of
// its jobs is running.
func (s *Server) dropQueuedJobs(libraryID int64) (running bool) {
	q := &s.jobs
	q.init()
	q.mu.Lock()
	defer q.mu.Unlock()
	kept := q.list[:0]
	for _, j := range q.list {
		if j.LibraryID == libraryID {
			if j.State == "queued" {
				continue
			}
			if j.State == "running" {
				running = true
			}
		}
		kept = append(kept, j)
	}
	q.list = kept
	return running
}

// waitJobs waits until no job is queued or running (for tests).
func (s *Server) waitJobs() {
	q := &s.jobs
	q.init()
	q.mu.Lock()
	defer q.mu.Unlock()
	for {
		pending := false
		for _, j := range q.list {
			if active(j) {
				pending = true
			}
		}
		if !pending && !q.busy {
			return
		}
		q.cond.Wait()
	}
}

// listJobs is GET /api/jobs: jobs waiting or running, in order, then ones
// finished in the last few minutes.
func (s *Server) listJobs(w http.ResponseWriter, _ *http.Request) {
	q := &s.jobs
	q.init()
	q.mu.Lock()
	q.prune()
	out := make([]Job, 0, len(q.list))
	for _, j := range q.list {
		out = append(out, *j)
	}
	q.mu.Unlock()
	writeJSON(w, http.StatusOK, out)
}

// stopJob is DELETE /api/jobs/{id}: stop a running job, or drop a queued
// one. What a scan already did stays; scanning again carries on from there.
func (s *Server) stopJob(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "job id must be a positive number")
		return
	}
	q := &s.jobs
	q.init()
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, j := range q.list {
		if j.ID != id {
			continue
		}
		switch j.State {
		case "running":
			if j.cancel != nil {
				j.cancel()
			}
		case "queued":
			end := time.Now().UTC()
			j.State, j.FinishedAt = "stopped", &end
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeError(w, http.StatusNotFound, "job not found")
}

// RetryNotFound looks "not found" titles up again in every library that's
// due (each library's retry_not_found_days, a week by default), as match
// jobs. main runs it every hour.
func (s *Server) RetryNotFound(ctx context.Context) {
	libs, err := s.opt.Libraries.LibrariesDueForRetry(ctx)
	if err != nil {
		s.opt.Log.Warn("retry not found", "error", err)
		return
	}
	for _, lib := range libs {
		if s.matcherFor(lib.MediaType) == nil {
			continue
		}
		n, err := s.opt.Libraries.RetryNotFound(ctx, lib.ID, lib.RetryNotFoundDays)
		if err != nil {
			s.opt.Log.Warn("retry not found", "library", lib.Name, "error", err)
			continue
		}
		if n == 0 {
			continue
		}
		s.opt.Log.Info("looking up titles not found before", "library", lib.Name, "titles", n)
		l := lib
		s.enqueue(l, "match", func(ctx context.Context) (any, error) {
			return s.runMatch(ctx, l), nil
		})
	}
}
