package db

import (
	"context"
	"errors"
	"path"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/places"
	"github.com/JustinTDCT/CineVault/internal/scan"
)

// Home videos (migration 0055, Home videos spec): what personal videos and
// adult clips say about when and where they were recorded, hand edits
// laid over that (video_edits), and their folders as events. The
// home_videos view puts them together per title.

// TitleForPath implements scan.HomeVideoStore.
func (d *DB) TitleForPath(ctx context.Context, filePath string) (int64, int64, bool, error) {
	var titleID, editionID int64
	err := d.Pool.QueryRow(ctx, `SELECT e.title_id, e.id FROM versions v JOIN editions e ON e.id = v.edition_id WHERE v.path = $1`,
		filePath).Scan(&titleID, &editionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, 0, false, nil
	}
	return titleID, editionID, err == nil, err
}

// SaveHomeVideo implements scan.HomeVideoStore: the file's details, the
// town nearest where it was recorded (the built-in GeoNames copy), and
// for a title with this one file its name, year and description, unless
// edited by hand. A recorded date set by hand names a camera-named video.
func (d *DB) SaveHomeVideo(ctx context.Context, filePath, name string, year int, h scan.HomeVideo) error {
	var recorded *time.Time
	var precision, from *string
	if !h.Recorded.IsZero() {
		recorded, precision, from = &h.Recorded, &h.Precision, &h.From
	}
	var lat, lon *float64
	var place, region, country, cc *string
	if h.HasGPS {
		lat, lon = &h.Lat, &h.Lon
		if pl, ok := places.Near(h.Lat, h.Lon); ok {
			place, region, country, cc = &pl.City, &pl.Region, &pl.Country, &pl.CountryCode
		}
	}
	return pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		var versionID, titleID int64
		if err := tx.QueryRow(ctx, `SELECT v.id, e.title_id FROM versions v JOIN editions e ON e.id = v.edition_id WHERE v.path = $1`,
			filePath).Scan(&versionID, &titleID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO video_info (version_id, recorded_at, recorded_precision, recorded_from, latitude, longitude, place, region, country,
			                        country_code, camera, folder, camera_named, tag_title, tag_description)
			VALUES ($1, $2, COALESCE($3, 'time'), $4, $5, $6, $7, $8, $9, NULLIF($10, ''), NULLIF($11, ''), $12, $13, NULLIF($14, ''), NULLIF($15, ''))
			ON CONFLICT (version_id) DO UPDATE SET recorded_at = EXCLUDED.recorded_at, recorded_precision = EXCLUDED.recorded_precision,
			    recorded_from = EXCLUDED.recorded_from, latitude = EXCLUDED.latitude, longitude = EXCLUDED.longitude, place = EXCLUDED.place,
			    region = EXCLUDED.region, country = EXCLUDED.country, country_code = EXCLUDED.country_code, camera = EXCLUDED.camera,
			    folder = EXCLUDED.folder, camera_named = EXCLUDED.camera_named, tag_title = EXCLUDED.tag_title,
			    tag_description = EXCLUDED.tag_description`,
			versionID, recorded, precision, from, lat, lon, place, region, country, cc, h.Camera, h.Folder, h.CameraNamed, h.Title, h.Description); err != nil {
			return err
		}
		// A title several files were joined into keeps its name.
		var files int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM versions v JOIN editions e ON e.id = v.edition_id
			WHERE e.title_id = $1 AND v.missing_since IS NULL`, titleID).Scan(&files); err != nil || files > 1 {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE titles SET
			    name = CASE WHEN 'name' = ANY(locked_fields) THEN name ELSE $2 END,
			    sort_name = CASE WHEN 'name' = ANY(locked_fields) OR 'sort_name' = ANY(locked_fields) THEN sort_name ELSE lower($2) END,
			    year = CASE WHEN 'year' = ANY(locked_fields) THEN year ELSE NULLIF($3::integer, 0) END,
			    overview = CASE WHEN 'overview' = ANY(locked_fields) OR NULLIF($4, '') IS NULL THEN overview ELSE $4 END
			WHERE id = $1`, titleID, name, year, h.Description); err != nil {
			return err
		}
		return renameByDate(ctx, tx, []int64{titleID})
	})
}

// renameByDate names camera-named videos with one file after their
// recorded date when it was set by hand (the file's date already named
// them at the scan); unless the name was edited by hand.
func renameByDate(ctx context.Context, tx pgx.Tx, titleIDs []int64) error {
	rows, err := tx.Query(ctx, `
		SELECT hv.title_id, hv.recorded_at, hv.recorded_precision FROM home_videos hv JOIN titles t ON t.id = hv.title_id
		WHERE hv.title_id = ANY($1) AND hv.camera_named AND hv.kind = 'personal' AND hv.recorded_from = 'hand'
		  AND NOT ('name' = ANY(t.locked_fields))
		  AND (SELECT count(*) FROM versions v JOIN editions e ON e.id = v.edition_id WHERE e.title_id = t.id AND v.missing_since IS NULL) = 1`, titleIDs)
	if err != nil {
		return err
	}
	type named struct {
		id   int64
		name string
		year int
	}
	var out []named
	for rows.Next() {
		var id int64
		var at time.Time
		var precision string
		if err := rows.Scan(&id, &at, &precision); err != nil {
			rows.Close()
			return err
		}
		out = append(out, named{id, scan.RecordedName(at, precision), at.Year()})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, n := range out {
		if _, err := tx.Exec(ctx, `UPDATE titles SET name = $2,
			sort_name = CASE WHEN 'sort_name' = ANY(locked_fields) THEN sort_name ELSE lower($2) END,
			year = CASE WHEN 'year' = ANY(locked_fields) THEN year ELSE $3 END WHERE id = $1`, n.id, n.name, n.year); err != nil {
			return err
		}
	}
	return nil
}

// addHomeVideos fills in home video details on titles just read.
func (d *DB) addHomeVideos(ctx context.Context, ts []catalog.Title) error {
	var ids []int64
	at := map[int64]int{}
	for i, t := range ts {
		if catalog.HomeVideoKind(t.LibraryKind) {
			ids = append(ids, t.ID)
			at[t.ID] = i
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := d.Pool.Query(ctx, `
		SELECT title_id, recorded_at, recorded_precision, COALESCE(recorded_from, ''), latitude, longitude,
		       COALESCE(place, ''), COALESCE(region, ''), COALESCE(country, ''), COALESCE(camera, ''), folder, events_on
		FROM home_videos WHERE title_id = ANY($1)`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var h catalog.HomeVideo
		var place, region, country string
		var events bool
		if err := rows.Scan(&id, &h.RecordedAt, &h.RecordedPrecision, &h.RecordedFrom, &h.Latitude, &h.Longitude,
			&place, &region, &country, &h.Camera, &h.Folder, &events); err != nil {
			return err
		}
		if h.RecordedAt == nil {
			h.RecordedPrecision = ""
		}
		h.Place = places.Place{City: place, Region: region, Country: country}.Label()
		if events && h.Folder != "" {
			h.Event = path.Base(h.Folder)
		}
		ts[at[id]].HomeVideo = &h
	}
	return rows.Err()
}

// VideoEvents are a library's folders of videos the person may see, as
// events: the newest recorded first, then by name.
func (d *DB) VideoEvents(ctx context.Context, libraryID int64, f catalog.TitleFilter) ([]catalog.VideoEvent, error) {
	args := []any{libraryID}
	rows, err := d.Pool.Query(ctx, `
		SELECT hv.folder, count(*), min(hv.recorded_at), max(hv.recorded_at),
		       (array_agg(hv.title_id ORDER BY hv.recorded_at NULLS LAST, t.sort_name, t.id))[1],
		       (array_agg(hv.version_id ORDER BY hv.recorded_at NULLS LAST, t.sort_name, t.id))[1]
		FROM home_videos hv JOIN titles t ON t.id = hv.title_id
		WHERE hv.library_id = $1 AND hv.folder <> '' AND `+filtered(f, &args)+`
		GROUP BY hv.folder
		ORDER BY max(hv.recorded_at) DESC NULLS LAST, lower(hv.folder)`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (catalog.VideoEvent, error) {
		var e catalog.VideoEvent
		var vid *int64
		err := r.Scan(&e.Folder, &e.Count, &e.First, &e.Last, &e.TitleID, &vid)
		if vid != nil {
			e.PosterURL = "/api/versions/" + itoa(int(*vid)) + "/thumb"
		}
		e.Name = path.Base(e.Folder)
		if p := path.Dir(e.Folder); p != "." {
			e.Parent = strings.ReplaceAll(p, "/", " › ")
		}
		return e, err
	})
}

// EventTitles are one event's (folder's) videos the person may see,
// oldest recorded first.
func (d *DB) EventTitles(ctx context.Context, libraryID int64, folder string, f catalog.TitleFilter) ([]catalog.Title, error) {
	args := []any{libraryID, folder}
	ids, err := d.ids(ctx, `
		SELECT t.id FROM home_videos hv JOIN titles t ON t.id = hv.title_id
		WHERE hv.library_id = $1 AND hv.folder = $2 AND `+filtered(f, &args)+`
		ORDER BY hv.recorded_at NULLS LAST, lower(t.sort_name), t.id`, args...)
	if err != nil {
		return nil, err
	}
	return d.titlesInOrder(ctx, ids)
}

// EditVideos changes home videos' recorded dates and places (Home videos
// spec, decision 2); only titles in libraryIDs are touched. It returns how
// many there were.
func (d *DB) EditVideos(ctx context.Context, e catalog.VideoEdit, libraryIDs []int64) (int, error) {
	n := 0
	err := pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM home_videos WHERE title_id = ANY($1) AND library_id = ANY($2)`,
			e.TitleIDs, libraryIDs).Scan(&n); err != nil || n == 0 {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO video_edits (title_id)
			SELECT title_id FROM home_videos WHERE title_id = ANY($1) AND library_id = ANY($2)
			ON CONFLICT (title_id) DO NOTHING`, e.TitleIDs, libraryIDs); err != nil {
			return err
		}
		ids := `title_id = ANY($1) AND title_id IN (SELECT id FROM titles WHERE library_id = ANY($2))`
		var err error
		switch {
		case e.RecordedReset:
			_, err = tx.Exec(ctx, `UPDATE video_edits SET recorded_at = NULL, recorded_precision = 'time', updated_at = now() WHERE `+ids, e.TitleIDs, libraryIDs)
		case e.Recorded != nil:
			_, err = tx.Exec(ctx, `UPDATE video_edits SET recorded_at = $3, recorded_precision = $4, updated_at = now() WHERE `+ids,
				e.TitleIDs, libraryIDs, *e.Recorded, e.RecordedPrecision)
		}
		if err != nil {
			return err
		}
		switch {
		case e.PlaceReset:
			_, err = tx.Exec(ctx, `UPDATE video_edits SET place_set = false, latitude = NULL, longitude = NULL, place = NULL,
				region = NULL, country = NULL, country_code = NULL, updated_at = now() WHERE `+ids, e.TitleIDs, libraryIDs)
		case e.PlaceClear:
			_, err = tx.Exec(ctx, `UPDATE video_edits SET place_set = true, latitude = NULL, longitude = NULL, place = NULL,
				region = NULL, country = NULL, country_code = NULL, updated_at = now() WHERE `+ids, e.TitleIDs, libraryIDs)
		case e.Place != nil:
			pl := e.Place
			_, err = tx.Exec(ctx, `UPDATE video_edits SET place_set = true, latitude = $3, longitude = $4, place = NULLIF($5, ''),
				region = NULLIF($6, ''), country = NULLIF($7, ''), country_code = NULLIF($8, ''), updated_at = now() WHERE `+ids,
				e.TitleIDs, libraryIDs, pl.Lat, pl.Lon, pl.City, pl.Region, pl.Country, pl.CountryCode)
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM video_edits WHERE `+ids+` AND recorded_at IS NULL AND NOT place_set`, e.TitleIDs, libraryIDs); err != nil {
			return err
		}
		if e.RecordedReset {
			// Back to the file's date: a camera name follows it again.
			if err := renameByFileDate(ctx, tx, e.TitleIDs); err != nil {
				return err
			}
		}
		// The year follows the date.
		if _, err := tx.Exec(ctx, `UPDATE titles t SET year = EXTRACT(year FROM hv.recorded_at)::int FROM home_videos hv
			WHERE hv.title_id = t.id AND t.id = ANY($1) AND hv.recorded_at IS NOT NULL AND NOT ('year' = ANY(t.locked_fields))`, e.TitleIDs); err != nil {
			return err
		}
		return renameByDate(ctx, tx, e.TitleIDs)
	})
	return n, err
}

// renameByFileDate names camera-named videos after their file's date again
// (or the file name, with none), after a hand date is taken away.
func renameByFileDate(ctx context.Context, tx pgx.Tx, titleIDs []int64) error {
	rows, err := tx.Query(ctx, `
		SELECT hv.title_id, hv.recorded_at, hv.recorded_precision, v.path FROM home_videos hv JOIN titles t ON t.id = hv.title_id
		JOIN versions v ON v.id = hv.version_id
		WHERE hv.title_id = ANY($1) AND hv.camera_named AND hv.kind = 'personal' AND NOT ('name' = ANY(t.locked_fields))
		  AND (SELECT count(*) FROM versions x JOIN editions e ON e.id = x.edition_id WHERE e.title_id = t.id AND x.missing_since IS NULL) = 1`, titleIDs)
	if err != nil {
		return err
	}
	type named struct {
		id   int64
		name string
	}
	var out []named
	for rows.Next() {
		var id int64
		var at *time.Time
		var precision, p string
		if err := rows.Scan(&id, &at, &precision, &p); err != nil {
			rows.Close()
			return err
		}
		name := strings.TrimSuffix(path.Base(strings.ReplaceAll(p, "\\", "/")), path.Ext(p))
		if at != nil {
			name = scan.RecordedName(*at, precision)
		}
		out = append(out, named{id, name})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, n := range out {
		if _, err := tx.Exec(ctx, `UPDATE titles SET name = $2,
			sort_name = CASE WHEN 'sort_name' = ANY(locked_fields) THEN sort_name ELSE lower($2) END WHERE id = $1`, n.id, n.name); err != nil {
			return err
		}
	}
	return nil
}

// RecHomeVideos is one of a home video library's rows: RecThisDay
// (recorded on today's date in an earlier year, newest first), RecRecorded
// (newest recorded first).
func (d *DB) RecHomeVideos(ctx context.Context, libraryID int64, row string, limit int, f catalog.TitleFilter) ([]catalog.Title, error) {
	args := []any{libraryID, limit}
	var where, order string
	switch row {
	case catalog.RecThisDay:
		where = `hv.recorded_precision IN ('time', 'day') AND EXTRACT(month FROM hv.recorded_at) = EXTRACT(month FROM localtimestamp)
			AND EXTRACT(day FROM hv.recorded_at) = EXTRACT(day FROM localtimestamp) AND EXTRACT(year FROM hv.recorded_at) < EXTRACT(year FROM localtimestamp)`
		order = `hv.recorded_at DESC, t.id`
	case catalog.RecRecorded:
		where, order = `hv.recorded_at IS NOT NULL`, `hv.recorded_at DESC, t.id DESC`
	default:
		return nil, errors.New("unknown row " + row)
	}
	ids, err := d.ids(ctx, `SELECT t.id FROM home_videos hv JOIN titles t ON t.id = hv.title_id
		WHERE hv.library_id = $1 AND `+where+` AND `+filtered(f, &args)+` ORDER BY `+order+` LIMIT $2`, args...)
	if err != nil {
		return nil, err
	}
	return d.titlesInOrder(ctx, ids)
}
