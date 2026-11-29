package db

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/match"
	"github.com/JustinTDCT/CineVault/internal/scan"
	"github.com/JustinTDCT/CineVault/pkg/cacheapi"
)

// A subscriber's combined record (decision 0004): its details fill the
// title's fields except one a person locked, and the rest is kept as the
// title's cache extras until the record is withdrawn.
func TestIntegrationCombinedRecordApplied(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a-ha - Take On Me (Official Video).mp4"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	lib, err := d.CreateLibrary(ctx, catalog.Library{Name: "Music Videos", MediaType: "musicvideo", Paths: []string{dir}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (scan.Scanner{Store: d, Prober: stubProber{}}).Scan(ctx, lib); err != nil {
		t.Fatal(err)
	}
	if _, err := (match.MusicVideoMatcher{Store: d, Source: stubMB{}}).MatchLibrary(ctx, lib.ID); err != nil {
		t.Fatal(err)
	}
	items, err := d.CacheItems(ctx)
	if err != nil || len(items) != 1 {
		t.Fatalf("items %+v %v", items, err)
	}
	it := items[0]
	if _, err := d.Pool.Exec(ctx, `UPDATE titles SET overview = 'Mine', locked_fields = ARRAY['overview'] WHERE id = $1`, it.TitleID); err != nil {
		t.Fatal(err)
	}
	rec := cacheapi.Record{Key: it.Key, Status: cacheapi.StatusReady, RecordVersion: 3,
		Credits: &cacheapi.Credits{Song: "Take On Me", Artist: "a-ha", Sources: map[string][]string{"song": {"s1"}, "artist": {"s1"}}},
		Details: &cacheapi.Details{Overview: "The cache's overview", Tagline: "Talking away", ReleaseDate: "1985-01-01",
			Genres: []string{"Synth-pop"}, Directors: []string{"Steve Barron"}, Awards: "6 MTV VMAs",
			Cast: []cacheapi.CastMember{{Name: "Morten Harket"}}, ExternalIDs: map[string]string{"imdb": "tt9999999"}},
		Ratings: &cacheapi.Ratings{UpdatedAt: time.Now(), Scores: []cacheapi.Score{{Source: "imdb", Value: 8.1, Max: 10}}},
		Artwork: &cacheapi.Artwork{Images: []cacheapi.Image{{Kind: "logo", URL: "https://assets.fanart.tv/l.png", Source: "fanart"}}},
		Sources: []cacheapi.Source{{ID: "s1", Name: "MusicBrainz"}}}
	if err := d.ApplyRecord(ctx, it.TitleID, rec); err != nil {
		t.Fatal(err)
	}
	got, err := d.Title(ctx, it.TitleID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Overview != "Mine" || got.Tagline != "Talking away" || got.ReleaseDate != "1985-01-01" || len(got.Genres) != 1 ||
		got.IMDbID != "tt9999999" || len(got.Cast) != 1 || len(got.Directors) != 1 {
		t.Errorf("fields after the record = %+v", got)
	}
	x := got.CacheExtra
	if x == nil || x.Awards != "6 MTV VMAs" || x.Ratings == nil || x.Ratings.Scores[0].Value != 8.1 || len(x.Artwork.Images) != 1 {
		t.Errorf("extras = %+v", x)
	}
	// Withdrawn: the extras go; the fields written stay.
	if err := d.ApplyRecord(ctx, it.TitleID, cacheapi.Record{Key: it.Key, Status: cacheapi.StatusWithdrawn, RecordVersion: 4}); err != nil {
		t.Fatal(err)
	}
	if got, _ := d.Title(ctx, it.TitleID); got.CacheExtra != nil || got.Tagline != "Talking away" {
		t.Errorf("after withdrawal: extras %+v, tagline %q", got.CacheExtra, got.Tagline)
	}
}
