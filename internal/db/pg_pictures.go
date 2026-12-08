package db

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/picture"
	"github.com/JustinTDCT/CineVault/internal/places"
)

// Pictures libraries (migration 0042): what each picture file says about
// itself, and the list a Pictures page shows, sorted and grouped by when,
// where, what type or which folder.

// SavePicture implements scan.PictureStore: the picture's details, the
// place nearest where it was taken (from the built-in GeoNames copy), and
// its title named after the file.
func (d *DB) SavePicture(ctx context.Context, filePath, name string, p picture.Info) error {
	var lat, lon *float64
	var place, region, country, cc *string
	if p.HasGPS {
		lat, lon = &p.Lat, &p.Lon
		if pl, ok := places.Near(p.Lat, p.Lon); ok {
			place, region, country, cc = &pl.City, &pl.Region, &pl.Country, &pl.CountryCode
		}
	}
	camera := p.Camera()
	_, err := d.Pool.Exec(ctx, `
		WITH v AS (SELECT v.id, e.title_id FROM versions v JOIN editions e ON e.id = v.edition_id WHERE v.path = $1),
		named AS (UPDATE titles t SET name = $2, year = $5 FROM v WHERE t.id = v.title_id)
		INSERT INTO picture_info (version_id, format, width, height, taken_at, taken_from_file, camera, orientation,
		                          latitude, longitude, place, region, country, country_code, video, raw)
		SELECT v.id, $3, NULLIF($4, 0), NULLIF($6, 0), $7, $8, NULLIF($9, ''), NULLIF($10, 0), $11, $12, $13, NULLIF($14, ''), $15, $16, $17, $18 FROM v
		ON CONFLICT (version_id) DO UPDATE SET format = EXCLUDED.format, width = EXCLUDED.width, height = EXCLUDED.height,
		    video = EXCLUDED.video, raw = EXCLUDED.raw,
		    taken_at = EXCLUDED.taken_at, taken_from_file = EXCLUDED.taken_from_file, camera = EXCLUDED.camera,
		    orientation = EXCLUDED.orientation, latitude = EXCLUDED.latitude, longitude = EXCLUDED.longitude,
		    place = EXCLUDED.place, region = EXCLUDED.region, country = EXCLUDED.country, country_code = EXCLUDED.country_code`,
		filePath, name, p.Format, p.Width, p.Taken.Year(), p.Height, p.Taken, p.TakenFromFile, camera, p.Orientation,
		lat, lon, place, region, country, cc, p.Video, p.Raw)
	return err
}

// PictureSorts are the ways a Pictures page can be sorted (and grouped).
var PictureSorts = map[string]string{
	"taken":  "taken %[1]s, vid",
	"type":   "format %[2]s, taken %[1]s, vid",
	"place":  "(place IS NULL), country %[2]s, region %[2]s, place %[2]s, taken %[1]s, vid",
	"folder": "lower(rel) %[2]s, vid",
	"name":   "lower(name) %[2]s, vid",
}

// picturesCTE is one row per picture (a title): the file shown (a JPEG or
// HEIC before a RAW, a photo before a Live Photo's clip), with what a
// person changed laid over what the file says (picture_edits).
const picturesCTE = `
	WITH pics AS (
		SELECT t.id AS title_id, x.vid, t.name, COALESCE(t.file_title, '') AS rel, x.format,
		       COALESCE(x.width, 0) AS width, COALESCE(x.height, 0) AS height, x.size_bytes,
		       COALESCE(pe.taken_at, x.taken_at) AS taken,
		       CASE WHEN pe.taken_at IS NOT NULL THEN false ELSE x.taken_from_file END AS from_file,
		       CASE WHEN pe.taken_at IS NOT NULL THEN pe.taken_precision ELSE 'time' END AS precision,
		       COALESCE(x.camera, '') AS camera, COALESCE(x.orientation, 0) AS orientation,
		       CASE WHEN pe.place_set THEN pe.latitude ELSE x.latitude END AS lat,
		       CASE WHEN pe.place_set THEN pe.longitude ELSE x.longitude END AS lon,
		       CASE WHEN pe.place_set THEN pe.place ELSE x.place END AS place,
		       CASE WHEN pe.place_set THEN pe.region ELSE x.region END AS region,
		       CASE WHEN pe.place_set THEN pe.country ELSE x.country END AS country,
		       x.video, COALESCE(x.duration_seconds, 0)::float8 AS seconds, COALESCE(pe.rotate, 0) AS rotate,
		       pe.title_id IS NOT NULL AS edited,
		       COALESCE((SELECT jsonb_agg(jsonb_build_object('version_id', ov.id, 'format', op.format, 'video', op.video) ORDER BY ov.id)
		                 FROM editions oe JOIN versions ov ON ov.edition_id = oe.id JOIN picture_info op ON op.version_id = ov.id
		                 WHERE oe.title_id = t.id AND ov.id <> x.vid AND ov.missing_since IS NULL), '[]'::jsonb) AS files
		FROM titles t
		JOIN LATERAL (SELECT v.id AS vid, v.size_bytes, v.duration_seconds, p.* FROM editions e
		              JOIN versions v ON v.edition_id = e.id JOIN picture_info p ON p.version_id = v.id
		              WHERE e.title_id = t.id AND v.missing_since IS NULL
		              ORDER BY p.raw, p.video, v.id LIMIT 1) x ON true
		LEFT JOIN picture_edits pe ON pe.title_id = t.id
		WHERE %s)`

// Pictures lists a Pictures library's pictures the person may see, sorted
// (newest first for dates unless asc), a page at a time, with how many
// there are.
func (d *DB) Pictures(ctx context.Context, libraryID int64, sort string, asc bool, offset, limit int, f catalog.TitleFilter) ([]catalog.Picture, int, error) {
	order, ok := PictureSorts[sort]
	if !ok {
		return nil, 0, fmt.Errorf("unknown sort %q", sort)
	}
	dateDir, textDir := "DESC", "ASC"
	if asc {
		dateDir = "ASC"
	} else if sort != "taken" {
		textDir = "ASC"
	}
	args := []any{libraryID}
	where := `t.library_id = $1 AND t.media_type = 'picture' AND ` + filtered(f, &args)
	cte := fmt.Sprintf(picturesCTE, where)
	var total int
	if err := d.Pool.QueryRow(ctx, cte+` SELECT count(*) FROM pics`, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	out, err := d.queryPictures(ctx, cte, args, "true", fmt.Sprintf(order, dateDir, textDir), offset, limit, sort)
	return out, total, err
}

// queryPictures reads pictures from a picturesCTE (cte, with its args),
// those matching where (over pics), in order, a page at a time; sort names
// the grouping.
func (d *DB) queryPictures(ctx context.Context, cte string, args []any, where, order string, offset, limit int, sort string) ([]catalog.Picture, error) {
	args = append(args, offset, limit)
	rows, err := d.Pool.Query(ctx, cte+`
		SELECT title_id, vid, name, rel, format, width, height, size_bytes, taken, from_file, camera, orientation, lat, lon,
		       COALESCE(place, ''), COALESCE(region, ''), COALESCE(country, ''), video, seconds, rotate, edited, precision, files
		FROM pics WHERE `+where+`
		ORDER BY `+order+`
		OFFSET $`+itoa(len(args)-1)+` LIMIT $`+itoa(len(args)), args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (catalog.Picture, error) {
		var p catalog.Picture
		var rel, place, region, country string
		var files []byte
		err := r.Scan(&p.TitleID, &p.VersionID, &p.Name, &rel, &p.Format, &p.Width, &p.Height, &p.SizeBytes,
			&p.TakenAt, &p.TakenFromFile, &p.Camera, &p.Orientation, &p.Latitude, &p.Longitude, &place, &region, &country,
			&p.Video, &p.DurationSeconds, &p.Rotate, &p.Edited, &p.TakenPrecision, &files)
		if err != nil {
			return p, err
		}
		_ = json.Unmarshal(files, &p.Files)
		if p.Rotate == 90 || p.Rotate == 270 {
			p.Width, p.Height = p.Height, p.Width
		}
		p.Folder = path.Dir(rel)
		if p.Folder == "." {
			p.Folder = ""
		}
		p.Place = places.Place{City: place, Region: region, Country: country}.Label()
		p.Group = pictureGroup(sort, p)
		return p, nil
	})
}

// PicturePoints are the library's geotagged pictures the person may see,
// for the map.
func (d *DB) PicturePoints(ctx context.Context, libraryID int64, f catalog.TitleFilter) ([]catalog.PicturePoint, error) {
	args := []any{libraryID}
	where := `t.library_id = $1 AND t.media_type = 'picture' AND ` + filtered(f, &args)
	rows, err := d.Pool.Query(ctx, fmt.Sprintf(picturesCTE, where)+`
		SELECT title_id, vid, lat, lon, name, taken, video, rotate FROM pics WHERE lat IS NOT NULL AND lon IS NOT NULL ORDER BY taken DESC LIMIT 50000`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (catalog.PicturePoint, error) {
		var p catalog.PicturePoint
		err := r.Scan(&p.TitleID, &p.VersionID, &p.Lat, &p.Lon, &p.Name, &p.TakenAt, &p.Video, &p.Rotate)
		return p, err
	})
}

// EditPictures changes pictures' dates, places and turns (Pictures spec,
// decision 3); only pictures in libraryIDs are touched. It returns how
// many changed.
func (d *DB) EditPictures(ctx context.Context, e catalog.PictureEdit, libraryIDs []int64) (int, error) {
	n := 0
	err := pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO picture_edits (title_id)
			SELECT t.id FROM titles t WHERE t.id = ANY($1) AND t.media_type = 'picture' AND t.library_id = ANY($2)
			ON CONFLICT (title_id) DO NOTHING`, e.TitleIDs, libraryIDs)
		if err != nil {
			return err
		}
		_ = tag
		ids := `title_id = ANY($1) AND title_id IN (SELECT id FROM titles WHERE library_id = ANY($2))`
		switch {
		case e.TakenReset:
			_, err = tx.Exec(ctx, `UPDATE picture_edits SET taken_at = NULL, taken_precision = 'time', updated_at = now() WHERE `+ids, e.TitleIDs, libraryIDs)
		case e.Taken != nil:
			_, err = tx.Exec(ctx, `UPDATE picture_edits SET taken_at = $3, taken_precision = $4, updated_at = now() WHERE `+ids,
				e.TitleIDs, libraryIDs, *e.Taken, e.TakenPrecision)
		}
		if err != nil {
			return err
		}
		switch {
		case e.PlaceReset:
			_, err = tx.Exec(ctx, `UPDATE picture_edits SET place_set = false, latitude = NULL, longitude = NULL, place = NULL,
				region = NULL, country = NULL, country_code = NULL, updated_at = now() WHERE `+ids, e.TitleIDs, libraryIDs)
		case e.PlaceClear:
			_, err = tx.Exec(ctx, `UPDATE picture_edits SET place_set = true, latitude = NULL, longitude = NULL, place = NULL,
				region = NULL, country = NULL, country_code = NULL, updated_at = now() WHERE `+ids, e.TitleIDs, libraryIDs)
		case e.Place != nil:
			pl := e.Place
			_, err = tx.Exec(ctx, `UPDATE picture_edits SET place_set = true, latitude = $3, longitude = $4, place = NULLIF($5, ''),
				region = NULLIF($6, ''), country = NULLIF($7, ''), country_code = NULLIF($8, ''), updated_at = now() WHERE `+ids,
				e.TitleIDs, libraryIDs, pl.Lat, pl.Lon, pl.City, pl.Region, pl.Country, pl.CountryCode)
		}
		if err != nil {
			return err
		}
		if e.Rotate != 0 {
			if _, err := tx.Exec(ctx, `UPDATE picture_edits SET rotate = (((rotate + $3) % 360) + 360) % 360, updated_at = now() WHERE `+ids,
				e.TitleIDs, libraryIDs, e.Rotate); err != nil {
				return err
			}
		}
		// An edit that's back to nothing goes.
		res, err := tx.Exec(ctx, `DELETE FROM picture_edits WHERE `+ids+` AND taken_at IS NULL AND NOT place_set AND rotate = 0`, e.TitleIDs, libraryIDs)
		if err != nil {
			return err
		}
		_ = res
		return tx.QueryRow(ctx, `SELECT count(*) FROM titles WHERE id = ANY($1) AND media_type = 'picture' AND library_id = ANY($2)`,
			e.TitleIDs, libraryIDs).Scan(&n)
	})
	return n, err
}

func pictureGroup(sort string, p catalog.Picture) string {
	switch sort {
	case "taken":
		if p.TakenPrecision == "year" {
			return p.TakenAt.Format("2006")
		}
		return p.TakenAt.Format("January 2006")
	case "type":
		return p.Format
	case "place":
		if p.Place == "" {
			if p.Latitude != nil {
				return "Away from any town"
			}
			return "No location in the file"
		}
		return p.Place
	case "folder":
		if p.Folder == "" {
			return "Top folder"
		}
		return p.Folder
	}
	if r := []rune(strings.ToUpper(p.Name)); len(r) > 0 && r[0] >= 'A' && r[0] <= 'Z' {
		return string(r[0])
	}
	return "#"
}

// PictureFile finds a picture's file by its version ID.
func (d *DB) PictureFile(ctx context.Context, versionID int64) (catalog.PictureFile, error) {
	var f catalog.PictureFile
	err := d.Pool.QueryRow(ctx, `
		SELECT v.path, p.format, COALESCE(p.orientation, 0), t.library_id, t.id, COALESCE(pe.rotate, 0), p.video
		FROM versions v JOIN picture_info p ON p.version_id = v.id JOIN editions e ON e.id = v.edition_id JOIN titles t ON t.id = e.title_id
		LEFT JOIN picture_edits pe ON pe.title_id = t.id
		WHERE v.id = $1`, versionID).Scan(&f.Path, &f.Format, &f.Orientation, &f.LibraryID, &f.TitleID, &f.Rotate, &f.Video)
	if err == pgx.ErrNoRows {
		return f, catalog.ErrNotFound
	}
	return f, err
}
