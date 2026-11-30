package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/pkg/cacheapi"
)

func TestDisplaySettings(t *testing.T) {
	saved := Display{RatingRegion: DefaultRatingRegion}
	s := New(Options{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), PingDB: func(context.Context) error { return nil },
		Display: &DisplaySettings{Get: func() Display { return saved }, Set: func(_ context.Context, d Display) error { saved = d; return nil }}})
	put := func(body string) (int, string) {
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/settings/display", strings.NewReader(body)))
		return rec.Code, rec.Body.String()
	}
	if code, body := do(t, s, http.MethodGet, "/api/settings/display"); code != 200 || !strings.Contains(body, `"rating_region": "US"`) {
		t.Fatalf("get: %d %s", code, body)
	}
	if code, body := put(`{"rating_region": " gb "}`); code != 200 || saved.RatingRegion != "GB" || !strings.Contains(body, `"GB"`) {
		t.Errorf("put: %d %s, saved %+v", code, body, saved)
	}
	// Explicit music: 18 until changed; changing it keeps the region.
	if _, body := do(t, s, http.MethodGet, "/api/settings/display"); !strings.Contains(body, `"explicit_age": 18`) {
		t.Errorf("default explicit age: %s", body)
	}
	if code, body := put(`{"explicit_age": 16}`); code != 200 || saved.ExplicitAge != 16 || saved.RatingRegion != "GB" || catalog.ExplicitAge() != 16 {
		t.Errorf("explicit age: %d %s, saved %+v", code, body, saved)
	}
	catalog.SetExplicitAge(catalog.DefaultExplicitAge)
	for _, bad := range []string{`{"rating_region": "GBR"}`, `{"rating_region": ""}`, `{"region": "US"}`, `{"explicit_age": 12}`, `{}`} {
		if code, _ := put(bad); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", bad, code)
		}
	}
}

// The region's rating comes from the cache's list for a subscriber, else
// from TMDb's; a region with none gives no rating.
func TestContentRating(t *testing.T) {
	ti := catalog.Title{ContentRatings: []cacheapi.Rating{{Country: "US", Rating: "R"}, {Country: "GB", Rating: "18"}}}
	contentRating(&ti, "GB")
	if ti.ContentRating != "18" {
		t.Errorf("TMDb's = %q", ti.ContentRating)
	}
	ti.CacheExtra = &catalog.CacheExtra{ContentRatings: []cacheapi.Rating{{Country: "GB", Rating: "15"}}}
	contentRating(&ti, "gb")
	if ti.ContentRating != "15" {
		t.Errorf("the cache's = %q", ti.ContentRating)
	}
	contentRating(&ti, "DE")
	if ti.ContentRating != "" {
		t.Errorf("no DE rating = %q", ti.ContentRating)
	}
}
