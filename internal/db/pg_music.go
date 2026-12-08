package db

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// Music (Music spec): songs, song plays, and what an artist page shows.

// songCols picks one file per track: present, allowed (explicit), the
// highest bitrate.
const songFrom = `
	FROM tracks tr
	JOIN titles t ON t.id = tr.title_id
	JOIN libraries lib ON lib.id = t.library_id
	JOIN LATERAL (SELECT x.id, x.duration_seconds, x.added_at FROM versions x
	              WHERE x.track_id = tr.id AND x.missing_since IS NULL
	                AND (%EXPLICIT% OR NOT COALESCE(x.explicit, x.explicit_shared, false))
	              ORDER BY x.bitrate DESC NULLS LAST, x.id LIMIT 1) v ON true`

// songArtist is the song's artist: its own, else the album's.
const songArtist = `COALESCE(NULLIF(tr.artist, ''), t.artist, '')`

// Songs lists songs (and how many there are in all).
func (d *DB) Songs(ctx context.Context, q catalog.SongQuery) ([]catalog.Song, int, error) {
	var args []any
	arg := func(v any) string {
		args = append(args, v)
		return "$" + itoa(len(args))
	}
	where := []string{`t.media_type = 'music'`}
	if q.LibraryID > 0 {
		where = append(where, `t.library_id = `+arg(q.LibraryID))
	}
	if q.TitleID > 0 {
		where = append(where, `t.id = `+arg(q.TitleID))
	}
	if q.TrackIDs != nil {
		where = append(where, `tr.id = ANY(`+arg(q.TrackIDs)+`::bigint[])`)
	}
	if q.Artist != "" {
		a := arg(strings.ToLower(q.Artist))
		where = append(where, `(lower(t.artist) = `+a+` OR lower(tr.artist) = `+a+`)`)
	}
	if s := strings.TrimSpace(q.Search); s != "" {
		p := arg("%" + strings.ToLower(s) + "%")
		where = append(where, `(lower(tr.name) LIKE `+p+` OR lower(`+songArtist+`) LIKE `+p+` OR lower(t.name) LIKE `+p+`)`)
	}
	if a := accessWhere(q.Access, arg); a != "" {
		where = append(where, a)
	}
	user := arg(q.UserID)
	plays := `(SELECT count(*) FROM plays p JOIN versions pv ON pv.id = p.version_id
	           WHERE p.user_id = ` + user + ` AND pv.track_id = tr.id)`
	var order string
	switch q.Sort {
	case catalog.SongSortArtist:
		order = `lower(` + songArtist + `) %DIR%, lower(t.name), tr.disc_number, tr.track_number`
	case catalog.SongSortAlbum:
		order = `lower(t.name) %DIR%, tr.disc_number, tr.track_number`
	case catalog.SongSortYear:
		order = `COALESCE(t.year, 0) %DIR%, lower(t.name), tr.disc_number, tr.track_number`
	case catalog.SongSortAdded:
		order = `v.added_at %DIR%, tr.id`
	case catalog.SongSortLength:
		order = `v.duration_seconds %DIR% NULLS LAST, lower(tr.name)`
	case catalog.SongSortPlays:
		order = plays + ` %DIR%, lower(tr.name)`
	case catalog.SongSortRandom:
		order = `random()`
	case "track":
		order = `tr.disc_number %DIR%, tr.track_number = 0, tr.track_number %DIR%, lower(tr.name)`
	default:
		order = `lower(tr.name) %DIR%, lower(` + songArtist + `)`
	}
	dir := "ASC"
	if q.Desc {
		dir = "DESC"
	}
	order = strings.ReplaceAll(order, "%DIR%", dir)
	if q.TrackIDs != nil && q.Sort == "" {
		order = `array_position(` + arg(q.TrackIDs) + `::bigint[], tr.id)`
	}
	limit := q.Limit
	if limit <= 0 || limit > 1000 {
		limit = 1000
	}
	from := strings.Replace(songFrom, "%EXPLICIT%", arg(q.ExplicitOK)+"::boolean", 1)
	sql := `SELECT tr.id, v.id, t.id, t.library_id, tr.name, ` + songArtist + `, COALESCE(t.artist, ''), t.name,
		       COALESCE(t.year, 0), tr.disc_number, tr.track_number, COALESCE(v.duration_seconds, 0)::float8,
		       COALESCE(NULLIF(t.poster_override, ''),
		                CASE WHEN NOT lib.prefer_local_metadata THEN NULLIF(t.cover_url, '') END, ''),
		       ` + plays + `, v.added_at, count(*) OVER ()` + from + `
		WHERE ` + strings.Join(where, " AND ") + `
		ORDER BY ` + order + `
		LIMIT ` + arg(limit) + ` OFFSET ` + arg(max(q.Offset, 0))
	rows, err := d.Pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []catalog.Song{}
	total := 0
	for rows.Next() {
		var s catalog.Song
		if err := rows.Scan(&s.TrackID, &s.VersionID, &s.TitleID, &s.LibraryID, &s.Name, &s.Artist, &s.AlbumArtist, &s.Album,
			&s.Year, &s.Disc, &s.Number, &s.Seconds, &s.PosterURL, &s.Plays, &s.AddedAt, &total); err != nil {
			return nil, 0, err
		}
		out = append(out, s)
	}
	return out, total, rows.Err()
}

// RecordSongPlay counts a song play for a person: one row in plays with the
// song's album and file, and how long was listened.
func (d *DB) RecordSongPlay(ctx context.Context, userID, versionID int64, seconds float64) error {
	_, err := d.Pool.Exec(ctx, `
		INSERT INTO plays (title_id, title_name, version_id, user_id, viewer_name, source, seconds)
		SELECT t.id, t.name, v.id, u.id, u.name, CASE WHEN u.kind = 'guest' THEN 'guest' ELSE 'household' END, $3
		FROM versions v JOIN tracks tr ON tr.id = v.track_id JOIN titles t ON t.id = tr.title_id, users u
		WHERE v.id = $2 AND u.id = $1`, userID, versionID, seconds)
	return err
}

// ArtistAlbumIDs is an artist's own albums in a library (newest first),
// with their types, and the albums by others they appear on.
func (d *DB) ArtistAlbumIDs(ctx context.Context, libraryID int64, name string, f catalog.TitleFilter) (own []catalog.ArtistAlbum, appearsOn []int64, err error) {
	args := []any{libraryID, strings.ToLower(name)}
	arg := func(v any) string {
		args = append(args, v)
		return "$" + itoa(len(args))
	}
	access := accessWhere(f, arg)
	if access == "" {
		access = "true"
	}
	rows, err := d.Pool.Query(ctx, `
		SELECT t.id, COALESCE(t.release_type, ''),
		       (SELECT count(*) FROM tracks tr WHERE tr.title_id = t.id AND EXISTS (SELECT 1 FROM versions x WHERE x.track_id = tr.id AND x.missing_since IS NULL))
		FROM titles t
		WHERE t.library_id = $1 AND t.media_type = 'music' AND lower(t.artist) = $2 AND `+access+`
		ORDER BY COALESCE(t.year, 0) DESC, lower(t.name)`, args...)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var a catalog.ArtistAlbum
		if err := rows.Scan(&a.Title.ID, &a.ReleaseType, &a.Songs); err != nil {
			rows.Close()
			return nil, nil, err
		}
		own = append(own, a)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	// Appears on: songs credited to the artist (alone, or with "feat.",
	// "&", "," and the like) on someone else's album.
	appearsOn, err = d.ids(ctx, `
		SELECT t.id FROM titles t
		WHERE t.library_id = $1 AND t.media_type = 'music' AND lower(COALESCE(t.artist, '')) <> $2 AND `+access+`
		  AND EXISTS (SELECT 1 FROM tracks tr WHERE tr.title_id = t.id
		              AND (lower(tr.artist) = $2 OR lower(tr.artist) LIKE $2 || ' %' OR lower(tr.artist) LIKE '% ' || $2
		                   OR lower(tr.artist) LIKE '%, ' || $2 || '%' OR lower(tr.artist) LIKE '% ' || $2 || ' %'))
		ORDER BY COALESCE(t.year, 0) DESC, lower(t.name)`, args...)
	return own, appearsOn, err
}

// ArtistMBID is the MusicBrainz ID most of the artist's albums carry.
func (d *DB) ArtistMBID(ctx context.Context, name string) (string, error) {
	var id string
	err := d.Pool.QueryRow(ctx, `
		SELECT COALESCE((SELECT t.artist_mbid::text FROM titles t
		                 WHERE t.media_type = 'music' AND lower(t.artist) = $1 AND t.artist_mbid IS NOT NULL
		                 GROUP BY t.artist_mbid ORDER BY count(*) DESC LIMIT 1), '')`, strings.ToLower(name)).Scan(&id)
	return id, err
}

// AlbumsToFill are the artist's matched albums whose type isn't known.
func (d *DB) AlbumsToFill(ctx context.Context, name string) ([]catalog.AlbumToFill, error) {
	rows, err := d.Pool.Query(ctx, `
		SELECT id, mb_release_group_id FROM titles
		WHERE media_type = 'music' AND lower(artist) = $1 AND release_type IS NULL AND mb_release_group_id IS NOT NULL
		ORDER BY id`, strings.ToLower(name))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []catalog.AlbumToFill
	for rows.Next() {
		var a catalog.AlbumToFill
		if err := rows.Scan(&a.TitleID, &a.MBReleaseGroupID); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// SetAlbumType stores an album's type and artist ID (either may be "").
func (d *DB) SetAlbumType(ctx context.Context, titleID int64, releaseType, artistMBID string) error {
	_, err := d.Pool.Exec(ctx, `UPDATE titles SET release_type = COALESCE(NULLIF($2, ''), release_type, ''),
		artist_mbid = COALESCE(NULLIF($3, '')::uuid, artist_mbid) WHERE id = $1`, titleID, releaseType, artistMBID)
	return err
}

// ArtistFolders are the folders holding the artist's albums' folders: where
// an artist photo may be.
func (d *DB) ArtistFolders(ctx context.Context, name string) ([]string, error) {
	rows, err := d.Pool.Query(ctx, `
		SELECT DISTINCT ON (t.id) v.path FROM titles t
		JOIN editions e ON e.title_id = t.id JOIN versions v ON v.edition_id = e.id
		WHERE t.media_type = 'music' AND lower(t.artist) = $1 AND v.missing_since IS NULL
		ORDER BY t.id, v.id LIMIT 20`, strings.ToLower(name))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

const artistCols = `id, name, COALESCE(musicbrainz_id::text, ''), COALESCE(wikidata_id, ''), bio, bio_url,
	photo_from, photo_path, photo_url, looked_up_at, lookup_error`

func scanArtist(row pgx.Row) (catalog.ArtistInfo, error) {
	var a catalog.ArtistInfo
	err := row.Scan(&a.ID, &a.Name, &a.MBID, &a.Wikidata, &a.Bio, &a.BioURL, &a.PhotoFrom, &a.PhotoPath, &a.PhotoURL, &a.LookedUpAt, &a.LookupError)
	return a, err
}

// Artist returns what's known about an artist, making the row when there's
// none yet.
func (d *DB) Artist(ctx context.Context, name string) (catalog.ArtistInfo, error) {
	_, err := d.Pool.Exec(ctx, `INSERT INTO artists (name_key, name) VALUES (lower($1), $1) ON CONFLICT (name_key) DO NOTHING`, name)
	if err != nil {
		return catalog.ArtistInfo{}, err
	}
	return scanArtist(d.Pool.QueryRow(ctx, `SELECT `+artistCols+` FROM artists WHERE name_key = lower($1)`, name))
}

// ArtistByID returns an artist's row, or catalog.ErrNotFound.
func (d *DB) ArtistByID(ctx context.Context, id int64) (catalog.ArtistInfo, error) {
	a, err := scanArtist(d.Pool.QueryRow(ctx, `SELECT `+artistCols+` FROM artists WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return a, catalog.ErrNotFound
	}
	return a, err
}

// SaveArtist stores a look-up's result.
func (d *DB) SaveArtist(ctx context.Context, a catalog.ArtistInfo) error {
	_, err := d.Pool.Exec(ctx, `
		UPDATE artists SET musicbrainz_id = NULLIF($2, '')::uuid, wikidata_id = NULLIF($3, ''), bio = $4, bio_url = $5,
		       photo_from = $6, photo_path = $7, photo_url = $8, looked_up_at = now(), lookup_error = $9
		WHERE id = $1`, a.ID, a.MBID, a.Wikidata, a.Bio, a.BioURL, a.PhotoFrom, a.PhotoPath, a.PhotoURL, a.LookupError)
	return err
}
