package subfetch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/subtitles"
	"github.com/JustinTDCT/CineVault/pkg/cacheapi"
)

// Settings is Settings → Subtitles.
type Settings struct {
	// Languages wanted, in order (ISO 639-2).
	Languages []string `json:"languages"`
	// Auto looks for missing subtitles in the background.
	Auto bool `json:"auto"`
	// SDH is "prefer", "avoid" or "either".
	SDH string `json:"sdh"`
	// Forced also downloads forced (foreign dialogue) subtitles when found.
	Forced bool `json:"forced"`
	// Sync lines downloaded subtitles up with the audio.
	Sync bool `json:"sync"`
}

// DefaultSettings are used until Settings → Subtitles is saved.
func DefaultSettings() Settings {
	return Settings{Languages: []string{"eng"}, Auto: true, SDH: "either", Sync: true}
}

// Clean checks and tidies settings.
func (s Settings) Clean() (Settings, error) {
	var langs []string
	seen := map[string]bool{}
	for _, l := range s.Languages {
		c := subtitles.Code(l)
		if c == "" {
			return s, fmt.Errorf("%q isn't a language CineVault knows", l)
		}
		if !seen[c] {
			seen[c] = true
			langs = append(langs, c)
		}
	}
	if len(langs) > cacheapi.MaxSubtitleLanguages {
		return s, fmt.Errorf("choose at most %d languages", cacheapi.MaxSubtitleLanguages)
	}
	s.Languages = langs
	if s.Languages == nil {
		s.Languages = []string{}
	}
	switch s.SDH {
	case "prefer", "avoid", "either":
	case "":
		s.SDH = "either"
	default:
		return s, fmt.Errorf("SDH must be prefer, avoid or either")
	}
	return s, nil
}

// Store is what downloading needs from the database.
type Store interface {
	SubtitleTarget(ctx context.Context, versionID int64, serverLanguages []string) (catalog.SubtitleTarget, error)
	SubtitleDownloads(ctx context.Context, versionID int64) ([]catalog.SubtitleDownload, error)
	SaveSubtitleDownload(ctx context.Context, s catalog.SubtitleDownload) (catalog.SubtitleDownload, string, error)
	DeleteSubtitleDownload(ctx context.Context, versionID, id int64) (catalog.SubtitleDownload, error)
}

// Cache is the part of the CineVault Cache client used here.
type Cache interface {
	SearchSubtitles(ctx context.Context, q cacheapi.SubtitleSearch) (cacheapi.SubtitleResults, error)
	DownloadSubtitle(ctx context.Context, id string) (cacheapi.SubtitleFile, error)
}

// ErrNotSubscribed means the server has no CineVault Cache subscription.
var ErrNotSubscribed = errors.New("subtitle downloads come with a CineVault Cache subscription")

// Fetcher searches and downloads for one file.
type Fetcher struct {
	Store Store
	// Cache returns the cache client when the server is subscribed, else nil.
	Cache func() Cache
	// DataDir holds downloads that can't be written beside their video.
	DataDir string
	// Sync lines downloads up with the audio in the background; nil skips it.
	Sync *SyncQueue
}

// Search finds results for a file in the given languages, scored.
func (f *Fetcher) Search(ctx context.Context, t catalog.SubtitleTarget, languages []string, p Preferences) ([]Scored, error) {
	c := f.client()
	if c == nil {
		return nil, ErrNotSubscribed
	}
	q := cacheapi.SubtitleSearch{Key: cacheapi.Key{Kind: cacheapi.KindTV, TMDbID: t.TMDbID}, Season: t.Season, Episode: t.Episode, Languages: languages}
	if t.Movie {
		q.Key.Kind, q.Season, q.Episode = cacheapi.KindMovie, 0, 0
	}
	if strings.HasPrefix(t.IMDbID, "tt") {
		q.IMDbID = t.IMDbID
	}
	if h, size, err := Hash(t.Path); err == nil {
		q.Hash, q.Size = h, size
	}
	res, err := c.SearchSubtitles(ctx, q)
	if err != nil {
		return nil, err
	}
	file := ParseRelease(t.Path)
	out := make([]Scored, 0, len(res.Results))
	for _, r := range res.Results {
		out = append(out, Score(r, file, p))
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].Downloads > out[j].Downloads
	})
	return out, nil
}

// Download fetches a result, syncs it when sync is on, writes it and
// records it, replacing the file's earlier download in that language.
func (f *Fetcher) Download(ctx context.Context, t catalog.SubtitleTarget, r Scored, sync, byHand bool) (catalog.SubtitleDownload, error) {
	c := f.client()
	if c == nil {
		return catalog.SubtitleDownload{}, ErrNotSubscribed
	}
	file, err := c.DownloadSubtitle(ctx, r.ID)
	if err != nil {
		return catalog.SubtitleDownload{}, err
	}
	content := []byte(file.Content)
	ext := "." + file.Format
	if file.Format == "" {
		ext = ".srt"
	}
	path, err := f.write(t, r, ext, content)
	if err != nil {
		return catalog.SubtitleDownload{}, err
	}
	d, old, err := f.Store.SaveSubtitleDownload(ctx, catalog.SubtitleDownload{VersionID: t.VersionID, Language: r.Language, Forced: r.Forced,
		SDH: r.SDH, CacheID: r.ID, Release: r.Release, Score: r.Score, HashMatch: r.HashMatch, Path: path, ByHand: byHand})
	if err != nil {
		os.Remove(path)
		return d, err
	}
	if old != "" {
		os.Remove(old)
	}
	// Syncing reads the whole film's audio, so it happens afterwards; the
	// subtitle is usable at once and moves when it's done.
	if sync && f.Sync != nil && ext == ".srt" && !r.HashMatch {
		f.Sync.Add(d, t.Path)
	}
	return d, nil
}

// Remove deletes a download and its file.
func (f *Fetcher) Remove(ctx context.Context, versionID, id int64) error {
	d, err := f.Store.DeleteSubtitleDownload(ctx, versionID, id)
	if err != nil {
		return err
	}
	if err := os.Remove(d.Path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// write saves the subtitle beside the video as "<name>.<lang>[.forced][.sdh].srt"
// when the folder can be written, else in the data folder.
func (f *Fetcher) write(t catalog.SubtitleTarget, r Scored, ext string, content []byte) (string, error) {
	name := strings.TrimSuffix(filepath.Base(t.Path), filepath.Ext(t.Path)) + "." + r.Language
	if r.Forced {
		name += ".forced"
	}
	if r.SDH {
		name += ".sdh"
	}
	name += ext
	beside := filepath.Join(filepath.Dir(t.Path), name)
	if err := writeFile(beside, content); err == nil {
		return beside, nil
	}
	dir := filepath.Join(f.DataDir, "subtitles", fmt.Sprintf("v%d", t.VersionID))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	p := filepath.Join(dir, name)
	return p, writeFile(p, content)
}

func writeFile(path string, b []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".cinevault-sub-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

func (f *Fetcher) client() Cache {
	if f.Cache == nil {
		return nil
	}
	return f.Cache()
}

// Tracks are a file's downloaded subtitles as player tracks ("d<id>"), for
// those not beside the video (which the player finds itself).
func Tracks(ds []catalog.SubtitleDownload, video string) []subtitles.Track {
	var out []subtitles.Track
	dir := filepath.Dir(video)
	for _, d := range ds {
		if filepath.Dir(d.Path) == dir {
			continue
		}
		out = append(out, subtitles.Downloaded(fmt.Sprintf("d%d", d.ID), d.Path, d.Language, d.Forced, d.SDH))
	}
	return out
}
