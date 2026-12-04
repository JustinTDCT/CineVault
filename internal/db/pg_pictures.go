package db

import (
	"context"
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
		                          latitude, longitude, place, region, country, country_code)
		SELECT v.id, $3, NULLIF($4, 0), NULLIF($6, 0), $7, $8, NULLIF($9, ''), NULLIF($10, 0), $11, $12, $13, NULLIF($14, ''), $15, $16 FROM v
		ON CONFLICT (version_id) DO UPDATE SET format = EXCLUDED.format, width = EXCLUDED.width, height = EXCLUDED.height,
		    taken_at = EXCLUDED.taken_at, taken_from_file = EXCLUDED.taken_from_file, camera = EXCLUDED.camera,
		    orientation = EXCLUDED.orientation, latitude = EXCLUDED.latitude, longitude = EXCLUDED.longitude,
		    place = EXCLUDED.place, region = EXCLUDED.region, country = EXCLUDED.country, country_code = EXCLUDED.country_code`,
		filePath, name, p.Format, p.Width, p.Taken.Year(), p.Height, p.Taken, p.TakenFromFile, camera, p.Orientation,
		lat, lon, place, region, country, cc)
	return err
}

// PictureSorts are the ways a Pictures page can be sorted (and grouped).
var PictureSorts = map[string]string{
	"taken":  "p.taken_at %[1]s, v.id",
	"type":   "p.format %[2]s, p.taken_at %[1]s, v.id",
	"place":  "(p.place IS NULL), p.country %[2]s, p.region %[2]s, p.place %[2]s, p.taken_at %[1]s, v.id",
	"folder": "lower(t.file_title) %[2]s, v.id",
	"name":   "lower(t.name) %[2]s, v.id",
}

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
	where := `t.library_id = $1 AND t.media_type = 'picture' AND v.missing_since IS NULL AND ` + filtered(f, &args)
	var total int
	if err := d.Pool.QueryRow(ctx, `SELECT count(*) FROM titles t JOIN editions e ON e.title_id = t.id
		JOIN versions v ON v.edition_id = e.id JOIN picture_info p ON p.version_id = v.id WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, offset, limit)
	rows, err := d.Pool.Query(ctx, `
		SELECT t.id, v.id, t.name, COALESCE(t.file_title, ''), p.format, COALESCE(p.width, 0), COALESCE(p.height, 0), v.size_bytes,
		       p.taken_at, p.taken_from_file, COALESCE(p.camera, ''), COALESCE(p.orientation, 0), p.latitude, p.longitude,
		       COALESCE(p.place, ''), COALESCE(p.region, ''), COALESCE(p.country, '')
		FROM titles t JOIN editions e ON e.title_id = t.id JOIN versions v ON v.edition_id = e.id
		JOIN picture_info p ON p.version_id = v.id
		WHERE `+where+`
		ORDER BY `+fmt.Sprintf(order, dateDir, textDir)+`
		OFFSET $`+itoa(len(args)-1)+` LIMIT $`+itoa(len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (catalog.Picture, error) {
		var p catalog.Picture
		var rel, place, region, country string
		err := r.Scan(&p.TitleID, &p.VersionID, &p.Name, &rel, &p.Format, &p.Width, &p.Height, &p.SizeBytes,
			&p.TakenAt, &p.TakenFromFile, &p.Camera, &p.Orientation, &p.Latitude, &p.Longitude, &place, &region, &country)
		p.Folder = path.Dir(rel)
		if p.Folder == "." {
			p.Folder = ""
		}
		p.Place = places.Place{City: place, Region: region, Country: country}.Label()
		p.Group = pictureGroup(sort, p)
		return p, err
	})
	return out, total, err
}

func pictureGroup(sort string, p catalog.Picture) string {
	switch sort {
	case "taken":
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
		SELECT v.path, p.format, COALESCE(p.orientation, 0), t.library_id, t.id
		FROM versions v JOIN picture_info p ON p.version_id = v.id JOIN editions e ON e.id = v.edition_id JOIN titles t ON t.id = e.title_id
		WHERE v.id = $1`, versionID).Scan(&f.Path, &f.Format, &f.Orientation, &f.LibraryID, &f.TitleID)
	if err == pgx.ErrNoRows {
		return f, catalog.ErrNotFound
	}
	return f, err
}
