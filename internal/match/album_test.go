package match

import (
	"context"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/musicbrainz"
)

func TestAlbumBaseName(t *testing.T) {
	for in, want := range map[string]string{
		"Fumbling Towards Ecstasy (Legacy Edition)": "Fumbling Towards Ecstasy",
		"Abbey Road [2019 Remaster]":                "Abbey Road",
		"Rumours (Super Deluxe) [Expanded]":         "Rumours",
		"Purple Rain (Deluxe Expanded Edition)":     "Purple Rain",
		"(What's the Story) Morning Glory?":         "(What's the Story) Morning Glory?",
		"Physical Graffiti (Remastered)":            "Physical Graffiti",
		"The Wall (Part 1)":                         "The Wall (Part 1)",
		"Surfacing":                                 "Surfacing",
		"(Deluxe Edition)":                          "(Deluxe Edition)",
	} {
		if got := AlbumBaseName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

type fakeAlbums struct{ queries []string }

func (f *fakeAlbums) SearchReleaseGroups(_ context.Context, artist, album string) ([]musicbrainz.ReleaseGroup, error) {
	f.queries = append(f.queries, album)
	if album == "Fumbling Towards Ecstasy" {
		return []musicbrainz.ReleaseGroup{{ID: "rg1", Title: "Fumbling Towards Ecstasy", Artist: "Sarah McLachlan", PrimaryType: "Album", Score: 100, FirstReleaseDate: "1993-10-22"}}, nil
	}
	return nil, nil
}
func (f *fakeAlbums) ReleaseGroupGenres(context.Context, string, int) ([]string, error) {
	return nil, nil
}
func (f *fakeAlbums) CoverArtURL(context.Context, string) (string, error) { return "", nil }

// An album named for its edition is found under the album's own title.
func TestAlbumFinderEditionName(t *testing.T) {
	mb := &fakeAlbums{}
	f := AlbumFinder{MB: mb}
	it := LookupItem{Name: "Fumbling Towards Ecstasy (Legacy Edition)", Artist: "Sarah McLachlan", Year: 2003}
	found, ok, err := f.Find(context.Background(), it)
	if err != nil || !ok || found.MBReleaseGroupID != "rg1" || found.Year != 1993 {
		t.Fatalf("found %+v %v %v", found, ok, err)
	}
	if len(mb.queries) != 2 || mb.queries[1] != "Fumbling Towards Ecstasy" {
		t.Errorf("queries %v", mb.queries)
	}
	if c, err := f.Search(context.Background(), it); err != nil || len(c) != 1 {
		t.Errorf("Fix Match search: %v %v", c, err)
	}
	if g, ok, err := f.Get(context.Background(), it, "rg1"); err != nil || !ok || g.MBReleaseGroupID != "rg1" {
		t.Errorf("get: %+v %v %v", g, ok, err)
	}
	// A plain name is searched once.
	mb.queries = nil
	if _, ok, _ := f.Find(context.Background(), LookupItem{Name: "Surfacing", Artist: "Sarah McLachlan"}); ok || len(mb.queries) != 1 {
		t.Errorf("plain: %v %v", ok, mb.queries)
	}
}

func TestBookMain(t *testing.T) {
	for in, want := range map[string]string{
		"The Borrowed World, Book 10 - The Reset Roadhouse":            "The Reset Roadhouse",
		"The Mad Mick, Book 6 - Ultraviolent":                          "Ultraviolent",
		"American Oligarch: The Mad Mick Series, Book 8":               "American Oligarch",
		"Dislocated: Book Ten in The Mad Mick Series":                  "Dislocated",
		"The Death Dealer's Manual: Book Seven in the Mad Mick Series": "The Death Dealer's Manual",
		"The Rotten Belly Society":                                     "The Rotten Belly Society",
		"Spider-Man - Homecoming":                                      "Spider-Man - Homecoming",
	} {
		if got := bookMain(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	if got := searchTitles("The Mad Mick, Book 6 - Ultraviolent"); len(got) != 2 || got[0] != "Ultraviolent" {
		t.Errorf("search titles %q", got)
	}
}
