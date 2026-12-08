package db

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/scan"
)

// Music (Music spec): songs, an artist's albums and appearances, plays and
// playlists.
func TestIntegrationMusicPages(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	files := map[string][]string{
		filepath.Join("3 Doors Down", "Away From the Sun (2002)"): {"3 Doors Down - 01 - When I'm Gone.flac", "3 Doors Down - 02 - Away From the Sun.flac"},
		filepath.Join("3 Doors Down", "Another 700 Miles (2003)"): {"3 Doors Down - 01 - Kryptonite (live).flac"},
		filepath.Join("Various Artists", "Rock Hits (2005)"):      {"Various Artists - 01 - Here Without You.flac", "Various Artists - 02 - Other Song.flac"},
	}
	for folder, names := range files {
		if err := os.MkdirAll(filepath.Join(dir, folder), 0o755); err != nil {
			t.Fatal(err)
		}
		for _, n := range names {
			if err := os.WriteFile(filepath.Join(dir, folder, n), []byte(n), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "3 Doors Down", "artist.jpg"), []byte("jpg"), 0o644); err != nil {
		t.Fatal(err)
	}
	lib, err := d.CreateLibrary(ctx, catalog.Library{Name: "Music", MediaType: "music", Paths: []string{dir}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (scan.Scanner{Store: d, Prober: stubProber{}}).Scan(ctx, lib); err != nil {
		t.Fatal(err)
	}
	// The compilation's first song is by 3 Doors Down.
	if _, err := d.Pool.Exec(ctx, `UPDATE tracks SET artist = '3 Doors Down' WHERE name = 'Here Without You'`); err != nil {
		t.Fatal(err)
	}
	owner, err := d.CreateUser(ctx, catalog.NewUser{Kind: catalog.UserOwner, Name: "Justin", Email: "j@example.com", PasswordHash: "pw", PINHash: "p"})
	if err != nil {
		t.Fatal(err)
	}
	me := catalog.WithPerson(ctx, owner.ID)

	all, total, err := d.Songs(me, catalog.SongQuery{LibraryID: lib.ID, ExplicitOK: true, UserID: owner.ID})
	if err != nil || total != 5 || len(all) != 5 || all[0].Name != "Away From the Sun" {
		t.Fatalf("songs %d %+v %v", total, all, err)
	}
	by3dd, _, _ := d.Songs(me, catalog.SongQuery{LibraryID: lib.ID, Artist: "3 doors down", Sort: catalog.SongSortYear, ExplicitOK: true})
	if len(by3dd) != 4 || by3dd[0].Album != "Away From the Sun" || by3dd[3].Artist != "3 Doors Down" || by3dd[3].AlbumArtist != "Various Artists" {
		t.Errorf("by artist %+v", by3dd)
	}
	if found, n, _ := d.Songs(me, catalog.SongQuery{LibraryID: lib.ID, Search: "krypto", ExplicitOK: true}); n != 1 || found[0].Name != "Kryptonite (live)" {
		t.Errorf("search %+v", found)
	}
	// Explicit songs are left out for those who may not have them.
	if _, err := d.Pool.Exec(ctx, `UPDATE versions SET explicit = true WHERE path LIKE '%Kryptonite%'`); err != nil {
		t.Fatal(err)
	}
	if _, n, _ := d.Songs(me, catalog.SongQuery{LibraryID: lib.ID}); n != 4 {
		t.Errorf("without explicit: %d", n)
	}
	// Hidden libraries too.
	if _, n, _ := d.Songs(me, catalog.SongQuery{LibraryID: lib.ID, ExplicitOK: true, Access: catalog.TitleFilter{Hidden: []int64{lib.ID}}}); n != 0 {
		t.Errorf("hidden library: %d", n)
	}

	// Plays: most played first.
	gone := by3dd[1]
	for i := 0; i < 3; i++ {
		if err := d.RecordSongPlay(ctx, owner.ID, gone.VersionID, 200); err != nil {
			t.Fatal(err)
		}
	}
	if top, _, _ := d.Songs(me, catalog.SongQuery{LibraryID: lib.ID, Sort: catalog.SongSortPlays, Desc: true, UserID: owner.ID, ExplicitOK: true}); top[0].TrackID != gone.TrackID || top[0].Plays != 3 {
		t.Errorf("most played %+v", top[0])
	}

	// The artist page's albums, appearances and types.
	own, appears, err := d.ArtistAlbumIDs(ctx, lib.ID, "3 Doors Down", catalog.TitleFilter{})
	if err != nil || len(own) != 2 || len(appears) != 1 || own[0].Songs != 1 {
		t.Fatalf("artist albums %+v %v %v", own, appears, err)
	}
	if _, err := d.Pool.Exec(ctx, `UPDATE titles SET mb_release_group_id = gen_random_uuid()::text WHERE artist = '3 Doors Down'`); err != nil {
		t.Fatal(err)
	}
	fill, _ := d.AlbumsToFill(ctx, "3 doors down")
	if len(fill) != 2 {
		t.Fatalf("to fill %+v", fill)
	}
	if err := d.SetAlbumType(ctx, own[0].Title.ID, "ep · live", "4f29ecd7-21a5-4c03-b9ba-d0cfe9488f8c"); err != nil {
		t.Fatal(err)
	}
	d.SetAlbumType(ctx, own[1].Title.ID, "", "")
	if fill, _ := d.AlbumsToFill(ctx, "3 Doors Down"); len(fill) != 0 {
		t.Errorf("still to fill %+v", fill)
	}
	if id, _ := d.ArtistMBID(ctx, "3 DOORS DOWN"); id != "4f29ecd7-21a5-4c03-b9ba-d0cfe9488f8c" {
		t.Errorf("artist mbid %q", id)
	}
	own, _, _ = d.ArtistAlbumIDs(ctx, lib.ID, "3 Doors Down", catalog.TitleFilter{})
	if own[0].ReleaseType != "ep · live" {
		t.Errorf("type %+v", own)
	}
	if folders, _ := d.ArtistFolders(ctx, "3 Doors Down"); len(folders) != 2 {
		t.Errorf("folders %v", folders)
	}
	a, err := d.Artist(ctx, "3 Doors Down")
	if err != nil || a.ID == 0 || a.LookedUpAt != nil {
		t.Fatalf("artist %+v %v", a, err)
	}
	a.PhotoFrom, a.PhotoPath, a.Bio = "folder", "/x/artist.jpg", "An American rock band."
	if err := d.SaveArtist(ctx, a); err != nil {
		t.Fatal(err)
	}
	if b, _ := d.ArtistByID(ctx, a.ID); b.PhotoPath != "/x/artist.jpg" || b.LookedUpAt == nil || b.Bio == "" {
		t.Errorf("saved %+v", b)
	}
	if again, _ := d.Artist(ctx, "3 doors DOWN"); again.ID != a.ID {
		t.Error("one row per name, any case")
	}

	// Playlists.
	pid, err := d.SavePlaylist(me, 0, catalog.PlaylistEdit{Name: "Road trip", OwnerID: owner.ID, Scope: catalog.ChannelShared, ShareWith: "picked", Picks: []int64{owner.ID}})
	if err != nil {
		t.Fatal(err)
	}
	ids := []int64{all[0].TrackID, all[1].TrackID, all[2].TrackID}
	if n, err := d.AddPlaylistItems(me, pid, ids, -1); err != nil || n != 3 {
		t.Fatalf("add %d %v", n, err)
	}
	if n, _ := d.AddPlaylistItems(me, pid, []int64{all[3].TrackID, 999999}, 1); n != 1 {
		t.Errorf("insert with a missing song: %d", n)
	}
	items, _ := d.PlaylistItems(me, pid)
	if len(items) != 4 || items[1].TrackID != all[3].TrackID || items[2].TrackID != all[1].TrackID {
		t.Fatalf("items %+v", items)
	}
	d.OrderPlaylist(me, pid, []int64{items[3].ID, items[0].ID})
	items2, _ := d.PlaylistItems(me, pid)
	if items2[0].ID != items[3].ID || items2[1].ID != items[0].ID || items2[2].ID != items[1].ID {
		t.Errorf("order %+v", items2)
	}
	if ok, _ := d.RemovePlaylistItem(me, pid, items[0].ID); !ok {
		t.Error("remove")
	}
	p, err := d.Playlist(me, pid)
	if err != nil || p.Songs != 3 || len(p.Picks) != 1 || len(p.CoverIDs) == 0 || p.OwnerName != "Justin" {
		t.Fatalf("playlist %+v %v", p, err)
	}
	// Songs in a playlist's order.
	trackIDs := []int64{items2[0].TrackID, items2[2].TrackID}
	if ss, _, _ := d.Songs(me, catalog.SongQuery{TrackIDs: trackIDs, ExplicitOK: true}); len(ss) != 2 || ss[0].TrackID != trackIDs[0] {
		t.Errorf("playlist order %+v", ss)
	}
	cp, err := d.CopyPlaylist(me, pid, catalog.PlaylistEdit{Name: "Road trip (copy)", OwnerID: owner.ID, Scope: catalog.ChannelPersonal, ShareWith: "everyone"})
	if c, _ := d.Playlist(me, cp); err != nil || c.Songs != 3 || c.Scope != catalog.ChannelPersonal {
		t.Errorf("copy %+v %v", c, err)
	}
	d.SetPlaylistMember(me, pid, "added")
	if p, _ := d.Playlist(me, pid); p.Member != "added" {
		t.Errorf("member %q", p.Member)
	}
	if ps, _ := d.Playlists(me); len(ps) != 2 {
		t.Errorf("playlists %d", len(ps))
	}
	// M3U matching.
	path0 := filepath.Join(dir, "3 Doors Down", "Away From the Sun (2002)", "3 Doors Down - 01 - When I'm Gone.flac")
	if m, _ := d.TracksByPath(ctx, []string{path0, "/nowhere.flac"}); len(m) != 1 {
		t.Errorf("by path %v", m)
	}
	if m, _ := d.TracksByFileName(ctx, []string{"3 doors down - 01 - when i'm gone.flac"}); len(m["3 doors down - 01 - when i'm gone.flac"]) != 1 {
		t.Errorf("by name %v", m)
	}
	if id, _ := d.TrackByArtistTitle(ctx, "3 doors down", "here without you"); id == 0 {
		t.Error("by artist and title")
	}
	if id, _ := d.TrackByArtistTitle(ctx, "Nobody", "Here Without You"); id != 0 {
		t.Error("wrong artist")
	}
	if err := d.DeletePlaylist(ctx, pid); err != nil {
		t.Fatal(err)
	}
}
