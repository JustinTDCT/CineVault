package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/pkg/imagecache"
)

// Pages only ever see this server's image URLs, and art a person picks is
// stored as the source's address.
func TestLocalImages(t *testing.T) {
	store := &fakeLibraries{}
	art := &fakeArt{set: map[string]string{}}
	images := &imagecache.Store{Dir: t.TempDir(), Secret: []byte("k"), Prefix: "/api/images/"}
	s := New(Options{Libraries: store, ArtStore: art, Artwork: art, Images: images, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})

	tt := catalog.Title{PosterURL: "https://image.tmdb.org/t/p/w500/p.jpg", BackdropURL: "/api/art/3",
		Cast: []catalog.CastMember{{Name: "Ripley", ProfileURL: "https://image.tmdb.org/t/p/w185/r.jpg"}}}
	s.localTitle(&tt)
	if !strings.HasPrefix(tt.PosterURL, "/api/images/") || tt.BackdropURL != "/api/art/3" || !strings.HasPrefix(tt.Cast[0].ProfileURL, "/api/images/") {
		t.Errorf("title: %+v", tt)
	}
	seasons := []catalog.Season{{PosterURL: "https://image.tmdb.org/s.jpg", Episodes: []catalog.Episode{{StillURL: "https://image.tmdb.org/e.jpg"}}}}
	s.localSeasons(seasons)
	if !strings.HasPrefix(seasons[0].PosterURL, "/api/images/") || !strings.HasPrefix(seasons[0].Episodes[0].StillURL, "/api/images/") {
		t.Errorf("seasons: %+v", seasons)
	}

	code, body := send(t, s, "GET", "/api/titles/1/art?kind=poster", "")
	var res artResponse
	if err := json.Unmarshal([]byte(body), &res); err != nil || code != 200 || !strings.HasPrefix(res.Options[0].URL, "/api/images/") || strings.Contains(body, "https://img/") {
		t.Fatalf("art options: %d %s", code, body)
	}
	pick, _ := json.Marshal(map[string]string{"kind": "poster", "url": res.Options[0].URL})
	if code, _ := send(t, s, "PUT", "/api/titles/1/art", string(pick)); code != http.StatusNoContent || art.set["poster"] != "https://img/poster.jpg" {
		t.Errorf("picked art stored as %q (%d)", art.set["poster"], code)
	}
	forged, _ := json.Marshal(map[string]string{"kind": "poster", "url": "/api/images/aHR0cHM6Ly9ldmlsL3guanBn.forged"})
	if code, _ := send(t, s, "PUT", "/api/titles/1/art", string(forged)); code != http.StatusBadRequest {
		t.Errorf("forged local URL: %d", code)
	}
	// The store's own route answers (here: the source can't be reached).
	if code, _ := send(t, s, "GET", "/api/images/nope", ""); code != http.StatusNotFound {
		t.Errorf("bad image URL: %d", code)
	}
	if got := TitleImageURLs([]catalog.Title{{PosterURL: "a", BackdropURL: "b", Cast: []catalog.CastMember{{ProfileURL: "c"}}}}); strings.Join(got, ",") != "a,b,c" {
		t.Errorf("image URLs: %v", got)
	}
}
