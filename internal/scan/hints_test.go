package scan

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/mediainfo"
)

func TestNameIDs(t *testing.T) {
	for in, want := range map[string]IDs{
		"Batman Begins (2005) {imdb-tt0372784}":       {IMDb: "tt0372784"},
		"Batman Begins (2005) [imdbid-tt0372784]":     {IMDb: "tt0372784"},
		"Homefront (2013) (imdb:2312718)":             {IMDb: "tt2312718"},
		"Best Movie (1994) [tmdbid-680] [imdbid-1]":   {TMDb: 680},
		"Movie [tmdbid=123456]":                       {TMDb: 123456},
		"Dune (2021) {TMDb-438631}":                   {TMDb: 438631},
		"Series Name (2018) [tvdbid-79168]":           {TVDB: 79168},
		"Doctor Who (2005) {tvdb-78804} {tmdb-57243}": {TMDb: 57243, TVDB: 78804},
		"Alien (1979)":                                {},
		"Movie {edition-Director's Cut}":              {},
		"1917 (2019) [1080p] [tmdb release]":          {},
	} {
		if got := NameIDs(in); got != want {
			t.Errorf("NameIDs(%q) = %+v, want %+v", in, got, want)
		}
	}
	if got := strings.TrimSpace(stripNameIDs("Homefront (2013) (imdb:tt2312718)")); got != "Homefront (2013)" {
		t.Errorf("strip: %q", got)
	}
}

func TestParseNameIDs(t *testing.T) {
	p := ParseName("/m/Batman Begins (2005) [imdbid-tt0372784]/Batman Begins (2005) (imdb:tt0372784).mkv", nil, "theatrical")
	if p.Title != "Batman Begins" || p.Year != 2005 || p.IMDbID != "tt0372784" {
		t.Errorf("movie: %+v", p)
	}
	p = ParseName("/m/Dune (2021) [tmdbid-438631].mkv", nil, "theatrical")
	if p.Title != "Dune" || p.TMDbID != 438631 {
		t.Errorf("tmdbid: %+v", p)
	}
	e, ok := ParseEpisode("/tv", "/tv/Doctor Who (2005) [tvdbid-78804]/Season 01/Doctor Who - S01E01 - Rose.mkv")
	if !ok || e.Show.Title != "Doctor Who" || e.Show.TVDBID != 78804 || e.Show.Year != 2005 {
		t.Errorf("episode: %+v", e)
	}
}

func TestHintFiles(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) string {
		t.Helper()
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	h := &hintFiles{}

	// A Kodi movie .nfo with uniqueids.
	movie := write("Heat (1995)/Heat.mkv", "x")
	write("Heat (1995)/Heat.nfo", `<?xml version="1.0"?><movie><title>Heat</title>
		<uniqueid type="imdb" default="true">tt0113277</uniqueid><uniqueid type="tmdb">949</uniqueid></movie>`)
	if ids := h.PathIDs(root, movie, false); ids.TMDb != 949 || ids.IMDb != "tt0113277" || ids.Title != "" {
		t.Errorf("movie nfo: %+v", ids)
	}

	// movie.nfo that's only a link.
	link := write("Alien (1979)/Alien.mkv", "x")
	write("Alien (1979)/movie.nfo", "https://www.imdb.com/title/tt0078748/\n")
	if ids := h.PathIDs(root, link, false); ids.IMDb != "tt0078748" {
		t.Errorf("link nfo: %+v", ids)
	}

	// A show: tvshow.nfo above the season folder; the episode's own .nfo
	// names the episode and is ignored.
	ep := write("Firefly/Season 01/Firefly - S01E01.mkv", "x")
	write("Firefly/Season 01/Firefly - S01E01.nfo", `<episodedetails><uniqueid type="tmdb">999</uniqueid></episodedetails>`)
	write("Firefly/tvshow.nfo", `<tvshow><title>Firefly</title><id>78874</id><tmdbid>1437</tmdbid></tvshow>`)
	if ids := h.PathIDs(root, ep, true); ids.TMDb != 1437 || ids.TVDB != 78874 {
		t.Errorf("tvshow nfo: %+v", ids)
	}

	// .plexmatch wins over .nfo and sets the title; the folder name's ID
	// wins over both.
	pm := write("Cool Show S2/Season 02/S02E01.mkv", "x")
	write("Cool Show S2/.plexmatch", "title: Cool Show\nyear: 2019\ntmdbid: 555\n# comment\nguid: tvdb://777\n")
	write("Cool Show S2/tvshow.nfo", `<tvshow><tmdbid>111</tmdbid></tvshow>`)
	if ids := h.PathIDs(root, pm, true); ids.TMDb != 555 || ids.TVDB != 777 || ids.Title != "Cool Show" || ids.Year != 2019 {
		t.Errorf("plexmatch: %+v", ids)
	}
	named := write("Named (2020) {tmdb-42}/Named.mkv", "x")
	write("Named (2020) {tmdb-42}/.plexmatch", "tmdbid: 43\n")
	if ids := h.PathIDs(root, named, false); ids.TMDb != 42 {
		t.Errorf("name over plexmatch: %+v", ids)
	}

	// Nothing above the library root is read.
	outside := filepath.Join(filepath.Dir(root), ".plexmatch")
	_ = outside
	if ids := h.PathIDs(root, write("Plain.mkv", "x"), false); ids.Any() {
		t.Errorf("plain: %+v", ids)
	}

	// withIDs: .plexmatch title replaces the names'.
	p := withIDs(ParsedName{Title: "Cool Show S2"}, IDs{Title: "Cool Show", Year: 2019, TMDb: 555})
	if p.Title != "Cool Show" || p.Year != 2019 || p.TMDbID != 555 || p.SortName == "" {
		t.Errorf("withIDs: %+v", p)
	}
}

func TestFileIDs(t *testing.T) {
	if mbid(" 6B9A9E04-ABD7-4666-86BA-BB220EF4C3B2/x") != "6b9a9e04-abd7-4666-86ba-bb220ef4c3b2" || mbid("nope") != "" {
		t.Error("mbid")
	}
	if v, i := ComicVineIDs("https://comicvine.gamespot.com/saga-1/4000-314512/", ""); v != 0 || i != 314512 {
		t.Errorf("issue web: %d %d", v, i)
	}
	if v, i := ComicVineIDs("https://comicvine.gamespot.com/saga/4050-43750/", ""); v != 43750 || i != 0 {
		t.Errorf("volume web: %d %d", v, i)
	}
	if _, i := ComicVineIDs("", "Tagged with ComicTagger 1.5 using info from Comic Vine on 2024-01-01. [Issue ID 314512]"); i != 314512 {
		t.Errorf("notes: %d", i)
	}
	if _, i := ComicVineIDs("", "[CVDB314512]"); i != 314512 {
		t.Errorf("cvdb: %d", i)
	}
	ids := parseOPF(strings.NewReader(`<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:opf="http://www.idpf.org/2007/opf">
		<dc:identifier opf:scheme="ISBN">9781234567897</dc:identifier><dc:identifier opf:scheme="ASIN">b000000000</dc:identifier></metadata></package>`))
	if ids.ASIN != "B000000000" || ids.ISBN != "9781234567897" {
		t.Errorf("opf: %+v", ids)
	}
	tr, ok := ParseTrack("/m", "/m/Sarah McLachlan/Surfacing/01 Building a Mystery.flac", mediainfo.Info{Tags: map[string]string{
		"album": "Surfacing", "artist": "Sarah McLachlan", "title": "Building a Mystery",
		"musicbrainz_releasegroupid": "6b9a9e04-abd7-4666-86ba-bb220ef4c3b2"}}, nil, "original")
	if !ok || tr.MBReleaseGroup != "6b9a9e04-abd7-4666-86ba-bb220ef4c3b2" {
		t.Errorf("track: %+v", tr)
	}
}
