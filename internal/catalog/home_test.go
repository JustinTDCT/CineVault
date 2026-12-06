package catalog

import (
	"testing"
	"time"
)

func ids(l HomeLayout) []string {
	var out []string
	for _, r := range l.Rows {
		s := r.ID
		if !r.On {
			s += "(off)"
		}
		out = append(out, s)
	}
	return out
}

func eq(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestResolveHomeLayout(t *testing.T) {
	libs := []Library{{ID: 1}, {ID: 2}}
	if got := ids(ResolveHomeLayout(HomeLayout{}, libs)); !eq(got, []string{"spotlight", "continue", "watchlist", "recent", "library:1", "library:2", "libraries"}) {
		t.Errorf("default %v", got)
	}
	saved := HomeLayout{Rows: []HomeRow{
		{ID: "library:2", On: true}, {ID: "recent", On: false}, {ID: "library:9", On: true},
		{ID: "libraries", On: true}, {ID: "continue", On: true}, {ID: "library:2", On: false}, {ID: "bogus", On: true},
	}}
	// Library 9 is gone, the repeat and the unknown row are dropped,
	// spotlight comes back on at the top, libraries 1 and 3 go after
	// the last library row, and the watchlist (saved before it existed)
	// after Continue.
	got := ids(ResolveHomeLayout(saved, append(libs, Library{ID: 3})))
	want := []string{"spotlight", "library:2", "library:1", "library:3", "recent(off)", "libraries", "continue", "watchlist"}
	if !eq(got, want) {
		t.Errorf("resolved %v, want %v", got, want)
	}
}

func TestResolveHomeLayoutNoLibraryRows(t *testing.T) {
	saved := HomeLayout{Rows: []HomeRow{{ID: "continue", On: true}, {ID: "libraries", On: true}, {ID: "recent", On: true}}}
	got := ids(ResolveHomeLayout(saved, []Library{{ID: 4}}))
	want := []string{"spotlight", "continue", "watchlist", "library:4", "libraries", "recent"}
	if !eq(got, want) {
		t.Errorf("resolved %v, want %v", got, want)
	}
}

func TestCheckHomeLayout(t *testing.T) {
	libs := []Library{{ID: 1}}
	if err := CheckHomeLayout(HomeLayout{Rows: []HomeRow{{ID: "continue"}, {ID: "library:1", On: true}}}, libs); err != nil {
		t.Error(err)
	}
	for _, bad := range []HomeLayout{
		{Rows: []HomeRow{{ID: "library:2"}}},
		{Rows: []HomeRow{{ID: "recent"}, {ID: "recent"}}},
		{Rows: []HomeRow{{ID: "nope"}}},
	} {
		if CheckHomeLayout(bad, libs) == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

func TestInProgress(t *testing.T) {
	p := func(pos, dur float64, pages int) *TitleProgress {
		return &TitleProgress{Progress: Progress{PositionSeconds: pos}, DurationSeconds: dur, PageCount: pages}
	}
	cases := []struct {
		t    Title
		want bool
	}{
		{Title{MediaType: "movie", Progress: p(600, 6000, 0)}, true},
		{Title{MediaType: "movie", Progress: p(30, 6000, 0)}, false},   // barely started
		{Title{MediaType: "movie", Progress: p(5900, 6000, 0)}, false}, // credits
		{Title{MediaType: "movie"}, false},
		{Title{MediaType: "music", Progress: p(60, 200, 0)}, false},
		{Title{MediaType: "book", Progress: p(0.4, 0, 0)}, true},
		{Title{MediaType: "comic", Progress: p(3, 0, 20)}, true},
		{Title{MediaType: "comic", Progress: p(19, 0, 20)}, false},
		{Title{MediaType: "comic", Progress: p(0, 0, 20)}, false},
	}
	for i, c := range cases {
		if got := InProgress(c.t); got != c.want {
			t.Errorf("case %d: %v", i, got)
		}
	}
}

func TestSpotlightScore(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	old := now.Add(-60 * 24 * time.Hour)
	plain := SpotlightScore(SpotlightCandidate{ID: 1, Owned: 1, AddedAt: old}, now)
	rich := SpotlightScore(SpotlightCandidate{ID: 1, Owned: 2, Unowned: 1, AddedAt: now, InProgress: true}, now)
	if rich-plain < 7 {
		t.Errorf("plain %v, rich %v", plain, rich)
	}
	if a, b := SpotlightScore(SpotlightCandidate{ID: 7, Owned: 1}, now), SpotlightScore(SpotlightCandidate{ID: 7, Owned: 1}, now.Add(24*time.Hour)); a == b {
		t.Error("the shuffle should change daily")
	}
}
