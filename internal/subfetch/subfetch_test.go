package subfetch

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/pkg/cacheapi"
)

func TestHash(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f.mkv")
	b := make([]byte, 200000)
	for i := range b {
		b[i] = byte((i*7 + 3) % 256)
	}
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	h, size, err := Hash(p)
	// The same file through a Python copy of OpenSubtitles' own algorithm.
	if err != nil || h != "60a0df1f5fa2cd40" || size != 200000 {
		t.Errorf("%s %d %v", h, size, err)
	}
}

func TestParseRelease(t *testing.T) {
	for name, want := range map[string]Release{
		"/m/Aliens (1986)/Aliens.1986.Special.Edition.1080p.BluRay.x264-AMIABLE.mkv": {Group: "amiable", Source: "bluray", Resolution: "1080p"},
		"Game.of.Thrones.S03E09.720p.WEB-DL.DD5.1.H.264-NTb":                         {Group: "ntb", Source: "web", Resolution: "720p"},
		"Alien (1979).mkv":                           {},
		"The Office S02E01 HDTV XviD-LOL[ettv]":      {Group: "lol", Source: "hdtv"},
		"Heat.1995.UHD.BluRay.2160p.REMUX-FraMeSToR": {Group: "framestor", Source: "bluray", Resolution: "2160p"},
	} {
		if got := ParseRelease(name); got != want {
			t.Errorf("%s: %+v, want %+v", name, got, want)
		}
	}
}

func TestScore(t *testing.T) {
	file := ParseRelease("Aliens.1986.SE.1080p.BluRay.x264-AMIABLE.mkv")
	exact := Score(cacheapi.SubtitleResult{HashMatch: true, Release: "anything", Language: "eng"}, file, Preferences{SDH: "either"})
	same := Score(cacheapi.SubtitleResult{Release: "Aliens.1986.SE.1080p.BluRay.x264-AMIABLE", Trusted: true}, file, Preferences{})
	other := Score(cacheapi.SubtitleResult{Release: "Aliens 1986 720p WEB", MachineTranslated: true, SDH: true}, file, Preferences{SDH: "avoid"})
	if exact.Score != 100 || exact.Reasons[0] != "Made for this exact file" {
		t.Errorf("exact %+v", exact)
	}
	if same.Score != 80 || same.Score < MinAutoScore {
		t.Errorf("same %+v", same)
	}
	if other.Score != -45 || !strings.Contains(strings.Join(other.Reasons, ";"), "Same film, different release") {
		t.Errorf("other %+v", other)
	}
	b, ok := Best([]Scored{same, exact, {SubtitleResult: cacheapi.SubtitleResult{Language: "eng", Forced: true}, Score: 500}}, "eng", false)
	if !ok || b.Score != 100 {
		t.Errorf("best %+v", b)
	}
}

// Fakes for the job.

type fakeCache struct {
	results []cacheapi.SubtitleResult
	quota   bool
	dl      []string
}

func (f *fakeCache) SearchSubtitles(_ context.Context, q cacheapi.SubtitleSearch) (cacheapi.SubtitleResults, error) {
	if err := q.Validate(); err != nil {
		return cacheapi.SubtitleResults{}, err
	}
	return cacheapi.SubtitleResults{Results: f.results}, nil
}
func (f *fakeCache) DownloadSubtitle(_ context.Context, id string) (cacheapi.SubtitleFile, error) {
	if f.quota {
		return cacheapi.SubtitleFile{}, &cacheapi.Error{StatusCode: 429, Code: cacheapi.CodeQuotaExceeded, RetryAfter: 2 * time.Hour}
	}
	f.dl = append(f.dl, id)
	return cacheapi.SubtitleFile{ID: id, Language: "eng", Format: "srt", Content: "1\n00:00:01,000 --> 00:00:02,000\nHi\n"}, nil
}

type fakeStore struct {
	target    catalog.SubtitleTarget
	downloads []catalog.SubtitleDownload
	wants     map[string]catalog.SubtitleWant
}

func (s *fakeStore) SubtitleTarget(context.Context, int64, []string) (catalog.SubtitleTarget, error) {
	return s.target, nil
}
func (s *fakeStore) SubtitleTargets(context.Context, []string, int) ([]catalog.SubtitleTarget, error) {
	return []catalog.SubtitleTarget{s.target}, nil
}
func (s *fakeStore) SubtitleDownloads(context.Context, int64) ([]catalog.SubtitleDownload, error) {
	return s.downloads, nil
}
func (s *fakeStore) SaveSubtitleDownload(_ context.Context, d catalog.SubtitleDownload) (catalog.SubtitleDownload, string, error) {
	d.ID = int64(len(s.downloads) + 1)
	s.downloads = append(s.downloads, d)
	return d, "", nil
}
func (s *fakeStore) DeleteSubtitleDownload(_ context.Context, _, id int64) (catalog.SubtitleDownload, error) {
	for i, d := range s.downloads {
		if d.ID == id {
			s.downloads = append(s.downloads[:i], s.downloads[i+1:]...)
			return d, nil
		}
	}
	return catalog.SubtitleDownload{}, catalog.ErrNotFound
}
func (s *fakeStore) SubtitleWants(context.Context, int64) ([]catalog.SubtitleWant, error) {
	var out []catalog.SubtitleWant
	for _, w := range s.wants {
		out = append(out, w)
	}
	return out, nil
}
func (s *fakeStore) SetSubtitleWant(_ context.Context, w catalog.SubtitleWant) error {
	s.wants[w.Language] = w
	return nil
}

func TestWorker(t *testing.T) {
	dir := t.TempDir()
	video := filepath.Join(dir, "Aliens.1986.SE.1080p.BluRay.x264-AMIABLE.mkv")
	if err := os.WriteFile(video, make([]byte, 200000), 0o644); err != nil {
		t.Fatal(err)
	}
	store := &fakeStore{wants: map[string]catalog.SubtitleWant{}, target: catalog.SubtitleTarget{VersionID: 7, Path: video, Size: 200000,
		Languages: []string{"eng", "spa"}, Movie: true, TMDbID: 679}}
	cache := &fakeCache{results: []cacheapi.SubtitleResult{
		{ID: "os-1", Language: "eng", Release: "Aliens.1986.SE.1080p.BluRay.x264-AMIABLE", Format: "srt"},
		{ID: "os-2", Language: "spa", Release: "Aliens 720p WEB", Format: "srt"}, // too low to take on its own
	}}
	f := &Fetcher{Store: store, Cache: func() Cache { return cache }, DataDir: filepath.Join(dir, "data")}
	w := &Worker{Fetcher: f, Store: store, Settings: func(context.Context) (Settings, error) { return DefaultSettings(), nil },
		Now: func() time.Time { return time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC) }}
	n, err := w.RunOnce(context.Background(), 5)
	if err != nil || n != 1 {
		t.Fatalf("%d %v", n, err)
	}
	if len(cache.dl) != 1 || cache.dl[0] != "os-1" {
		t.Errorf("downloaded %v", cache.dl)
	}
	// Written beside the video, as the folder can be written.
	if b, err := os.ReadFile(strings.TrimSuffix(video, ".mkv") + ".eng.srt"); err != nil || !strings.Contains(string(b), "Hi") {
		t.Errorf("file %q %v", b, err)
	}
	if store.wants["eng"].State != catalog.SubtitlePresent || store.wants["spa"].State != catalog.SubtitleMissing ||
		store.wants["spa"].NextAt.Sub(w.now()) != 24*time.Hour {
		t.Errorf("wants %+v", store.wants)
	}
	// Spanish keeps failing until it's given up.
	for i := 0; i < len(retryAfter); i++ {
		if err := w.Look(context.Background(), store.target, DefaultSettings()); err != nil {
			t.Fatal(err)
		}
	}
	if store.wants["spa"].State != catalog.SubtitleGaveUp {
		t.Errorf("spa %+v", store.wants["spa"])
	}

	// A used-up allowance pauses the job.
	store.downloads, store.wants = nil, map[string]catalog.SubtitleWant{}
	cache.quota = true
	if _, err := w.RunOnce(context.Background(), 5); err != nil {
		t.Fatal(err)
	}
	if w.Status().PausedUntil.Sub(w.now()) != 2*time.Hour {
		t.Errorf("paused %v", w.Status())
	}
	// Not subscribed: nothing happens.
	f.Cache = func() Cache { return nil }
	if n, err := w.RunOnce(context.Background(), 5); n != 0 || err != nil || w.Status().Waiting != ErrNotSubscribed.Error() {
		t.Errorf("%d %v %+v", n, err, w.Status())
	}
}

func TestWritesToDataFolderWhenReadOnly(t *testing.T) {
	// A folder that can't be written (here one that isn't there, as a
	// read-only share behaves the same for writing).
	dir := t.TempDir()
	video := filepath.Join(dir, "media", "Film.mkv")
	store := &fakeStore{wants: map[string]catalog.SubtitleWant{}}
	f := &Fetcher{Store: store, Cache: func() Cache { return &fakeCache{} }, DataDir: filepath.Join(dir, "data")}
	d, err := f.Download(context.Background(), catalog.SubtitleTarget{VersionID: 3, Path: video}, Scored{SubtitleResult: cacheapi.SubtitleResult{ID: "os-9", Language: "eng"}}, false, true)
	if err != nil || d.Path != filepath.Join(dir, "data", "subtitles", "v3", "Film.eng.srt") || !d.ByHand {
		t.Fatalf("%+v %v", d, err)
	}
	if ts := Tracks(store.downloads, video); len(ts) != 1 || ts[0].ID != "d1" || !ts[0].Downloaded {
		t.Errorf("tracks %+v", ts)
	}
	if err := f.Remove(context.Background(), 3, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(d.Path); !os.IsNotExist(err) {
		t.Errorf("file kept: %v", err)
	}
}

type shiftStore struct {
	id int64
	ms int
}

func (s *shiftStore) SetSubtitleShift(_ context.Context, id int64, ms int) error {
	s.id, s.ms = id, ms
	return nil
}

func TestSyncQueue(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.srt")
	os.WriteFile(p, []byte("old"), 0o644)
	st := &shiftStore{}
	q := &SyncQueue{Store: st, Sync: func(_ context.Context, video string, b []byte) ([]byte, int, error) {
		return []byte("moved"), 1500, nil
	}}
	q.do(context.Background(), syncJob{d: catalog.SubtitleDownload{ID: 4, Path: p}, video: "v.mkv"})
	if b, _ := os.ReadFile(p); string(b) != "moved" || st.id != 4 || st.ms != 1500 {
		t.Errorf("%q %+v", b, st)
	}
}
