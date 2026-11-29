package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
)

func TestSources(t *testing.T) {
	var saved MetadataSources
	s := New(Options{Libraries: &fakeLibraries{}, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Sources: &SourceSettings{
		Get: func() MetadataSources { return saved },
		Set: func(_ context.Context, m MetadataSources) error { saved = m; return nil },
	}})
	if code, body := send(t, s, "GET", "/api/settings/sources", ""); code != 200 || !strings.Contains(body, `"audible": false`) {
		t.Errorf("get: %d %s", code, body)
	}
	if code, body := send(t, s, "PUT", "/api/settings/sources", `{"audible":true}`); code != 200 || !saved.Audible || !strings.Contains(body, `"audible": true`) {
		t.Errorf("put: %d %s", code, body)
	}
	if code, _ := send(t, s, "PUT", "/api/settings/sources", `{"amazon":true}`); code != http.StatusBadRequest {
		t.Errorf("bad: %d", code)
	}
	if code, _ := send(t, New(Options{Libraries: &fakeLibraries{}}), "GET", "/api/settings/sources", ""); code != http.StatusNotFound {
		t.Errorf("none: %d", code)
	}
}
