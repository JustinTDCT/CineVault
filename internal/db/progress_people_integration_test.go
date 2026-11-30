package db

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/scan"
)

// Accounts phase 4: progress per person, the owner taking what was saved
// before accounts, plays recorded per sitting, a library delete keeping
// everyone's progress, and each person's own Home layout.
func TestIntegrationProgressPerPerson(t *testing.T) {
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
	scanner := scan.Scanner{Store: d, Prober: stubProber{}}
	if _, err := scanner.Scan(ctx, lib); err != nil {
		t.Fatal(err)
	}
	titles, err := d.LibraryTitles(ctx, lib.ID)
	if err != nil || len(titles) != 2 {
		t.Fatalf("titles %v %v", titles, err)
	}
	alien := titles[0]
	v := alien.Editions[0].Versions[0].ID

	// Saved before accounts: no one's, until the owner is made.
	if _, err := d.SaveProgress(ctx, alien.ID, catalog.Progress{VersionID: v, PositionSeconds: 600}); err != nil {
		t.Fatal(err)
	}
	owner, err := d.CreateUser(ctx, catalog.NewUser{Kind: catalog.UserOwner, Name: "Justin", Email: "j@example.com", PasswordHash: "pw", PINHash: "p"})
	if err != nil {
		t.Fatal(err)
	}
	kid, err := d.CreateUser(ctx, catalog.NewUser{Kind: catalog.UserChild, Name: "Mia", ParentID: &owner.ID})
	if err != nil {
		t.Fatal(err)
	}
	guest, err := d.CreateUser(ctx, catalog.NewUser{Kind: catalog.UserGuest, Name: "Bob", Email: "b@example.com", PasswordHash: "pw"})
	if err != nil {
		t.Fatal(err)
	}
	asOwner, asKid, asGuest := catalog.WithPerson(ctx, owner.ID), catalog.WithPerson(ctx, kid.ID), catalog.WithPerson(ctx, guest.ID)
	if p, ok, _ := d.Progress(asOwner, alien.ID); !ok || p.PositionSeconds != 600 {
		t.Errorf("owner didn't take the old progress: %+v %v", p, ok)
	}
	if _, ok, _ := d.Progress(ctx, alien.ID); ok {
		t.Error("old progress still no one's")
	}

	// Each person's own place; the title read shows the reader's.
	if _, err := d.SaveProgress(asKid, alien.ID, catalog.Progress{VersionID: v, PositionSeconds: 60}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.SaveProgress(asKid, alien.ID, catalog.Progress{VersionID: v, PositionSeconds: 70}); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := d.Progress(asGuest, alien.ID); ok {
		t.Error("guest sees someone's progress")
	}
	for who, want := range map[context.Context]float64{asOwner: 600, asKid: 70, asGuest: 0} {
		got, err := d.Title(who, alien.ID)
		var at float64
		if got.Progress != nil {
			at = got.Progress.PositionSeconds
		}
		if err != nil || at != want {
			t.Errorf("title progress = %v, want %v (%v)", at, want, err)
		}
	}

	// Two saves in one sitting are one play, the kid's, as household.
	var plays int
	var name, source string
	if err := d.Pool.QueryRow(ctx, `SELECT count(*), max(viewer_name), max(source) FROM plays WHERE user_id = $1`, kid.ID).
		Scan(&plays, &name, &source); err != nil || plays != 1 || name != "Mia" || source != "household" {
		t.Errorf("kid plays = %d %q %q %v", plays, name, source, err)
	}
	if _, err := d.SaveProgress(asGuest, alien.ID, catalog.Progress{VersionID: v, PositionSeconds: 5}); err != nil {
		t.Fatal(err)
	}
	if err := d.Pool.QueryRow(ctx, `SELECT source FROM plays WHERE user_id = $1`, guest.ID).Scan(&source); err != nil || source != "guest" {
		t.Errorf("guest play source = %q %v", source, err)
	}

	// Deleting the library keeps everyone's place; the files coming back
	// give it back to each of them.
	if _, err := d.DeleteLibrary(ctx, lib.ID, catalog.Keep{Progress: true}); err != nil {
		t.Fatal(err)
	}
	lib2, err := d.CreateLibrary(ctx, catalog.Library{Name: "Movies", MediaType: "movie", Paths: []string{dir}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := scanner.Scan(ctx, lib2); err != nil {
		t.Fatal(err)
	}
	again, err := d.LibraryTitles(ctx, lib2.ID)
	if err != nil || len(again) != 2 {
		t.Fatalf("titles after %v %v", again, err)
	}
	for who, want := range map[context.Context]float64{asOwner: 600, asKid: 70, asGuest: 5} {
		if p, ok, _ := d.Progress(who, again[0].ID); !ok || p.PositionSeconds != want {
			t.Errorf("kept progress = %+v %v, want %v", p, ok, want)
		}
	}
	if k, _ := d.Kept(ctx); k.Titles != 0 {
		t.Errorf("%d kept titles left", k.Titles)
	}

	// Home: the default until someone saves their own; nil goes back.
	if l, err := d.UserHomeLayout(ctx, kid.ID); err != nil || l != nil {
		t.Errorf("kid layout %v %v", l, err)
	}
	mine := catalog.HomeLayout{Rows: []catalog.HomeRow{{ID: catalog.HomeContinue, On: true}}}
	if err := d.SetUserHomeLayout(ctx, kid.ID, &mine); err != nil {
		t.Fatal(err)
	}
	if l, err := d.UserHomeLayout(ctx, kid.ID); err != nil || l == nil || len(l.Rows) != 1 || l.Rows[0].ID != catalog.HomeContinue {
		t.Errorf("kid layout %+v %v", l, err)
	}
	if l, _ := d.UserHomeLayout(ctx, owner.ID); l != nil {
		t.Errorf("owner got the kid's layout")
	}
	if err := d.SetUserHomeLayout(ctx, kid.ID, nil); err != nil {
		t.Fatal(err)
	}
	if l, _ := d.UserHomeLayout(ctx, kid.ID); l != nil {
		t.Errorf("layout not cleared")
	}

	// Removing someone drops their place and keeps their plays.
	if err := d.DeleteUser(ctx, guest.ID); err != nil {
		t.Fatal(err)
	}
	var left int
	_ = d.Pool.QueryRow(ctx, `SELECT count(*) FROM playback_progress WHERE user_id = $1`, guest.ID).Scan(&left)
	if err := d.Pool.QueryRow(ctx, `SELECT count(*) FROM plays WHERE viewer_name = 'Bob' AND user_id IS NULL`).Scan(&plays); err != nil || plays != 1 || left != 0 {
		t.Errorf("after removing Bob: %d plays kept, %d progress left (%v)", plays, left, err)
	}
}
