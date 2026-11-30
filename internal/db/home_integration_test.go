package db

import (
	"context"
	"testing"
	"time"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/scan"
)

// Home reads only what its rows show: recently added by newest file,
// Continue by last played (finished and barely started left out), the
// spotlight from movies with a backdrop and a file, and library sizes.
func TestIntegrationHome(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	lib, err := d.CreateLibrary(ctx, catalog.Library{Name: "Movies", MediaType: "movie", Paths: []string{t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	type movie struct {
		name     string
		files    int // editions with a file
		ageDays  int // how long ago the newest file arrived
		backdrop bool
		pos      float64 // seconds of 6000 watched; 0 none
	}
	ids := map[string]int64{}
	versions := map[string]int64{}
	for _, m := range []movie{
		{"Alien", 2, 30, true, 3000},
		{"Aliens", 1, 1, true, 5990},
		{"Toy Story", 1, 5, false, 0},
		{"Placeholder", 0, 0, true, 0},
		{"Heat", 1, 10, true, 60},
	} {
		id, err := d.FindOrCreateTitle(ctx, lib.ID, "movie", scan.ParsedName{Title: m.name, SortName: scan.SortName(m.name)})
		if err != nil {
			t.Fatal(err)
		}
		ids[m.name] = id
		if m.backdrop {
			if _, err := d.Pool.Exec(ctx, `UPDATE titles SET backdrop_path = '/b.jpg' WHERE id = $1`, id); err != nil {
				t.Fatal(err)
			}
		}
		for i, et := range []string{"theatrical", "directors_cut"}[:max(m.files, 1)] {
			eid, err := d.FindOrCreateEdition(ctx, id, et, 0)
			if err != nil {
				t.Fatal(err)
			}
			if i >= m.files { // a cut the cache knows, with no file yet
				if _, err := d.Pool.Exec(ctx, `UPDATE editions SET from_cache = true WHERE id = $1`, eid); err != nil {
					t.Fatal(err)
				}
				continue
			}
			var vid int64
			if err := d.Pool.QueryRow(ctx, `INSERT INTO versions (edition_id, path, size_bytes, label, duration_seconds, added_at)
				VALUES ($1, $2, 1, 'x', 6000, now() - make_interval(days => $3)) RETURNING id`,
				eid, "/m/"+m.name+et, m.ageDays).Scan(&vid); err != nil {
				t.Fatal(err)
			}
			versions[m.name] = vid
		}
		if m.pos > 0 {
			if _, err := d.SaveProgress(ctx, id, catalog.Progress{VersionID: versions[m.name], PositionSeconds: m.pos}); err != nil {
				t.Fatal(err)
			}
		}
	}
	names := func(ts []catalog.Title) []string {
		var out []string
		for _, x := range ts {
			out = append(out, x.Name)
		}
		return out
	}
	same := func(what string, got, want []string) {
		t.Helper()
		if len(got) != len(want) {
			t.Errorf("%s: %v, want %v", what, got, want)
			return
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("%s: %v, want %v", what, got, want)
				return
			}
		}
	}

	recent, err := d.RecentTitles(ctx, 3, catalog.TitleFilter{})
	if err != nil {
		t.Fatal(err)
	}
	same("recent", names(recent), []string{"Aliens", "Toy Story", "Heat"})

	cont, err := d.ContinueTitles(ctx, 7, catalog.TitleFilter{})
	if err != nil {
		t.Fatal(err)
	}
	same("continue", names(cont), []string{"Alien"}) // Aliens is finished, Heat barely started

	spot, err := d.SpotlightTitles(ctx, time.Now(), 5, catalog.TitleFilter{})
	if err != nil {
		t.Fatal(err)
	}
	// No backdrop: Toy Story; no file: Placeholder.
	if len(spot) != 3 || spot[0].Name != "Alien" {
		t.Errorf("spotlight %v", names(spot))
	}

	counts, err := d.LibraryCounts(ctx, catalog.TitleFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if c := counts[lib.ID]; c.Titles != 5 || c.MultiEdition != 1 {
		t.Errorf("counts %+v", c)
	}
	// A file leads back to its title (for checking who may play it).
	if id, _, err := d.VersionTitle(ctx, versions["Heat"]); err != nil || id != ids["Heat"] {
		t.Errorf("version title %d %v", id, err)
	}
	// A hidden library leaves Home's rows and counts.
	hidden := catalog.TitleFilter{Hidden: []int64{lib.ID}}
	if r, _ := d.RecentTitles(ctx, 3, hidden); len(r) != 0 {
		t.Errorf("recent with the library hidden: %v", names(r))
	}
	if c, _ := d.LibraryCounts(ctx, hidden); c[lib.ID].Titles != 0 {
		t.Errorf("counts with the library hidden: %+v", c)
	}
}
