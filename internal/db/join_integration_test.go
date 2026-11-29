package db

import (
	"context"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/scan"
)

// Albums matched to the same MusicBrainz release group are joined: a box
// set's disc and a remix fold into the original album, and the next scan
// files their songs there instead of making the duplicates again.
func TestIntegrationJoinAlbums(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	lib, err := d.CreateLibrary(ctx, catalog.Library{Name: "Music", MediaType: "music", Paths: []string{t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	add := func(album string, year int, edition string, disc, number int, song, path string) int64 {
		t.Helper()
		id, err := d.FindOrCreateTitle(ctx, lib.ID, "music", scan.ParsedName{Title: album, Year: year, Artist: "Rush", SortName: "rush " + album})
		if err != nil {
			t.Fatal(err)
		}
		ed, err := d.FindOrCreateEdition(ctx, id, edition, 0)
		if err != nil {
			t.Fatal(err)
		}
		tr, err := d.FindOrCreateTrack(ctx, id, disc, number, song, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := d.UpsertVersion(ctx, ed, scan.NewVersion{Path: path, SizeBytes: 1, Fingerprint: path, TrackID: tr}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	echo := add("Test for Echo", 1996, "original", 1, 1, "Test for Echo", "/m/Test for Echo (1996)/01.flac")
	add("Test for Echo", 1996, "original", 1, 2, "Driven", "/m/Test for Echo (1996)/02.flac")
	box := add("Test for Echo", 2013, "original", 4, 2, "Driven", "/m/Studio Albums (2013)/Digital Media 04/02.flac")
	trails := add("Vapor Trails", 2002, "original", 1, 1, "One Little Victory", "/m/Vapor Trails (2002)/01.flac")
	remix := add("Vapor Trails", 2013, "extended_mix", 1, 1, "One Little Victory", "/m/Vapor Trails Remixed (2013)/01.flac")
	other := add("Counterparts", 1993, "original", 1, 1, "Animate", "/m/Counterparts (1993)/01.flac")
	art := func(id int64, kind string) {
		if _, err := d.Pool.Exec(ctx, `INSERT INTO title_art (title_id, kind, content_type, data) VALUES ($1, $2, 'image/png', 'x')`, id, kind); err != nil {
			t.Fatal(err)
		}
	}
	art(echo, "poster")
	art(box, "poster")
	art(box, "background")
	for id, rg := range map[int64]string{echo: "rg-echo", box: "rg-echo", trails: "rg-trails", remix: "rg-trails", other: "rg-counterparts"} {
		if _, err := d.Pool.Exec(ctx, `UPDATE titles SET mb_release_group_id = $2 WHERE id = $1`, id, rg); err != nil {
			t.Fatal(err)
		}
	}

	n, err := d.JoinAlbums(ctx, lib.ID)
	if err != nil || n != 2 {
		t.Fatalf("joined %d, %v; want 2", n, err)
	}
	var titles int
	if err := d.Pool.QueryRow(ctx, `SELECT count(*) FROM titles WHERE library_id = $1`, lib.ID).Scan(&titles); err != nil || titles != 3 {
		t.Fatalf("%d titles left, want 3 (%v)", titles, err)
	}

	// The box set's "Driven" (disc 4) is another copy of the album's track 2.
	eds, err := d.AlbumTracks(ctx, echo)
	if err != nil || len(eds) != 1 || len(eds[0].Tracks) != 2 {
		t.Fatalf("Test for Echo: %+v, %v", eds, err)
	}
	if tr := eds[0].Tracks[1]; tr.Name != "Driven" || tr.Disc != 1 || len(tr.Versions) != 2 {
		t.Errorf("Driven = %+v, want disc 1 with two files", tr)
	}
	// The kept album keeps its poster and gains the box set's background.
	var kinds []string
	if err := d.Pool.QueryRow(ctx, `SELECT array_agg(kind ORDER BY kind) FROM title_art WHERE title_id = $1`, echo).Scan(&kinds); err != nil ||
		len(kinds) != 2 {
		t.Errorf("art kinds %v, %v", kinds, err)
	}

	// The remix is the album's Remix edition, sharing its tracks.
	eds, err = d.AlbumTracks(ctx, trails)
	if err != nil || len(eds) != 2 {
		t.Fatalf("Vapor Trails editions: %+v, %v", eds, err)
	}
	if eds[0].Tracks[0].ID != eds[1].Tracks[0].ID {
		t.Errorf("the editions don't share the track: %+v", eds)
	}

	// A rescan files the joined copies on the kept albums.
	if got := add("Test for Echo", 2013, "original", 4, 2, "Driven", "/m/Studio Albums (2013)/Digital Media 04/02.flac"); got != echo {
		t.Errorf("rescanned box disc went to %d, want %d", got, echo)
	}
	if got := add("Vapor Trails", 2013, "extended_mix", 1, 1, "One Little Victory", "/m/Vapor Trails Remixed (2013)/01.flac"); got != trails {
		t.Errorf("rescanned remix went to %d, want %d", got, trails)
	}
	if err := d.Pool.QueryRow(ctx, `SELECT count(*) FROM titles WHERE library_id = $1`, lib.ID).Scan(&titles); err != nil || titles != 3 {
		t.Errorf("%d titles after the rescan, want 3 (%v)", titles, err)
	}
	if n, err := d.JoinAlbums(ctx, 0); err != nil || n != 0 {
		t.Errorf("second join: %d, %v", n, err)
	}
}
