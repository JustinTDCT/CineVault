package server

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/analysis"
	"github.com/JustinTDCT/CineVault/internal/catalog"
)

func TestAnalysisSettings(t *testing.T) {
	saved := analysis.Settings{}
	libs := &fakeLibraries{libs: []catalog.Library{{ID: 1, Name: "Music", MediaType: "music"}, {ID: 2, Name: "Movies", MediaType: "movie"}}}
	s := New(Options{Libraries: libs, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), IsDir: func(string) bool { return true },
		Analysis: &Analysis{
			Settings: func(context.Context) (analysis.Settings, error) { return saved, nil },
			Save:     func(_ context.Context, v analysis.Settings) error { saved = v; return nil },
		},
		Fingerprints: &Fingerprints{Status: func(context.Context) (FingerprintStatus, error) {
			return FingerprintStatus{Enabled: saved.On(analysis.Fingerprint), Files: map[string]int{"matched": 1043}}, nil
		}}})

	code, body := send(t, s, "GET", "/api/settings/analysis", "")
	if code != 200 || !strings.Contains(body, `"id": "fingerprint"`) || !strings.Contains(body, `"matched": 1043`) ||
		!strings.Contains(body, `"id": "phash"`) || !strings.Contains(body, `"id": "phash_deep"`) || !strings.Contains(body, `"built": false`) {
		t.Fatalf("get: %d %s", code, body)
	}
	if code, body := send(t, s, "PUT", "/api/settings/analysis", `{"fingerprint": false}`); code != 200 || saved.On(analysis.Fingerprint) ||
		!strings.Contains(body, `"enabled": false`) {
		t.Fatalf("off: %d %s %v", code, body, saved)
	}
	for _, bad := range []string{`{}`, `{"nope": true}`, `{"frames": true}`, `{"duplicates": true}`, `not json`} {
		if code, _ := send(t, s, "PUT", "/api/settings/analysis", bad); code != 400 {
			t.Errorf("%s: %d", bad, code)
		}
	}

	// A library turns it back on for itself, then follows the server again.
	if code, body := send(t, s, "PATCH", "/api/libraries/1", `{"analysis": {"fingerprint": true}}`); code != 200 || !strings.Contains(body, `"fingerprint": true`) {
		t.Fatalf("library on: %d %s", code, body)
	}
	if code, _ := send(t, s, "PATCH", "/api/libraries/1", `{"analysis": {"fingerprint": null}}`); code != 200 || len(libs.libs[0].Analysis) != 0 {
		t.Fatalf("follow the server: %d %v", code, libs.libs[0].Analysis)
	}
	for _, bad := range []string{`{"analysis": {"phash": true}}`, `{"analysis": {"phash_deep": true}}`, `{"analysis": {"nope": null}}`, `{"analysis": {}}`} {
		if code, _ := send(t, s, "PATCH", "/api/libraries/1", bad); code != 400 {
			t.Errorf("%s: %d", bad, code)
		}
	}
	if code, _ := send(t, s, "PATCH", "/api/libraries/2", `{"analysis": {"fingerprint": false}}`); code != 400 {
		t.Errorf("songs task on a movie library: %d", code)
	}
}

// Gather pHash with Deep scan, choices by kind of library and by library,
// and Run now.
func TestAnalysisPHash(t *testing.T) {
	saved := analysis.Settings{}
	types := analysis.TypeOverrides{}
	var queued [3]any
	changed := make(chan bool, 10)
	libs := &fakeLibraries{libs: []catalog.Library{{ID: 1, Name: "Music", MediaType: "music"}, {ID: 2, Name: "Movies", MediaType: "movie"}}}
	s := New(Options{Libraries: libs, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), IsDir: func(string) bool { return true },
		AnalysisChanged: func() { changed <- true },
		Analysis: &Analysis{
			Settings:  func(context.Context) (analysis.Settings, error) { return saved, nil },
			Save:      func(_ context.Context, v analysis.Settings) error { saved = v; return nil },
			Types:     func(context.Context) (analysis.TypeOverrides, error) { return types, nil },
			SaveTypes: func(_ context.Context, v analysis.TypeOverrides) error { types = v; return nil },
			PHash: &PHashGathering{
				Status: func(context.Context) (PHashStatus, error) {
					return PHashStatus{Files: map[string]int{"files": 10, "hashed": 4}}, nil
				},
				Queue: func(_ context.Context, lib, title int64, deep bool) (int, error) {
					queued = [3]any{lib, title, deep}
					return 6, nil
				},
			},
		}})

	if code, body := send(t, s, "PUT", "/api/settings/analysis", `{"phash_deep": true}`); code != 200 || !saved.On(analysis.PHashDeep) ||
		!strings.Contains(body, `"hashed": 4`) {
		t.Fatalf("deep scan on: %d %s", code, body)
	}
	<-changed
	// Movies don't gather automatically; TV follows the server.
	if code, body := send(t, s, "PUT", "/api/settings/analysis/types/movie", `{"phash": false}`); code != 200 ||
		types["movie"][analysis.PHash] || !strings.Contains(body, `"movie": {`) {
		t.Fatalf("movies off: %d %s %v", code, body, types)
	}
	if code, _ := send(t, s, "PUT", "/api/settings/analysis/types/movie", `{"phash": null}`); code != 200 || len(types) != 0 {
		t.Fatalf("movies follow the server: %d %v", code, types)
	}
	for path, body := range map[string]string{
		"/api/settings/analysis/types/music": `{"phash": false}`,
		"/api/settings/analysis/types/nope":  `{"phash": false}`,
		"/api/settings/analysis/types/movie": `{"frames": true}`,
	} {
		if code, _ := send(t, s, "PUT", path, body); code != 400 {
			t.Errorf("%s %s: %d", path, body, code)
		}
	}
	// A movie library deep scans for itself.
	if code, _ := send(t, s, "PATCH", "/api/libraries/2", `{"analysis": {"phash_deep": true}}`); code != 200 || !libs.libs[1].Analysis[analysis.PHashDeep] {
		t.Fatalf("library deep scan: %d %v", code, libs.libs[1].Analysis)
	}

	if code, body := send(t, s, "POST", "/api/settings/analysis/run", `{"task": "phash", "library_id": 2, "deep": true}`); code != 200 ||
		!strings.Contains(body, `"queued": 6`) || queued != [3]any{int64(2), int64(0), true} {
		t.Fatalf("run now: %d %s %v", code, body, queued)
	}
	for body, want := range map[string]int{
		`{"task": "phash", "library_id": 1}`:  400, // a music library
		`{"task": "phash", "library_id": 99}`: 404,
		`{"task": "frames"}`:                  400,
		`{"task": "fingerprint"}`:             400,
		`{"task": "phash", "x": 1}`:           400,
	} {
		if code, _ := send(t, s, "POST", "/api/settings/analysis/run", body); code != want {
			t.Errorf("%s: %d, want %d", body, code, want)
		}
	}
}
