package server

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

func TestSectionOf(t *testing.T) {
	for rt, want := range map[string]string{
		"": "albums", "album": "albums", "ep": "eps", "single": "eps", "album · live": "live", "ep · live": "live",
		"album · compilation": "compilations", "album · soundtrack": "other", "album · remix": "other", "broadcast": "other",
	} {
		if got := sectionOf(rt); got != want {
			t.Errorf("sectionOf(%q) = %q, want %q", rt, got, want)
		}
	}
}

func TestArtistPhotoIn(t *testing.T) {
	dir := t.TempDir()
	album := filepath.Join(dir, "AC-DC", "Back in Black (1980)", "CD 1")
	os.MkdirAll(album, 0o755)
	os.WriteFile(filepath.Join(dir, "AC-DC", "Folder.JPG"), []byte("x"), 0o644)
	files := []string{filepath.Join(album, "01.flac")}
	if got := artistPhotoIn(files, "AC/DC"); got != filepath.Join(dir, "AC-DC", "Folder.JPG") {
		t.Errorf("photo %q", got)
	}
	// A folder not named for the artist (a flat library) isn't theirs.
	flat := filepath.Join(dir, "Music", "Back in Black")
	os.MkdirAll(flat, 0o755)
	os.WriteFile(filepath.Join(dir, "Music", "folder.jpg"), []byte("x"), 0o644)
	if got := artistPhotoIn([]string{filepath.Join(flat, "01.flac")}, "AC/DC"); got != "" {
		t.Errorf("flat library: %q", got)
	}
	// artist.jpg comes before folder.jpg.
	os.WriteFile(filepath.Join(dir, "AC-DC", "artist.png"), []byte("x"), 0o644)
	if got := artistPhotoIn(files, "ac dc"); filepath.Base(got) != "artist.png" {
		t.Errorf("artist first: %q", got)
	}
}

func TestParseM3U(t *testing.T) {
	es := ParseM3U("\uFEFF#EXTM3U\n#EXTINF:215,3 Doors Down - Kryptonite\nC:\\Music\\3 Doors Down\\01 Kryptonite.mp3\n\n" +
		"#EXTINF:-1,Just A Title\nfile:///music/a.flac\n/music/b.flac\n#comment\n")
	if len(es) != 3 {
		t.Fatalf("entries %+v", es)
	}
	if es[0].Artist != "3 Doors Down" || es[0].Title != "Kryptonite" || es[0].Path != `C:\Music\3 Doors Down\01 Kryptonite.mp3` {
		t.Errorf("first %+v", es[0])
	}
	if es[1].Title != "Just A Title" || es[1].Artist != "" || es[1].Path != "/music/a.flac" {
		t.Errorf("second %+v", es[1])
	}
	if es[2].Title != "" || es[2].Path != "/music/b.flac" {
		t.Errorf("third %+v", es[2])
	}
}

func TestPlaylistVisibility(t *testing.T) {
	mine := catalog.Playlist{ID: 1, OwnerID: 5, Scope: catalog.ChannelPersonal}
	theirs := catalog.Playlist{ID: 2, OwnerID: 6, Scope: catalog.ChannelPersonal}
	everyone := catalog.Playlist{ID: 3, OwnerID: 6, Scope: catalog.ChannelShared, ShareWith: "everyone"}
	picked := catalog.Playlist{ID: 4, OwnerID: 6, Scope: catalog.ChannelShared, ShareWith: "picked", Picks: []int64{7}}
	added := catalog.Playlist{ID: 5, OwnerID: 6, Scope: catalog.ChannelShared, ShareWith: "everyone", Member: "added"}
	server := catalog.Playlist{ID: 6, Scope: catalog.ChannelServer}
	hidden := catalog.Playlist{ID: 7, Scope: catalog.ChannelServer, Member: "hidden"}
	all := []catalog.Playlist{mine, theirs, everyone, picked, added, server, hidden}

	page := sortPlaylistsFor(all, 5, false, false)
	if plIDs(page.Playlists) != "1,5,6" || plIDs(page.Offered) != "3" || plIDs(page.Hidden) != "7" {
		t.Errorf("member: %s / %s / %s", plIDs(page.Playlists), plIDs(page.Offered), plIDs(page.Hidden))
	}
	if !page.Playlists[0].Editable || page.Playlists[2].Editable {
		t.Error("editable: own yes, server-wide only for admins")
	}
	guest := sortPlaylistsFor(all, 7, false, true)
	if plIDs(guest.Offered) != "4" {
		t.Errorf("guest offered %s", plIDs(guest.Offered))
	}
	if canSee(forPerson(theirs, 5, false, false), 5, false) {
		t.Error("someone else's personal playlist")
	}
	if p := forPerson(server, 5, true, false); !p.Editable {
		t.Error("admin edits server-wide")
	}
}

func plIDs(ps []catalog.Playlist) string {
	out := ""
	for i, p := range ps {
		if i > 0 {
			out += ","
		}
		out += string(rune('0' + p.ID))
	}
	return out
}
