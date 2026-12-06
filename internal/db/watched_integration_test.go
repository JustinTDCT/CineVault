package db

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/match"
	"github.com/JustinTDCT/CineVault/internal/scan"
)

// Task 3: watched marks (by hand, and at 95%), the watchlist, Remove from
// Continue and play history, each person's own.
func TestIntegrationWatchedAndWatchlist(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, n := range []string{"Alien (1979).mkv", "Heat (1995).mkv"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	lib, err := d.CreateLibrary(ctx, catalog.Library{Name: "Movies", MediaType: "movie", Paths: []string{dir}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (scan.Scanner{Store: d, Prober: stubProber{}}).Scan(ctx, lib); err != nil {
		t.Fatal(err)
	}
	titles, err := d.LibraryTitles(ctx, lib.ID)
	if err != nil || len(titles) != 2 {
		t.Fatalf("titles %v %v", titles, err)
	}
	alien, heat := titles[0], titles[1]
	av := alien.Editions[0].Versions[0].ID // 7020.4 s long (stubProber)

	owner, err := d.CreateUser(ctx, catalog.NewUser{Kind: catalog.UserOwner, Name: "Justin", Email: "j@example.com", PasswordHash: "pw", PINHash: "p"})
	if err != nil {
		t.Fatal(err)
	}
	kid, err := d.CreateUser(ctx, catalog.NewUser{Kind: catalog.UserChild, Name: "Mia", ParentID: &owner.ID})
	if err != nil {
		t.Fatal(err)
	}
	me, other := catalog.WithPerson(ctx, owner.ID), catalog.WithPerson(ctx, kid.ID)
	all := catalog.TitleFilter{}
	read := func(c context.Context, id int64) catalog.Title {
		t.Helper()
		x, err := d.Title(c, id)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}

	// The watchlist: mine alone, newest first.
	for _, id := range []int64{heat.ID, alien.ID} {
		if err := d.SetOnWatchlist(me, id, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.SetOnWatchlist(me, alien.ID, true); err != nil {
		t.Fatal("adding twice:", err)
	}
	if err := d.SetOnWatchlist(me, 999999, true); err != catalog.ErrNotFound {
		t.Errorf("unknown title: %v", err)
	}
	list, err := d.WatchlistTitles(me, 10, all)
	if err != nil || len(list) != 2 || list[0].ID != alien.ID || !list[0].OnWatchlist {
		t.Fatalf("watchlist %+v %v", list, err)
	}
	if l, _ := d.WatchlistTitles(other, 10, all); len(l) != 0 {
		t.Error("someone else sees my watchlist")
	}

	// Playing to 90%: in Continue, not watched. Remove from Continue keeps
	// the place; playing again brings it back.
	if _, err := d.SaveProgress(me, alien.ID, catalog.Progress{VersionID: av, PositionSeconds: 6300}); err != nil {
		t.Fatal(err)
	}
	if x := read(me, alien.ID); x.Watched || !catalog.InProgress(x) {
		t.Errorf("at 90%%: watched=%v in progress=%v", x.Watched, catalog.InProgress(x))
	}
	if err := d.RemoveFromContinue(me, alien.ID); err != nil {
		t.Fatal(err)
	}
	if c, _ := d.ContinueTitles(me, 7, all); len(c) != 0 {
		t.Errorf("still in Continue: %v", c)
	}
	if p, ok, _ := d.Progress(me, alien.ID); !ok || p.PositionSeconds != 6300 {
		t.Errorf("place lost: %+v", p)
	}
	if _, err := d.SaveProgress(me, alien.ID, catalog.Progress{VersionID: av, PositionSeconds: 6310}); err != nil {
		t.Fatal(err)
	}
	if c, _ := d.ContinueTitles(me, 7, all); len(c) != 1 {
		t.Errorf("not back in Continue after playing: %v", c)
	}

	// Past 95%: watched, and a film leaves the watchlist.
	if _, err := d.SaveProgress(me, alien.ID, catalog.Progress{VersionID: av, PositionSeconds: 6700}); err != nil {
		t.Fatal(err)
	}
	if x := read(me, alien.ID); !x.Watched || x.OnWatchlist {
		t.Errorf("at 95%%: watched=%v listed=%v", x.Watched, x.OnWatchlist)
	}
	if x := read(other, alien.ID); x.Watched {
		t.Error("watched for someone else too")
	}

	// Unwatched by hand: the mark goes and it starts from the beginning.
	if err := d.SetWatched(me, alien.ID, nil, false); err != nil {
		t.Fatal(err)
	}
	if x := read(me, alien.ID); x.Watched || x.Progress != nil {
		t.Errorf("unwatched: %+v %+v", x.Watched, x.Progress)
	}
	// Watched by hand.
	if err := d.SetWatched(me, heat.ID, nil, true); err != nil {
		t.Fatal(err)
	}
	if x := read(me, heat.ID); !x.Watched || x.OnWatchlist {
		t.Errorf("marked: watched=%v listed=%v", x.Watched, x.OnWatchlist)
	}
	if err := d.SetWatched(me, 999999, nil, true); err != catalog.ErrNotFound {
		t.Errorf("unknown title: %v", err)
	}

	// Play history: mine (one sitting, as the saves were close together),
	// or everyone's.
	if _, err := d.SaveProgress(other, heat.ID, catalog.Progress{VersionID: heat.Editions[0].Versions[0].ID, PositionSeconds: 60}); err != nil {
		t.Fatal(err)
	}
	mine, err := d.Plays(me, catalog.PlayQuery{}, all)
	if err != nil || len(mine) != 1 || mine[0].TitleID != alien.ID || mine[0].ViewerName != "Justin" || mine[0].LibraryID != lib.ID {
		t.Fatalf("my plays %+v %v", mine, err)
	}
	every, _ := d.Plays(me, catalog.PlayQuery{Everyone: true}, all)
	if len(every) != 2 || every[0].ViewerName != "Mia" {
		t.Errorf("everyone's plays %+v", every)
	}
	if one, _ := d.Plays(me, catalog.PlayQuery{Everyone: true, TitleID: heat.ID}, all); len(one) != 1 {
		t.Errorf("one title's plays %+v", one)
	}
	if hidden, _ := d.Plays(me, catalog.PlayQuery{Everyone: true}, catalog.TitleFilter{Hidden: []int64{lib.ID}}); len(hidden) != 0 {
		t.Errorf("plays of a hidden library shown: %+v", hidden)
	}
}

func TestIntegrationWatchedEpisodes(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	season := filepath.Join(dir, "3 Body Problem", "Season 1")
	if err := os.MkdirAll(season, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"3 Body Problem - S01E01 - Countdown [WEBRip-1080p].mkv",
		"3 Body Problem - S01E02-E03 - Red Coast [WEBRip-1080p].mkv",
		"3 Body Problem - S01E05 - Judgment Day [WEBRip-1080p].mkv",
	} {
		if err := os.WriteFile(filepath.Join(season, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	lib, err := d.CreateLibrary(ctx, catalog.Library{Name: "TV", MediaType: "tv", Paths: []string{dir}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (scan.Scanner{Store: d, Prober: stubProber{}}).Scan(ctx, lib); err != nil {
		t.Fatal(err)
	}
	if _, err := (match.Matcher{Store: d, Source: stubTMDb{}}).MatchLibrary(ctx, lib.ID); err != nil {
		t.Fatal(err)
	}
	titles, _ := d.LibraryTitles(ctx, lib.ID)
	show := titles[0]
	owner, err := d.CreateUser(ctx, catalog.NewUser{Kind: catalog.UserOwner, Name: "Justin", Email: "j@example.com", PasswordHash: "pw", PINHash: "p"})
	if err != nil {
		t.Fatal(err)
	}
	me := catalog.WithPerson(ctx, owner.ID)
	episodes := func() []catalog.Episode {
		t.Helper()
		s, err := d.TitleEpisodes(me, show.ID)
		if err != nil {
			t.Fatal(err)
		}
		return s[0].Episodes
	}
	watched := func() []int {
		var n []int
		for _, e := range episodes() {
			if e.Watched {
				n = append(n, e.Number)
			}
		}
		return n
	}
	eps := episodes()
	e1, e23 := eps[0].Versions[0].ID, eps[1].Versions[0].ID

	// Finishing the E02-E03 file marks both; the show isn't watched.
	if err := d.SetOnWatchlist(me, show.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := d.SaveProgress(me, show.ID, catalog.Progress{VersionID: e23, PositionSeconds: 7000}); err != nil {
		t.Fatal(err)
	}
	if got := watched(); len(got) != 2 || got[0] != 2 || got[1] != 3 {
		t.Errorf("watched after E02-E03: %v", got)
	}
	x, _ := d.Title(me, show.ID)
	if x.Watched || x.WatchedEpisodes != 1 || x.EpisodeCount != 3 {
		t.Errorf("show: watched=%v %d of %d", x.Watched, x.WatchedEpisodes, x.EpisodeCount)
	}

	// Marking E01 watched by hand while its place is in E01 moves the place
	// to the end of E01, so the show picks up at the next.
	if _, err := d.SaveProgress(me, show.ID, catalog.Progress{VersionID: e1, PositionSeconds: 100}); err != nil {
		t.Fatal(err)
	}
	if err := d.SetWatched(me, show.ID, []int64{eps[0].ID}, true); err != nil {
		t.Fatal(err)
	}
	if p, _, _ := d.Progress(me, show.ID); p.PositionSeconds < 7000 {
		t.Errorf("place not moved past E01: %+v", p)
	}
	// Every episode: the show is watched and stays on the watchlist.
	if err := d.SetWatched(me, show.ID, nil, true); err != nil {
		t.Fatal(err)
	}
	x, _ = d.Title(me, show.ID)
	if !x.Watched || !x.OnWatchlist || x.Progress != nil {
		t.Errorf("whole show: watched=%v listed=%v progress=%+v", x.Watched, x.OnWatchlist, x.Progress)
	}
	// One episode unwatched again.
	if err := d.SetWatched(me, show.ID, []int64{eps[4].ID}, false); err != nil {
		t.Fatal(err)
	}
	if got := watched(); len(got) != 3 {
		t.Errorf("after unmarking E05: %v", got)
	}
	// An episode of another show is ignored.
	if err := d.SetWatched(me, show.ID, []int64{-1}, true); err != nil {
		t.Fatal(err)
	}
	// The whole show unwatched.
	if err := d.SetWatched(me, show.ID, nil, false); err != nil {
		t.Fatal(err)
	}
	if got := watched(); len(got) != 0 {
		t.Errorf("after unmarking the show: %v", got)
	}
}
