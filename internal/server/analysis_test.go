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
		!strings.Contains(body, `"id": "phash"`) || !strings.Contains(body, `"built": false`) {
		t.Fatalf("get: %d %s", code, body)
	}
	if code, body := send(t, s, "PUT", "/api/settings/analysis", `{"fingerprint": false}`); code != 200 || saved.On(analysis.Fingerprint) ||
		!strings.Contains(body, `"enabled": false`) {
		t.Fatalf("off: %d %s %v", code, body, saved)
	}
	for _, bad := range []string{`{}`, `{"nope": true}`, `{"phash": true}`, `not json`} {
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
	for _, bad := range []string{`{"analysis": {"phash": true}}`, `{"analysis": {"nope": null}}`, `{"analysis": {}}`} {
		if code, _ := send(t, s, "PATCH", "/api/libraries/1", bad); code != 400 {
			t.Errorf("%s: %d", bad, code)
		}
	}
	if code, _ := send(t, s, "PATCH", "/api/libraries/2", `{"analysis": {"fingerprint": false}}`); code != 400 {
		t.Errorf("songs task on a movie library: %d", code)
	}
}
