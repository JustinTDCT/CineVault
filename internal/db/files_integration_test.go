package db

import (
	"context"
	"errors"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/scan"
)

// Files moved by hand (editions spec §5): a Director's Cut filed as a title
// of its own is merged into the film with its edition set, survives a
// rescan, and the merge can be undone; a file can be split off again and
// its edition changed.
func TestIntegrationMoveFiles(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	lib, err := d.CreateLibrary(ctx, catalog.Library{Name: "Films", MediaType: "movie", Paths: []string{t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	add := func(name, edition, path string, secs float64) (titleID, versionID int64) {
		t.Helper()
		id, err := d.FindOrCreateTitle(ctx, lib.ID, "movie", scan.ParsedName{Title: name, Year: 1986, SortName: name})
		if err != nil {
			t.Fatal(err)
		}
		ed, err := d.FindOrCreateEdition(ctx, id, edition, int(secs))
		if err != nil {
			t.Fatal(err)
		}
		nv := scan.NewVersion{Path: path, SizeBytes: 10, Fingerprint: path}
		nv.Info.DurationSeconds = secs
		if err := d.UpsertVersion(ctx, ed, nv); err != nil {
			t.Fatal(err)
		}
		if err := d.Pool.QueryRow(ctx, `SELECT id FROM versions WHERE path = $1`, path).Scan(&versionID); err != nil {
			t.Fatal(err)
		}
		return id, versionID
	}
	aliens, theatrical := add("Aliens", "theatrical", "/f/Aliens (1986)/Aliens.mkv", 8220)
	dcTitle, dc := add("Aliens Special", "theatrical", "/f/Aliens Special (1986)/Aliens Special.mkv", 9240)
	for _, id := range []int64{aliens, dcTitle} {
		if _, err := d.Pool.Exec(ctx, `UPDATE titles SET tmdb_id = 679, match_status = 'matched', name = 'Aliens' WHERE id = $1`, id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.Pool.Exec(ctx, `INSERT INTO title_art (title_id, kind, content_type, data) VALUES ($1, 'poster', 'image/png', '\x89504e47')`, dcTitle); err != nil {
		t.Fatal(err)
	}
	var owner int64
	if err := d.Pool.QueryRow(ctx, `INSERT INTO users (name, kind, email, password_hash) VALUES ('Visitor', 'guest', 'v@x.test', 'x') RETURNING id`).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Pool.Exec(ctx, `
		INSERT INTO playback_progress (title_id, version_id, position_seconds, updated_at, user_id) VALUES ($1, $2, 600, now(), $3)`,
		dcTitle, dc, owner); err != nil {
		t.Fatal(err)
	}
	editions := func(title int64) map[string]int {
		t.Helper()
		out := map[string]int{}
		rows, err := d.Pool.Query(ctx, `
			SELECT e.edition_type_id, count(v.id) FROM editions e LEFT JOIN versions v ON v.edition_id = e.id
			WHERE e.title_id = $1 GROUP BY 1`, title)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var typ string
			var n int
			if err := rows.Scan(&typ, &n); err != nil {
				t.Fatal(err)
			}
			out[typ] = n
		}
		return out
	}
	titleExists := func(id int64) bool {
		var ok bool
		if err := d.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM titles WHERE id = $1)`, id).Scan(&ok); err != nil {
			t.Fatal(err)
		}
		return ok
	}

	// Both titles are offered for merging: the older one is kept.
	offers, err := d.MergeOffers(ctx, dcTitle)
	if err != nil || len(offers) != 1 || offers[0].Keep.TitleID != aliens || offers[0].Lose.TitleID != dcTitle ||
		len(offers[0].Lose.Files) != 1 || offers[0].Lose.Files[0].VersionID != dc {
		t.Fatalf("offers %+v, %v", offers, err)
	}

	// Merge it in as the Director's Cut.
	res, err := d.MoveFiles(ctx, catalog.MoveRequest{TitleID: dcTitle, IntoTitleID: aliens, EditionTypeID: "directors_cut", UserID: owner})
	if err != nil || res.TitleID != aliens || !res.Removed || res.BatchID == 0 {
		t.Fatalf("merge = %+v, %v", res, err)
	}
	if got := editions(aliens); got["theatrical"] != 1 || got["directors_cut"] != 1 || len(got) != 2 {
		t.Errorf("Aliens editions after merge %v", got)
	}
	if titleExists(dcTitle) {
		t.Error("the merged title is still there")
	}
	var progTitle int64
	if err := d.Pool.QueryRow(ctx, `SELECT title_id FROM playback_progress WHERE user_id = $1`, owner).Scan(&progTitle); err != nil || progTitle != aliens {
		t.Errorf("progress on %d (%v), want Aliens", progTitle, err)
	}
	if offers, err := d.MergeOffers(ctx, aliens); err != nil || len(offers) != 0 {
		t.Errorf("offers after merge %+v, %v", offers, err)
	}

	// A rescan of the moved file (it changed) finds its old name, which
	// now leads to Aliens; the file stays the Director's Cut and nothing
	// empty is left behind.
	again, err := d.FindOrCreateTitle(ctx, lib.ID, "movie", scan.ParsedName{Title: "Aliens Special", Year: 1986, SortName: "Aliens Special"})
	if err != nil || again != aliens {
		t.Fatalf("rescan found title %d, %v; want Aliens", again, err)
	}
	ed, err := d.FindOrCreateEdition(ctx, again, "special_edition", 9240)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.UpsertVersion(ctx, ed, scan.NewVersion{Path: "/f/Aliens Special (1986)/Aliens Special.mkv", SizeBytes: 11, Fingerprint: "x"}); err != nil {
		t.Fatal(err)
	}
	if got := editions(aliens); got["directors_cut"] != 1 || len(got) != 2 {
		t.Errorf("Aliens editions after rescan %v", got)
	}

	// Undo brings the title back with its ID, poster and progress.
	back, err := d.UndoMove(ctx, res.BatchID, aliens)
	if err != nil || back.TitleID != dcTitle {
		t.Fatalf("undo = %+v, %v", back, err)
	}
	if !titleExists(dcTitle) {
		t.Fatal("undo didn't bring the title back")
	}
	if got := editions(dcTitle); got["theatrical"] != 1 || len(got) != 1 {
		t.Errorf("restored title's editions %v", got)
	}
	if got := editions(aliens); got["theatrical"] != 1 || len(got) != 1 {
		t.Errorf("Aliens editions after undo %v", got)
	}
	var art int
	if err := d.Pool.QueryRow(ctx, `SELECT count(*) FROM title_art WHERE title_id = $1`, dcTitle).Scan(&art); err != nil || art != 1 {
		t.Errorf("restored art %d, %v", art, err)
	}
	if err := d.Pool.QueryRow(ctx, `SELECT title_id FROM playback_progress WHERE user_id = $1`, owner).Scan(&progTitle); err != nil || progTitle != dcTitle {
		t.Errorf("progress on %d after undo (%v)", progTitle, err)
	}
	if again, err := d.FindOrCreateTitle(ctx, lib.ID, "movie", scan.ParsedName{Title: "Aliens Special", Year: 1986}); err != nil || again != dcTitle {
		t.Errorf("after undo the name finds %d (%v)", again, err)
	}
	if _, err := d.UndoMove(ctx, res.BatchID, aliens); !errors.Is(err, catalog.ErrMoveRefused) {
		t.Errorf("second undo: %v", err)
	}

	// Move the file in again, then split it back off: the new title keeps
	// Aliens' match, and the two aren't offered for merging.
	if _, err := d.MoveFiles(ctx, catalog.MoveRequest{TitleID: dcTitle, VersionIDs: []int64{dc}, IntoTitleID: aliens, EditionTypeID: "directors_cut"}); err != nil {
		t.Fatal(err)
	}
	split, err := d.MoveFiles(ctx, catalog.MoveRequest{TitleID: aliens, VersionIDs: []int64{dc}})
	if err != nil || split.TitleID == aliens || split.Removed {
		t.Fatalf("split = %+v, %v", split, err)
	}
	var tmdb int
	if err := d.Pool.QueryRow(ctx, `SELECT tmdb_id FROM titles WHERE id = $1`, split.TitleID).Scan(&tmdb); err != nil || tmdb != 679 {
		t.Errorf("split title tmdb %d, %v", tmdb, err)
	}
	if got := editions(split.TitleID); got["directors_cut"] != 1 {
		t.Errorf("split title editions %v", got)
	}
	if offers, err := d.MergeOffers(ctx, split.TitleID); err != nil || len(offers) != 0 {
		t.Errorf("offers after split %+v, %v", offers, err)
	}
	if _, err := d.MoveFiles(ctx, catalog.MoveRequest{TitleID: aliens, VersionIDs: []int64{theatrical}}); !errors.Is(err, catalog.ErrMoveRefused) {
		t.Errorf("splitting a title's only file: %v", err)
	}

	// Change only an edition: the emptied Theatrical goes.
	if _, err := d.MoveFiles(ctx, catalog.MoveRequest{TitleID: aliens, VersionIDs: []int64{theatrical}, IntoTitleID: aliens, EditionTypeID: "extended"}); err != nil {
		t.Fatal(err)
	}
	if got := editions(aliens); got["extended"] != 1 || len(got) != 1 {
		t.Errorf("Aliens editions after setting Extended %v", got)
	}
	if _, err := d.MoveFiles(ctx, catalog.MoveRequest{TitleID: aliens, VersionIDs: []int64{theatrical}, IntoTitleID: aliens, EditionTypeID: "deluxe"}); !errors.Is(err, catalog.ErrMoveRefused) {
		t.Errorf("an edition for another kind of title: %v", err)
	}

	targets, err := d.MoveTargets(ctx, aliens, "alien")
	if err != nil || len(targets) != 1 || targets[0].TitleID != split.TitleID || len(targets[0].Editions) != 1 {
		t.Errorf("targets %+v, %v", targets, err)
	}
}
