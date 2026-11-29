package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/match"
)

type fakeOrders struct{ set string }

func (f *fakeOrders) List(_ context.Context, id int64) (string, []match.EpisodeOrder, error) {
	switch id {
	case 1:
		return "tmdb", []match.EpisodeOrder{{ID: "tmdb", Name: "Aired order", Source: "TMDb"}, {ID: "tvdb:dvd", Name: "DVD order", Source: "TheTVDB"}}, nil
	case 2:
		return "", nil, match.ErrNotAShow
	}
	return "", nil, match.ErrNoTitle
}

func (f *fakeOrders) Set(_ context.Context, id int64, order string) (int, error) {
	if _, _, err := f.List(context.Background(), id); err != nil {
		return 0, err
	}
	f.set = order
	return 14, nil
}

func TestEpisodeOrderEndpoints(t *testing.T) {
	orders := &fakeOrders{}
	s := New(Options{Libraries: &fakeLibraries{}, EpisodeOrders: orders, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if code, body := send(t, s, "GET", "/api/titles/1/episode-orders", ""); code != 200 || !strings.Contains(body, `"current": "tmdb"`) || !strings.Contains(body, `"tvdb:dvd"`) {
		t.Errorf("list: %d %s", code, body)
	}
	if code, _ := send(t, s, "GET", "/api/titles/2/episode-orders", ""); code != http.StatusBadRequest {
		t.Errorf("movie: %d", code)
	}
	if code, _ := send(t, s, "GET", "/api/titles/3/episode-orders", ""); code != http.StatusNotFound {
		t.Errorf("missing: %d", code)
	}
	if code, body := send(t, s, "PUT", "/api/titles/1/episode-order", `{"order":"tvdb:dvd"}`); code != 200 || orders.set != "tvdb:dvd" || !strings.Contains(body, `"episodes": 14`) {
		t.Errorf("set: %d %s", code, body)
	}
	if code, _ := send(t, s, "PUT", "/api/titles/1/episode-order", `{}`); code != http.StatusBadRequest {
		t.Errorf("empty: %d", code)
	}
	s.scanning.Lock()
	if code, _ := send(t, s, "PUT", "/api/titles/1/episode-order", `{"order":"tmdb"}`); code != http.StatusConflict {
		t.Errorf("during scan: %d", code)
	}
	s.scanning.Unlock()
	if code, _ := send(t, New(Options{Libraries: &fakeLibraries{}}), "GET", "/api/titles/1/episode-orders", ""); code != http.StatusServiceUnavailable {
		t.Errorf("no tmdb: %d", code)
	}
}
