package match

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/musicbrainz"
	"github.com/JustinTDCT/CineVault/internal/openlibrary"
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
	if album == "Fumbling Towards Ecstasy" || album == "Fumbling Toward Ecstasy" {
		return []musicbrainz.ReleaseGroup{{ID: "rg1", Title: "Fumbling Towards Ecstasy", Artist: "Sarah McLachlan", PrimaryType: "Album", Score: 100, FirstReleaseDate: "1993-10-22"}}, nil
	}
	return nil, nil
}
func (f *fakeAlbums) ReleaseGroup(_ context.Context, id string) (musicbrainz.ReleaseGroup, bool, error) {
	f.queries = append(f.queries, "id:"+id)
	if id == "11111111-2222-3333-4444-555555555555" {
		return musicbrainz.ReleaseGroup{ID: id, Title: "Surfacing", Artist: "Sarah McLachlan", FirstReleaseDate: "1997-07-15"}, true, nil
	}
	return musicbrainz.ReleaseGroup{}, false, nil
}
func (f *fakeAlbums) ReleaseGroupOfRelease(_ context.Context, id string) (musicbrainz.ReleaseGroup, bool, error) {
	f.queries = append(f.queries, "release:"+id)
	return f.ReleaseGroup(context.Background(), "11111111-2222-3333-4444-555555555555")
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

// Open Library files "The Oracle" as "Oracle": search without the article too.
func TestSearchTitlesWithoutArticle(t *testing.T) {
	for in, want := range map[string][]string{
		"The Oracle: The Way of Dan Series, Book Four":      {"The Oracle", "Oracle", "The Oracle: The Way of Dan Series, Book Four"},
		"The Mad Mick, Book 6 - Ultraviolent":               {"Ultraviolent", "The Mad Mick, Book 6 - Ultraviolent"},
		"The Borrowed World, Book 10 - The Reset Roadhouse": {"The Reset Roadhouse", "Reset Roadhouse", "The Borrowed World, Book 10 - The Reset Roadhouse"},
		"Dune":    {"Dune"},
		"A Thing": {"A Thing", "Thing"},
		"Athena":  {"Athena"},
	} {
		got := searchTitles(in)
		if len(got) != len(want) {
			t.Errorf("%q: %q, want %q", in, got, want)
			continue
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("%q: %q, want %q", in, got, want)
			}
		}
	}
	if _, ok := PickWork(LookupItem{Name: "The Path of Water: The Way of Dan Series, Book 2", Artist: "Franklin Horton"},
		[]openlibrary.Work{{ID: "OL1W", Title: "Path of Water", Authors: []string{"Franklin Horton"}}}); !ok {
		t.Error("Path of Water not picked")
	}
}

// Picard's tags name the album: no search, no artist needed.
func TestAlbumFinderTagIDs(t *testing.T) {
	mb := &fakeAlbums{}
	f := AlbumFinder{MB: mb}
	found, ok, err := f.Find(context.Background(), LookupItem{Name: "whatever", MBReleaseGroup: "11111111-2222-3333-4444-555555555555"})
	if err != nil || !ok || found.MBReleaseGroupID != "11111111-2222-3333-4444-555555555555" || found.Year != 1997 || len(mb.queries) != 1 {
		t.Fatalf("group id: %+v %v %v %v", found, ok, err, mb.queries)
	}
	mb.queries = nil
	if found, ok, _ := f.Find(context.Background(), LookupItem{Name: "x", MBRelease: "aaaaaaaa-2222-3333-4444-555555555555"}); !ok || found.Name != "Surfacing" {
		t.Errorf("release id: %+v %v", found, ok)
	}
	// A close title is held for review.
	mb.queries = nil
	_, ok, err = f.Find(context.Background(), LookupItem{Name: "Fumbling Toward Ecstasy", Artist: "Sarah McLachlan"})
	var r *ReviewError
	if ok || !errors.As(err, &r) || !strings.Contains(r.Candidate, "Fumbling Towards Ecstasy") {
		t.Errorf("review: %v %v", ok, err)
	}
}
