package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/metakeys"
)

type memSettings struct{ m map[string][]byte }

func (s *memSettings) Setting(_ context.Context, k string, v any) (bool, error) {
	b, ok := s.m[k]
	if !ok {
		return false, nil
	}
	return true, json.Unmarshal(b, v)
}
func (s *memSettings) SaveSetting(_ context.Context, k string, v any) error {
	b, err := json.Marshal(v)
	s.m[k] = b
	return err
}

func TestMetadataKeys(t *testing.T) {
	ks := metakeys.New(&memSettings{m: map[string][]byte{}}, func(string) string { return "" })
	s := New(Options{Libraries: &fakeLibraries{}, MetadataKeys: ks, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if code, body := send(t, s, "GET", "/api/settings/metadata-keys", ""); code != 200 || !strings.Contains(body, `"id": "fanart"`) {
		t.Errorf("list: %d %s", code, body)
	}
	secret := "my-own-tmdb-token-WXYZ"
	code, body := send(t, s, "PUT", "/api/settings/metadata-keys/tmdb", `{"value":"`+secret+`"}`)
	if code != 200 || strings.Contains(body, secret) || !strings.Contains(body, `"hint": "WXYZ"`) || ks.Get("tmdb") != secret {
		t.Errorf("set: %d %s", code, body)
	}
	if code, _ := send(t, s, "PUT", "/api/settings/metadata-keys/tmdb", `{"value":"two words"}`); code != http.StatusBadRequest {
		t.Errorf("bad value: %d", code)
	}
	if code, _ := send(t, s, "PUT", "/api/settings/metadata-keys/nope", `{"value":"x"}`); code != http.StatusNotFound {
		t.Errorf("unknown: %d", code)
	}
	if code, _ := send(t, s, "DELETE", "/api/settings/metadata-keys/tmdb", ""); code != 200 || ks.Get("tmdb") != "" {
		t.Errorf("delete: %d", code)
	}
}
