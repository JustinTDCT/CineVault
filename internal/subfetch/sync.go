package subfetch

import (
	"context"
	"log/slog"
	"os"
	"sync"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// SyncQueue lines downloaded subtitles up with their video's audio, one at
// a time in the background (Subtitle downloads spec §7). A subtitle made
// for the exact file (hash match) is left as it is.
type SyncQueue struct {
	// Sync returns the subtitle moved, and by how many milliseconds (0:
	// left alone).
	Sync  func(ctx context.Context, video string, srt []byte) ([]byte, int, error)
	Store interface {
		SetSubtitleShift(ctx context.Context, id int64, ms int) error
	}
	Log *slog.Logger

	once sync.Once
	jobs chan syncJob
}

type syncJob struct {
	d     catalog.SubtitleDownload
	video string
}

func (q *SyncQueue) init() { q.once.Do(func() { q.jobs = make(chan syncJob, 200) }) }

// Add queues a download; when the queue is full it's skipped (the subtitle
// keeps its own timing).
func (q *SyncQueue) Add(d catalog.SubtitleDownload, video string) {
	q.init()
	select {
	case q.jobs <- syncJob{d, video}:
	default:
	}
}

// Run syncs queued subtitles until ctx ends.
func (q *SyncQueue) Run(ctx context.Context) {
	q.init()
	for {
		select {
		case <-ctx.Done():
			return
		case j := <-q.jobs:
			q.do(ctx, j)
		}
	}
}

func (q *SyncQueue) do(ctx context.Context, j syncJob) {
	b, err := os.ReadFile(j.d.Path)
	if err != nil {
		return // removed meanwhile
	}
	out, ms, err := q.Sync(ctx, j.video, b)
	if err != nil {
		if q.Log != nil {
			q.Log.Info("subtitle not synced", "file", j.d.Path, "why", err)
		}
		return
	}
	if ms == 0 {
		return
	}
	if err := writeFile(j.d.Path, out); err != nil {
		if q.Log != nil {
			q.Log.Warn("subtitle sync", "file", j.d.Path, "error", err)
		}
		return
	}
	if err := q.Store.SetSubtitleShift(ctx, j.d.ID, ms); err != nil && q.Log != nil {
		q.Log.Warn("subtitle sync", "error", err)
	}
	if q.Log != nil {
		q.Log.Info("subtitle synced", "file", j.d.Path, "moved_ms", ms)
	}
}
