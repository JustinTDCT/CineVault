package db

import (
	"context"
	"testing"
	"time"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// A movie library's Recommended rows, for one person (no accounts: the
// person is nobody, as on a server without accounts).
func TestIntegrationRecommended(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	lib, err := d.CreateLibrary(ctx, catalog.Library{Name: "Movies", MediaType: "movie", Paths: []string{t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	var et string
	if err := d.Pool.QueryRow(ctx, `SELECT id FROM edition_types ORDER BY id LIMIT 1`).Scan(&et); err != nil {
		t.Fatal(err)
	}
	type movie struct {
		name     string
		year     int
		rating   float64
		genres   []string
		cast     string
		director string
		added    int // days ago
	}
	movies := []movie{
		{"Fellowship", 2001, 8.8, []string{"Fantasy", "Adventure"}, `[{"name":"Elijah Wood"},{"name":"Ian McKellen"}]`, "Peter Jackson", 30},
		{"Two Towers", 2002, 8.7, []string{"Fantasy", "Adventure"}, `[{"name":"Elijah Wood"},{"name":"Ian McKellen"}]`, "Peter Jackson", 20},
		{"Return of the King", 2003, 9.0, []string{"Fantasy", "Adventure"}, `[{"name":"Elijah Wood"},{"name":"Ian McKellen"}]`, "Peter Jackson", 10},
		{"Heavenly Creatures", 1994, 7.3, []string{"Drama"}, `[{"name":"Kate Winslet"}]`, "Peter Jackson", 5},
		{"Comedy One", 2020, 6.0, []string{"Comedy"}, `[]`, "", 2},
		{"Comedy Two", 2021, 6.5, []string{"Comedy"}, `[]`, "", 1},
		{"Comedy Three", 2022, 7.5, []string{"Comedy"}, `[]`, "", 3},
		{"Comedy Four", 2023, 5.0, []string{"Comedy"}, `[]`, "", 4},
		{"Future Film", time.Now().Year() + 2, 0, []string{"Comedy"}, `[]`, "", 0},
	}
	ids := map[string]int64{}
	for i, m := range movies {
		var id int64
		err := d.Pool.QueryRow(ctx, `INSERT INTO titles (library_id, media_type, name, sort_name, file_title, year, rating, genres, cast_members, directors)
			VALUES ($1, 'movie', $2, $2, $2, $3, NULLIF($4, 0), $5, $6::jsonb, NULLIF(ARRAY[$7], ARRAY['']))
			RETURNING id`, lib.ID, m.name, m.year, m.rating, m.genres, m.cast, m.director).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		ids[m.name] = id
		var eid int64
		if err := d.Pool.QueryRow(ctx, `INSERT INTO editions (title_id, edition_type_id) VALUES ($1, $2) RETURNING id`, id, et).Scan(&eid); err != nil {
			t.Fatal(err)
		}
		if _, err := d.Pool.Exec(ctx, `INSERT INTO versions (edition_id, path, size_bytes, added_at) VALUES ($1, $2, 1, now() - make_interval(days => $3))`,
			eid, "/m/"+m.name+itoa(i)+".mkv", m.added); err != nil {
			t.Fatal(err)
		}
	}
	names := func(ts []catalog.Title) []string {
		var out []string
		for _, x := range ts {
			out = append(out, x.Name)
		}
		return out
	}
	f := catalog.TitleFilter{}
	// Recently added: newest file first.
	if ts, err := d.RecTitles(ctx, lib.ID, catalog.RecRecent, 3, f); err != nil || len(ts) != 3 || ts[0].Name != "Future Film" || ts[1].Name != "Comedy Two" {
		t.Errorf("recent %v %v", names(ts), err)
	}
	// Recently released: release dates inside the window, newest first;
	// the future, older ones and a year alone don't count.
	if _, err := d.Pool.Exec(ctx, `UPDATE titles SET release_date = CASE name
		WHEN 'Comedy Four' THEN current_date - 5 WHEN 'Comedy Three' THEN current_date - 20
		WHEN 'Comedy Two' THEN current_date - 45 WHEN 'Future Film' THEN current_date + 30 END
		WHERE library_id = $1`, lib.ID); err != nil {
		t.Fatal(err)
	}
	if ts, err := d.RecReleased(ctx, lib.ID, 30, 10, f); err != nil || len(names(ts)) != 2 || ts[0].Name != "Comedy Four" || ts[1].Name != "Comedy Three" {
		t.Errorf("released 30 days %v %v", names(ts), err)
	}
	if ts, err := d.RecReleased(ctx, lib.ID, 14, 10, f); err != nil || len(ts) != 1 || ts[0].Name != "Comedy Four" {
		t.Errorf("released 14 days %v %v", names(ts), err)
	}
	if ts, err := d.RecReleased(ctx, lib.ID, 60, 10, f); err != nil || len(ts) != 3 {
		t.Errorf("released 60 days %v %v", names(ts), err)
	}
	// Watch Fellowship: it leaves Top unwatched, shows in Recently watched,
	// and its sequels lead Because you watched.
	if _, err := d.Pool.Exec(ctx, `INSERT INTO watched (title_id, watched_at) VALUES ($1, now())`, ids["Fellowship"]); err != nil {
		t.Fatal(err)
	}
	if ts, err := d.RecTitles(ctx, lib.ID, catalog.RecUnwatched, 2, f); err != nil || len(ts) != 2 || ts[0].Name != "Return of the King" || ts[1].Name != "Two Towers" {
		t.Errorf("unwatched %v %v", names(ts), err)
	}
	if ts, err := d.RecTitles(ctx, lib.ID, catalog.RecWatched, 5, f); err != nil || len(ts) != 1 || ts[0].Name != "Fellowship" {
		t.Errorf("watched %v %v", names(ts), err)
	}
	seed, ts, err := d.RecBecause(ctx, lib.ID, 5, f)
	if err != nil || seed == nil || seed.Name != "Fellowship" || len(ts) < 3 || ts[0].Name != "Return of the King" || ts[1].Name != "Two Towers" || ts[2].Name != "Heavenly Creatures" {
		t.Errorf("because %v %v %v", seed, names(ts), err)
	}
	for _, x := range ts {
		if x.Name == "Comedy One" {
			t.Errorf("because has an unrelated film: %v", names(ts))
		}
	}
	// Starring: Elijah Wood is in three; directed by: Peter Jackson in four.
	if name, ts, err := d.RecPerson(ctx, lib.ID, "cast", "s", 10, f); err != nil || name != "Elijah Wood" && name != "Ian McKellen" || len(ts) != 3 {
		t.Errorf("starring %q %v %v", name, names(ts), err)
	}
	if name, ts, err := d.RecPerson(ctx, lib.ID, "director", "s", 10, f); err != nil || name != "Peter Jackson" || len(ts) != 4 || ts[0].Name != "Return of the King" {
		t.Errorf("directed %q %v %v", name, names(ts), err)
	}
	// Genres with four or more: Comedy (5); Fantasy and Adventure have three.
	if gs, err := d.RecGenres(ctx, lib.ID, 3, "s", f); err != nil || len(gs) != 1 || gs[0] != "Comedy" {
		t.Errorf("genres %v %v", gs, err)
	}
	if ts, err := d.RecGenre(ctx, lib.ID, "Comedy", "s", 2, f); err != nil || len(ts) != 2 || ts[0].Name != "Comedy Three" {
		t.Errorf("genre %v %v", names(ts), err)
	}
	// The window is a library setting (0: the default, 30).
	if l, err := d.SetLibraryReleasedDays(ctx, lib.ID, 14); err != nil || l.ReleasedWindow() != 14 {
		t.Errorf("released days %+v %v", l.ReleasedDays, err)
	}
	if l, err := d.SetLibraryReleasedDays(ctx, lib.ID, 0); err != nil || l.ReleasedDays != 0 || l.ReleasedWindow() != 30 {
		t.Errorf("released days reset %+v %v", l.ReleasedDays, err)
	}
	// Layouts: the default, then a person's own.
	if l, err := d.RecLayout(ctx, lib.ID, nil); err != nil || l != nil {
		t.Errorf("no layout yet %v %v", l, err)
	}
	def := &catalog.RecLayout{Rows: []catalog.RecLayoutRow{{ID: "recent", On: true}, {ID: "continue", On: false}}}
	if err := d.SetRecLayout(ctx, lib.ID, nil, def); err != nil {
		t.Fatal(err)
	}
	if l, err := d.RecLayout(ctx, lib.ID, nil); err != nil || l == nil || len(l.Rows) != 2 || l.Rows[1].On {
		t.Errorf("default %+v %v", l, err)
	}
	u, err := d.CreateUser(ctx, catalog.NewUser{Name: "Ann", Email: "ann@example.com", PasswordHash: "x", PINHash: "x", Kind: catalog.UserMember})
	if err != nil {
		t.Fatal(err)
	}
	uid := u.ID
	mine := &catalog.RecLayout{Rows: []catalog.RecLayoutRow{{ID: "genres", On: true}}}
	if err := d.SetRecLayout(ctx, lib.ID, &uid, mine); err != nil {
		t.Fatal(err)
	}
	if l, _ := d.RecLayout(ctx, lib.ID, &uid); l == nil || l.Rows[0].ID != "genres" {
		t.Errorf("mine %+v", l)
	}
	if err := d.SetRecLayout(ctx, lib.ID, &uid, nil); err != nil {
		t.Fatal(err)
	}
	if l, _ := d.RecLayout(ctx, lib.ID, &uid); l != nil {
		t.Errorf("mine after reset %+v", l)
	}
	if l, _ := d.RecLayout(ctx, lib.ID, nil); l == nil {
		t.Error("default went with the person's")
	}
}
