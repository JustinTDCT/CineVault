package match

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/audible"
	"github.com/JustinTDCT/CineVault/internal/comicvine"
	"github.com/JustinTDCT/CineVault/internal/googlebooks"
	"github.com/JustinTDCT/CineVault/internal/openlibrary"
)

type fakeOL struct {
	works map[string][]openlibrary.Work // by title or "isbn:…"
	calls []string
	err   error
}

func (f *fakeOL) Search(_ context.Context, title, _ string) ([]openlibrary.Work, error) {
	f.calls = append(f.calls, title)
	return f.works[title], f.err
}
func (f *fakeOL) SearchISBN(_ context.Context, isbn string) ([]openlibrary.Work, error) {
	f.calls = append(f.calls, "isbn:"+isbn)
	return f.works["isbn:"+isbn], f.err
}
func (f *fakeOL) WorkDetails(context.Context, string) (openlibrary.Details, error) {
	return openlibrary.Details{Description: "From Open Library"}, nil
}

type fakeGB struct {
	vols  map[string][]googlebooks.Volume
	calls []string
}

func (f *fakeGB) Search(_ context.Context, title, _ string) ([]googlebooks.Volume, error) {
	f.calls = append(f.calls, title)
	return f.vols[title], nil
}
func (f *fakeGB) ByISBN(_ context.Context, isbn string) ([]googlebooks.Volume, error) {
	f.calls = append(f.calls, "isbn:"+isbn)
	return f.vols["isbn:"+isbn], nil
}
func (f *fakeGB) Volume(_ context.Context, id string) (googlebooks.Volume, bool, error) {
	for _, vs := range f.vols {
		for _, v := range vs {
			if v.ID == id {
				return v, true, nil
			}
		}
	}
	return googlebooks.Volume{}, false, nil
}

type fakeAudible struct{ calls int }

func (f *fakeAudible) Product(_ context.Context, asin string) (audible.Product, bool, error) {
	f.calls++
	if asin != "B08G9PRS1K" {
		return audible.Product{}, false, nil
	}
	return audible.Product{ASIN: asin, Title: "Blood and Banjos", Authors: []string{"Franklin Horton"}, Narrators: []string{"Kevin Pierce"},
		Released: "2020-09-01", Series: []audible.Series{{Title: "The Borrowed World", Sequence: "8"}}}, true, nil
}

func audiobookTiers(on bool) (Tiered, *fakeOL, *fakeGB, *fakeAudible) {
	ol := &fakeOL{works: map[string][]openlibrary.Work{
		"Oracle": {{ID: "OL1W", Title: "Oracle", Authors: []string{"Franklin Horton"}}},
	}}
	gb := &fakeGB{vols: map[string][]googlebooks.Volume{
		"Willie": {{ID: "gb1", Title: "Willie", Subtitle: "Defeated Creek Series, Book One", Authors: []string{"Franklin Horton"}, Published: "2021",
			Description: "<p>A <b>story</b>.</p>"}},
		"isbn:9781234567897": {{ID: "gb2", Title: "Dislocated", Authors: []string{"Franklin Horton"}}},
	}}
	au := &fakeAudible{}
	return Tiered{Tiers: []Finder{
		AudibleFinder{A: au, On: func() bool { return on }},
		BookFinder{OL: ol},
		GoogleBooksFinder{GB: gb},
	}}, ol, gb, au
}

func TestTieredAudiobooks(t *testing.T) {
	ctx := context.Background()
	tiers, ol, gb, au := audiobookTiers(true)
	if s := tiers.Source(); s != "Audible, Open Library or Google Books" {
		t.Errorf("source %q", s)
	}

	// An ASIN goes to Audible first; nothing else is asked.
	f, ok, err := tiers.Find(ctx, LookupItem{Name: "Blood And Banjos", Artist: "Franklin Horton", ASIN: "B08G9PRS1K"})
	if err != nil || !ok || f.Source != "Audible" || f.ASIN != "B08G9PRS1K" || f.Series != "The Borrowed World" || f.SeriesIndex != 8 || f.Narrator != "Kevin Pierce" {
		t.Fatalf("audible: %+v %v %v", f, ok, err)
	}
	if len(ol.calls)+len(gb.calls) != 0 {
		t.Errorf("searched after an ASIN match: %v %v", ol.calls, gb.calls)
	}

	// Open Library has it (without "The").
	f, ok, _ = tiers.Find(ctx, LookupItem{Name: "The Oracle: The Way of Dan Series, Book Four", Artist: "Franklin Horton"})
	if !ok || f.Source != "Open Library" || f.OLWorkID != "OL1W" {
		t.Errorf("open library: %+v %v", f, ok)
	}

	// Only Google Books has it.
	ol.calls = nil
	f, ok, _ = tiers.Find(ctx, LookupItem{Name: "Willie: Defeated Creek Series, Book One", Artist: "Franklin Horton"})
	if !ok || f.Source != "Google Books" || f.GoogleBooksID != "gb1" || f.OLWorkID != "" || f.Overview != "A story." || f.Year != 2021 {
		t.Errorf("google: %+v %v", f, ok)
	}
	if len(ol.calls) == 0 {
		t.Error("Open Library wasn't asked first")
	}

	// Nobody has it.
	if _, ok, err := tiers.Find(ctx, LookupItem{Name: "The Rotten Belly Society", Artist: "Franklin Horton"}); ok || err != nil {
		t.Errorf("nobody: %v %v", ok, err)
	}

	// Without an author only an exact ID can match.
	gb.calls, ol.calls = nil, nil
	if _, ok, _ := tiers.Find(ctx, LookupItem{Name: "Willie"}); ok || len(gb.calls)+len(ol.calls) != 0 {
		t.Errorf("no author: %v %v %v", ok, ol.calls, gb.calls)
	}
	if f, ok, _ := tiers.Find(ctx, LookupItem{Name: "whatever", ISBN: "9781234567897"}); !ok || f.GoogleBooksID != "gb2" {
		t.Errorf("isbn without author: %+v %v", f, ok)
	}

	// Fix Match lists every source and applies from the right one.
	cs, err := tiers.Search(ctx, LookupItem{Name: "Willie", Artist: "Franklin Horton", ASIN: "B08G9PRS1K"})
	if err != nil || len(cs) != 2 || cs[0].ID != "0:B08G9PRS1K" || cs[1].ID != "2:gb1" || cs[1].Subtitle != "Franklin Horton · Google Books" {
		t.Fatalf("search %+v %v", cs, err)
	}
	if f, ok, err := tiers.Get(ctx, LookupItem{}, "2:gb1"); !ok || err != nil || f.Source != "Google Books" {
		t.Errorf("get %+v %v %v", f, ok, err)
	}
	for _, bad := range []string{"gb1", "9:x", "x:y"} {
		if _, ok, _ := tiers.Get(ctx, LookupItem{}, bad); ok {
			t.Errorf("get %q", bad)
		}
	}

	// A source that fails stops the lookup, to be tried again later,
	// rather than falling through to a lesser match.
	ol.err = errors.New("Open Library: timeout")
	if _, _, err := tiers.Find(ctx, LookupItem{Name: "Willie", Artist: "Franklin Horton"}); err == nil {
		t.Error("error swallowed")
	}

	// Audible turned off: not asked, not named.
	off, _, _, au2 := audiobookTiers(false)
	if s := off.Source(); s != "Open Library or Google Books" {
		t.Errorf("source off %q", s)
	}
	if _, ok, _ := off.Find(ctx, LookupItem{Name: "Blood And Banjos", Artist: "Franklin Horton", ASIN: "B08G9PRS1K"}); ok || au2.calls != 0 {
		t.Errorf("audible off: %v %d", ok, au2.calls)
	}
	if _, ok, _ := off.Get(ctx, LookupItem{}, "0:B08G9PRS1K"); ok {
		t.Error("get from Audible while off")
	}
	_ = au
}

func TestBookISBN(t *testing.T) {
	ol := &fakeOL{works: map[string][]openlibrary.Work{"isbn:9780441013593": {{ID: "OL893415W", Title: "Dune", Authors: []string{"Frank Herbert"}}}}}
	f, ok, err := BookFinder{OL: ol}.Find(context.Background(), LookupItem{Name: "Dune (Deluxe)", Artist: "Unknown author", ISBN: "9780441013593"})
	if err != nil || !ok || f.OLWorkID != "OL893415W" || len(ol.calls) != 1 {
		t.Errorf("%+v %v %v %v", f, ok, err, ol.calls)
	}
}

func TestKeepCasing(t *testing.T) {
	for _, c := range [][3]string{
		{"RESURGENT", "Resurgent", "Resurgent"},
		{"RESURGENT", "Something Else", "RESURGENT"},
		{"Resurgent", "RESURGENT", "Resurgent"},
		{"IT", "It", "It"},
		{"1984", "1984", "1984"},
		{"", "x", ""},
	} {
		if got := keepCasing(c[0], c[1]); got != c[2] {
			t.Errorf("keepCasing(%q, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

type fakeCV struct{ calls []string }

func (f *fakeCV) SearchVolumes(_ context.Context, name string) ([]comicvine.Volume, error) {
	f.calls = append(f.calls, "search:"+name)
	return []comicvine.Volume{{ID: 7, Name: "The Walking Dead", StartYear: 2003}}, nil
}
func (f *fakeCV) Volume(_ context.Context, id int) (comicvine.Volume, bool, error) {
	f.calls = append(f.calls, fmt.Sprintf("volume:%d", id))
	return comicvine.Volume{ID: id, Name: "Saga", StartYear: 2012}, id == 43750, nil
}
func (f *fakeCV) VolumeOfIssue(_ context.Context, id int) (int, error) {
	f.calls = append(f.calls, fmt.Sprintf("issue:%d", id))
	return 43750, nil
}

func TestComicFinderIDs(t *testing.T) {
	cv := &fakeCV{}
	f := ComicFinder{CV: cv}
	found, ok, err := f.Find(context.Background(), LookupItem{Name: "Saga", CVIssue: 314512})
	if err != nil || !ok || found.ComicVineID != 43750 || len(cv.calls) != 2 || cv.calls[0] != "issue:314512" {
		t.Fatalf("issue id: %+v %v %v %v", found, ok, err, cv.calls)
	}
	cv.calls = nil
	if found, ok, _ := f.Find(context.Background(), LookupItem{Name: "Saga", CVVolume: 43750}); !ok || found.ComicVineID != 43750 || len(cv.calls) != 1 {
		t.Errorf("volume id: %+v %v %v", found, ok, cv.calls)
	}
	// Close series name: review.
	_, ok, err = f.Find(context.Background(), LookupItem{Name: "The Walking Deed"})
	var r *ReviewError
	if ok || !errors.As(err, &r) || r.Candidate != "The Walking Dead (2003)" {
		t.Errorf("review: %v %v", ok, err)
	}
}
