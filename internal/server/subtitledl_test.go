package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/subfetch"
	"github.com/JustinTDCT/CineVault/pkg/cacheapi"
)

type fakeSubStore struct{ forgot int64 }

func (f *fakeSubStore) SubtitleTarget(_ context.Context, id int64, langs []string) (catalog.SubtitleTarget, error) {
	if id != 5 {
		return catalog.SubtitleTarget{}, catalog.ErrNotFound
	}
	return catalog.SubtitleTarget{VersionID: 5, Path: "/nowhere/Aliens.1986.1080p.BluRay-AMIABLE.mkv", Languages: langs, Movie: true, TMDbID: 679}, nil
}
func (f *fakeSubStore) SubtitleDownloads(context.Context, int64) ([]catalog.SubtitleDownload, error) {
	return nil, nil
}
func (f *fakeSubStore) SaveSubtitleDownload(_ context.Context, d catalog.SubtitleDownload) (catalog.SubtitleDownload, string, error) {
	return d, "", nil
}
func (f *fakeSubStore) DeleteSubtitleDownload(context.Context, int64, int64) (catalog.SubtitleDownload, error) {
	return catalog.SubtitleDownload{}, catalog.ErrNotFound
}
func (f *fakeSubStore) SubtitleCounts(context.Context, []string) (catalog.SubtitleCounts, error) {
	return catalog.SubtitleCounts{Downloaded: 2, Waiting: 1}, nil
}
func (f *fakeSubStore) ForgetSubtitleWants(_ context.Context, id int64) error {
	f.forgot = id + 100
	return nil
}

type fakeSubCache struct{}

func (fakeSubCache) SearchSubtitles(_ context.Context, q cacheapi.SubtitleSearch) (cacheapi.SubtitleResults, error) {
	return cacheapi.SubtitleResults{Results: []cacheapi.SubtitleResult{
		{ID: "os-2", Language: "eng", Release: "Aliens 720p WEB"},
		{ID: "os-1", Language: q.Languages[0], Release: "Aliens.1986.1080p.BluRay-AMIABLE"},
	}}, nil
}
func (fakeSubCache) DownloadSubtitle(context.Context, string) (cacheapi.SubtitleFile, error) {
	return cacheapi.SubtitleFile{}, &cacheapi.Error{StatusCode: 429, Code: cacheapi.CodeQuotaExceeded}
}

func TestSubtitleDownloadEndpoints(t *testing.T) {
	store := &fakeSubStore{}
	saved := subfetch.DefaultSettings()
	subscribed := false
	fetcher := &subfetch.Fetcher{Store: store, Cache: func() subfetch.Cache {
		if subscribed {
			return fakeSubCache{}
		}
		return nil
	}}
	libs := &fakeLibraries{libs: []catalog.Library{{ID: 1, Name: "Movies", MediaType: "movie"}}}
	s := New(Options{Libraries: libs, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		SubtitleDownloads: &SubtitleDownloads{
			Settings: func(context.Context) (subfetch.Settings, error) { return saved, nil },
			Save:     func(_ context.Context, st subfetch.Settings) error { saved = st; return nil },
			Fetcher:  fetcher, Store: store, Subscribed: func() bool { return subscribed },
		}})
	code, body := send(t, s, "GET", "/api/settings/subtitles", "")
	var v SubtitleSettingsView
	if code != 200 || json.Unmarshal([]byte(body), &v) != nil || v.Subscribed || v.Counts.Downloaded != 2 || len(v.Languages) < 40 {
		t.Fatalf("%d %s", code, body)
	}
	if code, body := send(t, s, "GET", "/api/versions/5/subtitles/search", ""); code != 402 || !strings.Contains(body, "subscription") {
		t.Errorf("unsubscribed search %d %s", code, body)
	}
	if code, _ := send(t, s, "PUT", "/api/settings/subtitles", `{"languages":["English","es","eng"],"auto":false,"sdh":"prefer"}`); code != 200 ||
		strings.Join(saved.Languages, ",") != "eng,spa" || saved.Auto || saved.SDH != "prefer" {
		t.Errorf("save %d %+v", code, saved)
	}
	if code, _ := send(t, s, "PUT", "/api/settings/subtitles", `{"languages":["klingon"]}`); code != 400 {
		t.Errorf("bad language %d", code)
	}
	subscribed = true
	code, body = send(t, s, "GET", "/api/versions/5/subtitles/search?languages=spa", "")
	if code != 200 || strings.Index(body, `"os-1"`) > strings.Index(body, `"os-2"`) || !strings.Contains(body, "Same release group") {
		t.Errorf("search %d %s", code, body)
	}
	if code, _ := send(t, s, "GET", "/api/versions/9/subtitles/search", ""); code != 404 {
		t.Errorf("not a movie %d", code)
	}
	if code, body := send(t, s, "POST", "/api/versions/5/subtitles/downloads", `{"id":"os-1","language":"eng"}`); code != 429 {
		t.Errorf("quota %d %s", code, body)
	}
	if code, _ := send(t, s, "POST", "/api/versions/5/subtitles/downloads", `{"id":"../x","language":"eng"}`); code != 400 {
		t.Errorf("bad id %d", code)
	}
	if code, _ := send(t, s, "POST", "/api/settings/subtitles/retry", ""); code != 204 || store.forgot != 100 {
		t.Errorf("retry %d %d", code, store.forgot)
	}
	// A library's own languages, or the server's again.
	if code, body := send(t, s, "PATCH", "/api/libraries/1", `{"subtitle_languages":["jpn","en"]}`); code != 200 || strings.Join(libs.libs[0].SubtitleLanguages, ",") != "jpn,eng" {
		t.Errorf("library %d %s", code, body)
	}
	if code, _ := send(t, s, "PATCH", "/api/libraries/1", `{"subtitle_languages":null}`); code != 200 || libs.libs[0].SubtitleLanguages != nil {
		t.Errorf("library back to server's %d %v", code, libs.libs[0].SubtitleLanguages)
	}
	if code, _ := send(t, s, "PATCH", "/api/libraries/1", `{"subtitle_languages":"eng"}`); code != 400 {
		t.Errorf("library bad %d", code)
	}
}
