package server

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFingerprintSetting(t *testing.T) {
	on := true
	s := New(Options{Libraries: &fakeLibraries{}, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), IsDir: func(string) bool { return true },
		Fingerprints: &Fingerprints{
			Enabled:    func(context.Context) bool { return on },
			SetEnabled: func(_ context.Context, v bool) error { on = v; return nil },
			Status: func(context.Context) (FingerprintStatus, error) {
				st := FingerprintStatus{Enabled: on, Files: map[string]int{"waiting": 624}}
				if !on {
					st.Waiting = "turned off"
				}
				return st, nil
			},
		}})
	send := func(method, body string) (int, string) {
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest(method, "/api/settings/fingerprints", strings.NewReader(body)))
		return rec.Code, rec.Body.String()
	}
	if code, body := send("GET", ""); code != 200 || !strings.Contains(body, `"enabled": true`) || !strings.Contains(body, `"waiting": 624`) {
		t.Fatalf("get: %d %s", code, body)
	}
	if code, body := send("PUT", `{"enabled": false}`); code != 200 || on || !strings.Contains(body, `"waiting": "turned off"`) {
		t.Fatalf("off: %d %s", code, body)
	}
	if code, _ := send("PUT", `{}`); code != 400 {
		t.Errorf("empty: %d", code)
	}
}
