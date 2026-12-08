package db

import (
	"context"
	"testing"
	"time"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/match"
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
	if ts, err := d.RecReleased(ctx, lib.ID, "movie", 30, 10, f); err != nil || len(names(ts)) != 2 || ts[0].Name != "Comedy Four" || ts[1].Name != "Comedy Three" {
		t.Errorf("released 30 days %v %v", names(ts), err)
	}
	if ts, err := d.RecReleased(ctx, lib.ID, "movie", 14, 10, f); err != nil || len(ts) != 1 || ts[0].Name != "Comedy Four" {
		t.Errorf("released 14 days %v %v", names(ts), err)
	}
	if ts, err := d.RecReleased(ctx, lib.ID, "movie", 60, 10, f); err != nil || len(ts) != 3 {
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

// TV's Recently aired goes by episodes you have; the fill pass's queries.
func TestIntegrationRecentlyAiredAndFill(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	var et string
	if err := d.Pool.QueryRow(ctx, `SELECT id FROM edition_types ORDER BY id LIMIT 1`).Scan(&et); err != nil {
		t.Fatal(err)
	}
	tv, err := d.CreateLibrary(ctx, catalog.Library{Name: "TV", MediaType: "tv", Paths: []string{t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	show := func(name string, airedDaysAgo int, owned bool) int64 {
		var id, eid, ep int64
		if err := d.Pool.QueryRow(ctx, `INSERT INTO titles (library_id, media_type, name, sort_name, file_title) VALUES ($1, 'tv', $2, $2, $2) RETURNING id`, tv.ID, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if err := d.Pool.QueryRow(ctx, `INSERT INTO editions (title_id, edition_type_id) VALUES ($1, $2) RETURNING id`, id, et).Scan(&eid); err != nil {
			t.Fatal(err)
		}
		if err := d.Pool.QueryRow(ctx, `INSERT INTO episodes (title_id, season_number, episode_number, name, air_date) VALUES ($1, 1, 1, 'Pilot', current_date - $2::int) RETURNING id`, id, airedDaysAgo).Scan(&ep); err != nil {
			t.Fatal(err)
		}
		var epID any
		if owned {
			epID = ep
		}
		if _, err := d.Pool.Exec(ctx, `INSERT INTO versions (edition_id, path, size_bytes, episode_id) VALUES ($1, $2, 1, $3)`, eid, "/tv/"+name+".mkv", epID); err != nil {
			t.Fatal(err)
		}
		return id
	}
	show("Old Show", 400, true)
	show("New Show", 3, true)
	show("Newer Show", 1, false) // aired, but the episode isn't here
	show("Week Show", 10, true)
	ts, err := d.RecReleased(ctx, tv.ID, "tv", 30, 10, catalog.TitleFilter{})
	if err != nil || len(ts) != 2 || ts[0].Name != "New Show" || ts[1].Name != "Week Show" {
		var names []string
		for _, x := range ts {
			names = append(names, x.Name)
		}
		t.Errorf("aired %v %v", names, err)
	}

	// Fill: a matched music video without genres, an album without a date.
	mv, _ := d.CreateLibrary(ctx, catalog.Library{Name: "MV", MediaType: "musicvideo", Paths: []string{t.TempDir()}})
	mu, _ := d.CreateLibrary(ctx, catalog.Library{Name: "Music", MediaType: "music", Paths: []string{t.TempDir()}})
	var vid, aid int64
	d.Pool.QueryRow(ctx, `INSERT INTO titles (library_id, media_type, name, sort_name, file_title, mb_recording_id) VALUES ($1, 'musicvideo', 'Angel', 'Angel', 'Angel', 'rec-1') RETURNING id`, mv.ID).Scan(&vid)
	d.Pool.QueryRow(ctx, `INSERT INTO titles (library_id, media_type, name, sort_name, file_title, mb_release_group_id) VALUES ($1, 'music', 'Surfacing', 'Surfacing', 'Surfacing', 'rg-1') RETURNING id`, mu.ID).Scan(&aid)
	if items, err := d.MusicVideosToFill(ctx, 10); err != nil || len(items) != 1 || items[0].MBID != "rec-1" {
		t.Fatalf("videos to fill %+v %v", items, err)
	}
	if err := d.SaveFilledGenres(ctx, vid, []string{"Pop", "Folk"}); err != nil {
		t.Fatal(err)
	}
	if items, _ := d.MusicVideosToFill(ctx, 10); len(items) != 0 {
		t.Errorf("filled video still waiting %+v", items)
	}
	var genres []string
	d.Pool.QueryRow(ctx, `SELECT genres FROM titles WHERE id = $1`, vid).Scan(&genres)
	if len(genres) != 2 || genres[0] != "Pop" {
		t.Errorf("genres %v", genres)
	}
	// A new recording is filled in again.
	if err := d.SaveMusicVideoMatch(ctx, vid, match.MusicVideoMatch{RecordingID: "rec-2"}); err != nil {
		t.Fatal(err)
	}
	if items, _ := d.MusicVideosToFill(ctx, 10); len(items) != 1 || items[0].MBID != "rec-2" {
		t.Errorf("new recording not waiting %+v", items)
	}
	if items, err := d.AlbumDatesToFill(ctx, 10); err != nil || len(items) != 1 || items[0].MBID != "rg-1" {
		t.Fatalf("albums to fill %+v %v", items, err)
	}
	if err := d.SaveFilledDate(ctx, aid, "1997-07-15"); err != nil {
		t.Fatal(err)
	}
	var released time.Time
	d.Pool.QueryRow(ctx, `SELECT release_date FROM titles WHERE id = $1`, aid).Scan(&released)
	if released.Format("2006-01-02") != "1997-07-15" {
		t.Errorf("release date %v", released)
	}
	if items, _ := d.AlbumDatesToFill(ctx, 10); len(items) != 0 {
		t.Errorf("filled album still waiting %+v", items)
	}
	// An album whose date isn't known (only a year) is marked and not asked again.
	var bid int64
	d.Pool.QueryRow(ctx, `INSERT INTO titles (library_id, media_type, name, sort_name, file_title, mb_release_group_id) VALUES ($1, 'music', 'Blue', 'Blue', 'Blue', 'rg-2') RETURNING id`, mu.ID).Scan(&bid)
	d.SaveFilledDate(ctx, bid, "")
	if items, _ := d.AlbumDatesToFill(ctx, 10); len(items) != 0 {
		t.Errorf("year-only album asked again %+v", items)
	}
}
