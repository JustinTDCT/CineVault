package match

import (
	"context"
	"errors"
	"testing"
)

// fixStore records what Fix Match saved.
type fixStore struct {
	fakeStore
	mv      map[int64]MusicVideoMatch
	lookups map[int64]Found
}

func (f *fixStore) FixTitle(context.Context, int64) (FixTitle, error) { return FixTitle{}, ErrNoTitle }
func (f *fixStore) SaveMusicVideoMatch(_ context.Context, id int64, m MusicVideoMatch) error {
	f.mv[id] = m
	return nil
}
func (f *fixStore) SaveLookup(_ context.Context, id int64, found Found) error {
	f.lookups[id] = found
	return nil
}

func newFixer() (Fixer, *fixStore, *fakeSource) {
	st := &fixStore{fakeStore: fakeStore{matched: map[int64]int{}, failures: map[int64]string{}},
		mv: map[int64]MusicVideoMatch{}, lookups: map[int64]Found{}}
	src := &fakeSource{}
	return Fixer{Store: st, TMDb: src, MusicVideos: fakeMB{}, Finders: map[string]Finder{"music": fakeFinder{needsArtist: true}}}, st, src
}

func TestFixSearch(t *testing.T) {
	f, _, src := newFixer()
	ctx := context.Background()

	// A year with no results widens to every year; the present match is marked.
	cs, err := f.Search(ctx, FixTitle{ID: 1, MediaType: "movie", MatchID: "78"}, "Blade Runner", "", 1981)
	if err != nil || len(cs) != 1 || cs[0].ID != "78" || cs[0].Year != 1982 || !cs[0].Current {
		t.Fatalf("movie search: %+v %v", cs, err)
	}
	if len(src.searches) != 2 {
		t.Errorf("searches: %v", src.searches)
	}
	if cs, _ := f.Search(ctx, FixTitle{MediaType: "tv"}, "3 Body Problem", "", 0); len(cs) != 1 || cs[0].ID != "108545" || cs[0].Current {
		t.Errorf("tv search: %+v", cs)
	}
	if cs, _ := f.Search(ctx, FixTitle{MediaType: "movie"}, "  ", "", 0); cs == nil || len(cs) != 0 {
		t.Errorf("empty name: %+v", cs)
	}

	cs, err = f.Search(ctx, FixTitle{MediaType: "musicvideo"}, "Take On Me", "a-ha", 0)
	if err != nil || len(cs) != 1 || cs[0].Subtitle != "a-ha · Hunting High and Low" || cs[0].Year != 1985 {
		t.Errorf("music video search: %+v %v", cs, err)
	}

	// A year puts that year's results first.
	cs, _ = f.Search(ctx, FixTitle{MediaType: "music", MatchID: "a"}, "The Bridge", "Ace of Base", 2005)
	if len(cs) != 2 || cs[0].ID != "b" || cs[1].ID != "a" || !cs[1].Current || cs[0].Current {
		t.Errorf("album search: %+v", cs)
	}
	if _, err := f.Search(ctx, FixTitle{MediaType: "comic"}, "Aliens", "", 0); !errors.Is(err, ErrNoSource) {
		t.Errorf("comic with no Comic Vine: %v", err)
	}
	if got := f.Source("comic") + "|" + f.Source("music") + "|" + f.Source("movie"); got != "|Fake|TMDb" {
		t.Errorf("sources: %s", got)
	}
}

func TestFixApply(t *testing.T) {
	f, st, src := newFixer()
	ctx := context.Background()

	if err := f.Apply(ctx, FixTitle{ID: 1, MediaType: "movie"}, "Aliens", "", 1986, "679"); err != nil || st.matched[1] != 679 {
		t.Fatalf("movie: %v %v", err, st.matched)
	}
	if err := f.Apply(ctx, FixTitle{ID: 1, MediaType: "movie"}, "x", "", 0, "404"); !errors.Is(err, ErrGone) {
		t.Errorf("gone movie: %v", err)
	}
	if err := f.Apply(ctx, FixTitle{ID: 1, MediaType: "movie"}, "x", "", 0, "abc"); !errors.Is(err, ErrGone) {
		t.Errorf("bad id: %v", err)
	}
	if err := f.Apply(ctx, FixTitle{ID: 1, MediaType: "movie", Locked: true}, "Aliens", "", 0, "679"); !errors.Is(err, ErrLocked) {
		t.Errorf("locked: %v", err)
	}

	// A show brings its seasons; a season TMDb fails on doesn't fail the match.
	src.searches = nil
	if err := f.Apply(ctx, FixTitle{ID: 2, MediaType: "tv"}, "3 Body Problem", "", 0, "108545"); err != nil || st.matched[2] != 108545 {
		t.Fatalf("tv: %v %v", err, st.matched)
	}
	if len(st.seasons[2]) != 1 || st.seasons[2][0] != 1 {
		t.Errorf("seasons: %v (%v)", st.seasons, src.searches)
	}

	if err := f.Apply(ctx, FixTitle{ID: 3, MediaType: "musicvideo"}, "Take On Me", "a-ha", 0, "4a1b6c7e-2d3f-4e5a-9b8c-7d6e5f4a3b2c"); err != nil ||
		st.mv[3].Album != "Hunting High and Low" {
		t.Errorf("music video: %v %+v", err, st.mv)
	}
	if err := f.Apply(ctx, FixTitle{ID: 3, MediaType: "musicvideo"}, "Take On Me", "a-ha", 0, "other"); !errors.Is(err, ErrGone) {
		t.Errorf("gone recording: %v", err)
	}

	if err := f.Apply(ctx, FixTitle{ID: 4, MediaType: "music"}, "The Bridge", "Ace of Base", 0, "b"); err != nil || st.lookups[4].Name != "The Bridge (Deluxe)" {
		t.Errorf("album: %v %+v", err, st.lookups)
	}
	if err := f.Apply(ctx, FixTitle{ID: 4, MediaType: "music"}, "Broken", "Ace of Base", 0, "b"); err == nil || errors.Is(err, ErrGone) {
		t.Errorf("source error: %v", err)
	}
}

func TestFixRefresh(t *testing.T) {
	f, st, _ := newFixer()
	ctx := context.Background()

	res, err := f.Refresh(ctx, FixTitle{ID: 1, MediaType: "movie", Name: "Alien", Year: 1979})
	if err != nil || res.Matched != 1 || st.matched[1] != 348 {
		t.Fatalf("movie: %+v %v %v", res, err, st.matched)
	}
	// Nothing found: the title keeps its match and no failure is recorded.
	res, err = f.Refresh(ctx, FixTitle{ID: 5, MediaType: "movie", Name: "Nothing Like It"})
	if err != nil || res.NotFound != 1 || len(st.failures) != 0 || len(res.Messages) != 1 {
		t.Errorf("not found: %+v %v %v", res, err, st.failures)
	}
	if res, _ := f.Refresh(ctx, FixTitle{ID: 6, MediaType: "musicvideo", Name: "Take On Me"}); res.NotFound != 1 {
		t.Errorf("music video without an artist: %+v", res)
	}
	if res, err := f.Refresh(ctx, FixTitle{ID: 6, MediaType: "musicvideo", Name: "Take On Me", Artist: "a-ha"}); err != nil || res.Matched != 1 {
		t.Errorf("music video: %+v %v", res, err)
	}
	if res, err := f.Refresh(ctx, FixTitle{ID: 7, MediaType: "music", Name: "Found", Artist: "Ace of Base"}); err != nil || res.Matched != 1 || st.lookups[7].Name != "Found!" {
		t.Errorf("album: %+v %v", res, err)
	}
	if _, err := f.Refresh(ctx, FixTitle{ID: 7, MediaType: "music", Name: "Found", Locked: true}); !errors.Is(err, ErrLocked) {
		t.Errorf("locked: %v", err)
	}
}
