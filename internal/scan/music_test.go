package scan

import (
	"testing"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/mediainfo"
)

var musicTypes = []catalog.EditionType{
	{ID: "original", DisplayName: "Original", IsDefault: true},
	{ID: "deluxe", DisplayName: "Deluxe/Expanded", Aliases: []string{"deluxe", "deluxe edition", "expanded edition"}},
	{ID: "remaster", DisplayName: "Remaster", Aliases: []string{"remaster", "remastered"}},
	{ID: "extended_mix", DisplayName: "Extended/Remix", Aliases: []string{"extended mix", "remix", "remixed"}},
}

func tags(kv ...string) mediainfo.Info {
	i := mediainfo.Info{Tags: map[string]string{}}
	for n := 0; n < len(kv); n += 2 {
		i.Tags[kv[n]] = kv[n+1]
	}
	return i
}

func TestParseTrack(t *testing.T) {
	root := "/home/jdube/music"
	cases := []struct {
		name                   string
		path                   string
		info                   mediainfo.Info
		album, artist, edition string
		year, disc, num        int
		song, trackArtist      string
	}{
		{"test server file, no tags", root + "/3 Doors Down/Away From the Sun (2002)/3 Doors Down - 08 - Dangerous Game [CD].flac", tags(),
			"Away From the Sun", "3 Doors Down", "original", 2002, 1, 8, "Dangerous Game", ""},
		{"tags win", root + "/3 Doors Down/Away From the Sun (2002)/x.flac",
			tags("album", "Away From the Sun", "album_artist", "3 Doors Down", "artist", "3 Doors Down", "title", "When I'm Gone", "track", "1/12", "date", "2002-11-12"),
			"Away From the Sun", "3 Doors Down", "original", 2002, 1, 1, "When I'm Gone", ""},
		{"brackets in the song stay", root + "/3 Doors Down/Time of My Life (2011)/3 Doors Down - 13 - When You’re Young (acoustic) [CD].flac", tags(),
			"Time of My Life", "3 Doors Down", "original", 2011, 1, 13, "When You’re Young (acoustic)", ""},
		{"deluxe edition album", root + "/Adele/25 (Deluxe Edition) (2015)/01 Hello.flac", tags(),
			"25", "Adele", "deluxe", 2015, 1, 1, "Hello", ""},
		{"disc folders", root + "/Pink Floyd/The Wall (1979)/CD2/01 - Hey You.mp3", tags(),
			"The Wall", "Pink Floyd", "original", 1979, 2, 1, "Hey You", ""},
		{"Picard vinyl disc folder", root + `/Rush/Vapor Trails (2002)/12" Vinyl 01/03 Secret Touch.flac`, tags(),
			"Vapor Trails", "Rush", "original", 2002, 1, 3, "Secret Touch", ""},
		{"Picard digital media disc folder", root + "/Rush/Vapor Trails (2002)/Digital Media 02/01 x.flac", tags("title", "Earthshine"),
			"Vapor Trails", "Rush", "original", 2002, 2, 1, "Earthshine", ""},
		{"bare Remixed in folder and tag", root + "/Rush/Vapor Trails Remixed (2013)/12 Vinyl 01/01 x.flac",
			tags("album", "Vapor Trails Remixed", "album_artist", "Rush", "title", "One Little Victory", "date", "2013"),
			"Vapor Trails", "Rush", "extended_mix", 2013, 1, 1, "One Little Victory", ""},
		{"box set disc: the box's folder says nothing about the album", root + "/Rush/The Studio Albums 1989–2007 (2013)/Digital Media 04/x.flac",
			tags("album", "Test for Echo", "album_artist", "Rush", "title", "Half the World", "track", "3", "disc", "4", "date", "2013", "originaldate", "1996-09-10"),
			"Test for Echo", "Rush", "original", 1996, 4, 3, "Half the World", ""},
		{"artist - album folder still counts", root + "/Rush/Rush - Test for Echo (1996)/x.flac",
			tags("album", "Test for Echo", "title", "Driven", "track", "2", "date", "1997"),
			"Test for Echo", "Rush", "original", 1996, 1, 2, "Driven", ""},
		{"disc-track file names", root + "/Pink Floyd/The Wall/2-03 Nobody Home.mp3", tags(),
			"The Wall", "Pink Floyd", "original", 0, 2, 3, "Nobody Home", ""},
		{"folder edition wins over a plain album tag", root + "/3 Doors Down/Time of My Life (Deluxe Edition) (2011)/x.flac",
			tags("album", "Time of My Life", "title", "Believer", "track", "12", "date", "2011"),
			"Time of My Life", "3 Doors Down", "deluxe", 2011, 1, 12, "Believer", ""},
		{"compilation keeps track artists", root + "/Various Artists/Now 1 (1983)/05 x.mp3",
			tags("album_artist", "Various Artists", "artist", "Duran Duran", "title", "Is There Something I Should Know"),
			"Now 1", "Various Artists", "original", 1983, 1, 5, "Is There Something I Should Know", "Duran Duran"},
	}
	for _, c := range cases {
		p, ok := ParseTrack(root, c.path, c.info, musicTypes, "original")
		got := []any{p.Album.Title, p.Album.Artist, p.Album.EditionTypeID, p.Album.Year, p.Disc, p.Number, p.Name, p.Artist}
		want := []any{c.album, c.artist, c.edition, c.year, c.disc, c.num, c.song, c.trackArtist}
		for i := range got {
			if got[i] != want[i] || !ok {
				t.Errorf("%s:\n got %v\nwant %v", c.name, got, want)
				break
			}
		}
	}
	p, _ := ParseTrack(root, root+"/3 Doors Down/Away From the Sun (2002)/3 Doors Down - 08 - Dangerous Game [CD].flac", tags(), musicTypes, "original")
	if p.Album.SortName != "3 doors down 2002 away from the sun" {
		t.Errorf("sort name = %q", p.Album.SortName)
	}
}
