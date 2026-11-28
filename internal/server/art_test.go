package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/artwork"
	"github.com/JustinTDCT/CineVault/internal/catalog"
)

type fakeArt struct {
	set     map[string]string
	cleared []string
	saved   []byte
	err     error
}

func (f *fakeArt) SetTitleArt(_ context.Context, id int64, kind, url string) error {
	f.set[kind] = url
	return nil
}
func (f *fakeArt) ClearTitleArt(_ context.Context, id int64, kind string) error {
	f.cleared = append(f.cleared, kind)
	return nil
}
func (f *fakeArt) SaveTitleArt(_ context.Context, id int64, kind, ctype string, data []byte) (string, error) {
	f.saved = data
	return "/api/art/7", nil
}
func (f *fakeArt) TitleArt(_ context.Context, id int64) (string, []byte, error) {
	if id != 7 {
		return "", nil, catalog.ErrNotFound
	}
	return "image/png", f.saved, nil
}
func (f *fakeArt) Options(_ context.Context, t catalog.Title, kind string) ([]artwork.Option, error) {
	if f.err != nil {
		return nil, f.err
	}
	return []artwork.Option{{URL: "https://img/" + kind + ".jpg", ThumbURL: "https://img/t.jpg", Source: "TMDb"}}, nil
}

func artServer() (*Server, *fakeArt) {
	a := &fakeArt{set: map[string]string{}}
	return New(Options{Libraries: &fakeLibraries{}, ArtStore: a, Artwork: a, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}), a
}

func TestTitleArt(t *testing.T) {
	s, a := artServer()
	code, body := send(t, s, "GET", "/api/titles/1/art?kind=poster", "")
	var res artResponse
	if err := json.Unmarshal([]byte(body), &res); err != nil || code != 200 || len(res.Options) != 1 || res.Options[0].URL != "https://img/poster.jpg" || res.Kind != "poster" {
		t.Fatalf("poster options: %d %s", code, body)
	}
	a.err = errors.New("TMDb answered 503")
	code, body = send(t, s, "GET", "/api/titles/1/art?kind=background", "")
	if code != 200 || !strings.Contains(body, "503") || !strings.Contains(body, `"options": []`) {
		t.Errorf("source down still answers: %d %s", code, body)
	}
	for path, want := range map[string]int{
		"/api/titles/1/art?kind=logo":   http.StatusBadRequest,
		"/api/titles/2/art?kind=poster": http.StatusNotFound,
		"/api/titles/x/art?kind=poster": http.StatusBadRequest,
	} {
		if code, _ := send(t, s, "GET", path, ""); code != want {
			t.Errorf("%s: %d, want %d", path, code, want)
		}
	}

	if code, _ := send(t, s, "PUT", "/api/titles/1/art", `{"kind":"poster","url":"https://image.tmdb.org/t/p/w780/x.jpg"}`); code != http.StatusNoContent ||
		a.set["poster"] != "https://image.tmdb.org/t/p/w780/x.jpg" {
		t.Errorf("set: %d %v", code, a.set)
	}
	if code, _ := send(t, s, "PUT", "/api/titles/1/art", `{"kind":"background","url":"/api/art/12"}`); code != http.StatusNoContent || a.set["background"] != "/api/art/12" {
		t.Errorf("set an upload: %d %v", code, a.set)
	}
	for _, bad := range []string{`{"kind":"poster","url":"javascript:alert(1)"}`, `{"kind":"poster","url":"/etc/passwd"}`, `{"kind":"poster","url":"https://"}`, `{"kind":"x","url":"https://a/b"}`, `{"kind":"poster"}`} {
		if code, _ := send(t, s, "PUT", "/api/titles/1/art", bad); code != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, code)
		}
	}
	if code, _ := send(t, s, "DELETE", "/api/titles/1/art?kind=background", ""); code != http.StatusNoContent || a.cleared[0] != "background" {
		t.Errorf("clear: %d %v", code, a.cleared)
	}

	var buf bytes.Buffer
	_ = png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 3)))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/api/titles/1/art/upload?kind=poster", bytes.NewReader(buf.Bytes())))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "/api/art/7") || !bytes.Equal(a.saved, buf.Bytes()) {
		t.Errorf("upload: %d %s", rec.Code, rec.Body.String())
	}
	if code, _ := send(t, s, "POST", "/api/titles/1/art/upload?kind=poster", "<svg onload=alert(1)>"); code != http.StatusUnsupportedMediaType {
		t.Errorf("not an image: %d", code)
	}
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/art/7", nil))
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("serve: %d %v", rec.Code, rec.Header())
	}
	if code, _ := send(t, s, "GET", "/api/art/8", ""); code != http.StatusNotFound {
		t.Errorf("missing art: %d", code)
	}
}
