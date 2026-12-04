package phash

import (
	"context"
	"errors"
	"math/rand"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func picture(seed int64) []byte {
	r := rand.New(rand.NewSource(seed))
	g := make([]byte, Size*Size)
	// Smooth blobs, like a real frame, not noise.
	for b := 0; b < 6; b++ {
		cx, cy, rad, v := r.Intn(Size), r.Intn(Size), 4+r.Intn(10), byte(60+r.Intn(190))
		for y := 0; y < Size; y++ {
			for x := 0; x < Size; x++ {
				if (x-cx)*(x-cx)+(y-cy)*(y-cy) < rad*rad {
					g[y*Size+x] = v
				}
			}
		}
	}
	return g
}

func TestHash(t *testing.T) {
	a := picture(1)
	ha := Hash(a)
	if ha == 0 || Hash(a) != ha {
		t.Fatal("a picture hashes to the same non-zero value each time")
	}
	noisy := append([]byte(nil), a...)
	r := rand.New(rand.NewSource(9))
	for i := range noisy {
		v := int(noisy[i]) + r.Intn(9) - 4
		noisy[i] = byte(max(0, min(255, v)))
	}
	if d := Distance(ha, Hash(noisy)); d > 6 {
		t.Errorf("a slightly different copy is %d bits away", d)
	}
	if d := Distance(ha, Hash(picture(2))); d < 16 {
		t.Errorf("another picture is only %d bits away", d)
	}
	flat := make([]byte, Size*Size)
	for i := range flat {
		flat[i] = 12
	}
	if Hash(flat) != 0 || Hash(a[:10]) != 0 {
		t.Error("blank and short frames hash to 0")
	}
	if Distance(0, ha) != 64 || Distance(ha, ha) != 0 {
		t.Error("distance")
	}
}

func TestPackAndStep(t *testing.T) {
	h := []uint64{0, 1, 0xdeadbeefcafef00d, ^uint64(0)}
	got := Unpack(Pack(h))
	if len(got) != len(h) {
		t.Fatal(got)
	}
	for i := range h {
		if got[i] != h[i] {
			t.Fatalf("%x != %x", got[i], h[i])
		}
	}
	if DeepStep(7200) != 1 || DeepStep(4*MaxDeepSamples) != 4 {
		t.Error("deep step")
	}
}

// With ffmpeg installed: a smaller copy of a video hashes like it, and a
// deep scan reads a frame a second.
func TestFFmpeg(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	orig, small, other := filepath.Join(dir, "a.mp4"), filepath.Join(dir, "a_small.mkv"), filepath.Join(dir, "b.mp4")
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("ffmpeg", append([]string{"-nostdin", "-v", "error", "-y"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("ffmpeg: %v %s", err, out)
		}
	}
	run("-f", "lavfi", "-i", "mandelbrot=s=320x180:start_scale=3:end_scale=0.01", "-t", "12", "-r", "12", "-pix_fmt", "yuv420p", orig)
	run("-i", orig, "-vf", "scale=160:90", "-c:v", "libx264", "-crf", "30", small)
	run("-f", "lavfi", "-i", "life=s=320x180:mold=10:r=12:ratio=0.5:seed=3:life_color=#e0c040", "-t", "12", "-r", "12", "-pix_fmt", "yuv420p", other)
	f := FFmpeg{}
	ctx := context.Background()
	qa, err := f.Quick(ctx, orig, 12)
	if err != nil {
		t.Fatal(err)
	}
	qs, _ := f.Quick(ctx, small, 12)
	qo, _ := f.Quick(ctx, other, 12)
	mean := func(a, b []uint64) float64 {
		s := 0
		for i := range a {
			s += Distance(a[i], b[i])
		}
		return float64(s) / float64(len(a))
	}
	if d := mean(qa, qs); d > 8 {
		t.Errorf("the smaller copy is %.1f bits away on average", d)
	}
	if d := mean(qa, qo); d < 16 {
		t.Errorf("another video is only %.1f bits away", d)
	}
	deep, err := f.Deep(ctx, orig, 12, 1)
	if err != nil || len(deep) < 11 || len(deep) > 13 {
		t.Fatalf("deep: %d frames, %v", len(deep), err)
	}
	if _, err := f.Quick(ctx, filepath.Join(dir, "missing.mp4"), 12); err == nil {
		t.Error("a missing file hashes")
	}
}

type fakeStore struct {
	jobs  []Job
	saved []Result
	plan  Plan
}

func (s *fakeStore) PHashDue(_ context.Context, p Plan, limit int) ([]Job, error) {
	s.plan = p
	j := s.jobs
	s.jobs = nil
	return j, nil
}
func (s *fakeStore) SavePHash(_ context.Context, r Result) error {
	s.saved = append(s.saved, r)
	return nil
}

type fakeHasher struct{ deep int32 }

func (h *fakeHasher) Quick(_ context.Context, path string, _ float64) ([]uint64, error) {
	if path == "/bad" {
		return nil, errors.New("no frame could be read")
	}
	return []uint64{1, 2, 3}, nil
}
func (h *fakeHasher) Still(_ context.Context, path string) (uint64, error) {
	if path == "/bad.jpg" {
		return 0, errors.New("the picture can't be read")
	}
	return 42, nil
}
func (h *fakeHasher) Deep(_ context.Context, _ string, d, step float64) ([]uint64, error) {
	atomic.AddInt32(&h.deep, 1)
	return make([]uint64, int(d/step)), nil
}

func TestWorker(t *testing.T) {
	st := &fakeStore{jobs: []Job{
		{VersionID: 1, Path: "/a", Duration: 30, NeedQuick: true},
		{VersionID: 2, Path: "/b", Duration: 20, NeedQuick: true, NeedDeep: true},
		{VersionID: 3, Path: "/c", Duration: 10, NeedDeep: true},
		{VersionID: 4, Path: "/bad", Duration: 10, NeedQuick: true, NeedDeep: true},
	}}
	h := &fakeHasher{}
	var busy atomic.Int32
	busy.Store(2) // busy for the first two checks
	w := &Worker{Store: st, Hasher: h, Pause: time.Millisecond,
		Plan: func(context.Context) (Plan, error) { return Plan{Quick: []int64{7}}, nil },
		Busy: func() bool { return busy.Add(-1) >= 0 }}
	n, err := w.RunOnce(context.Background(), 10)
	if err != nil || n != 4 || len(st.saved) != 4 || st.plan.Quick[0] != 7 {
		t.Fatalf("ran %d, %v, saved %+v", n, err, st.saved)
	}
	if r := st.saved[1]; len(r.Quick) != 3 || len(r.Deep) != 20 || r.DeepStep != 1 {
		t.Errorf("quick and deep %+v", r)
	}
	if r := st.saved[2]; r.Quick != nil || len(r.Deep) != 10 {
		t.Errorf("deep only %+v", r)
	}
	if r := st.saved[3]; r.Err == nil || r.Deep != nil || h.deep != 2 {
		t.Errorf("a file that can't be read isn't deep scanned: %+v (deep runs %d)", r, h.deep)
	}
	if s := w.Status(); s.Done != 4 || s.LastError == "" || s.Current != "" || s.Waiting != "" {
		t.Errorf("status %+v", s)
	}

	// Stopping while waiting for a scan hashes nothing.
	st.jobs = []Job{{VersionID: 5, Path: "/a", NeedQuick: true}}
	w.Busy = func() bool { return true }
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if n, _ := w.RunOnce(ctx, 10); n != 0 || w.Status().Waiting == "" {
		t.Errorf("hashed %d while scans ran (%+v)", n, w.Status())
	}
}

// A picture gets one hash and never a deep scan.
func TestWorkerStill(t *testing.T) {
	st := &fakeStore{jobs: []Job{{VersionID: 1, Path: "/a.jpg", Still: true, NeedQuick: true}, {VersionID: 2, Path: "/bad.jpg", Still: true, NeedQuick: true}}}
	h := &fakeHasher{}
	w := &Worker{Store: st, Hasher: h}
	if n, err := w.RunOnce(context.Background(), 10); n != 2 || err != nil {
		t.Fatal(n, err)
	}
	if r := st.saved[0]; len(r.Quick) != 1 || r.Quick[0] != 42 || r.Deep != nil || h.deep != 0 {
		t.Errorf("still %+v", r)
	}
	if r := st.saved[1]; r.Err == nil || r.Quick != nil {
		t.Errorf("unreadable %+v", r)
	}
}
