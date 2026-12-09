package db

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/JustinTDCT/CineVault/internal/analysis"
	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/mediainfo"
	"github.com/JustinTDCT/CineVault/internal/scan"
	"github.com/JustinTDCT/CineVault/internal/tmdb"
)

// The DB is the scanner's store.
var _ scan.Store = (*DB)(nil)

// CreateLibrary adds a library. A duplicate name returns catalog.ErrConflict.
// It takes the overlay layout a deleted library of its kind kept, if any.
func (d *DB) CreateLibrary(ctx context.Context, lib catalog.Library) (catalog.Library, error) {
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return lib, err
	}
	defer tx.Rollback(ctx)
	if lib.Kind == "" {
		lib.Kind = lib.MediaType
	}
	err = tx.QueryRow(ctx, sqlCreateLibrary, lib.Name, lib.MediaType, lib.Paths, lib.PreferLocalMetadata, lib.Kind).
		Scan(&lib.ID, &lib.CreatedAt, &lib.RetryNotFoundDays)
	lib.Analysis = analysis.Overrides{}
	lib.OnHome = !catalog.PrivateKind(lib.Kind)
	lib.VideoEvents, lib.VideoDates, lib.BookSeries = true, true, true
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" { // unique_violation
		return lib, catalog.ErrConflict
	}
	if err != nil {
		return lib, err
	}
	if err := takeKeptOverlays(ctx, tx, &lib); err != nil {
		return lib, err
	}
	return lib, tx.Commit(ctx)
}

// Libraries lists all libraries by name.
func (d *DB) Libraries(ctx context.Context) ([]catalog.Library, error) {
	rows, err := d.Pool.Query(ctx, sqlLibraries)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []catalog.Library{}
	for rows.Next() {
		var l catalog.Library
		if err := rows.Scan(&l.ID, &l.Name, &l.MediaType, &l.Paths, &l.CreatedAt, &l.PreferLocalMetadata, &l.PosterOverlays, &l.RetryNotFoundDays, &l.UnratedMinAge, &l.Analysis, &l.ScannedAt, &l.Kind, &l.OnHome, &l.SubtitleLanguages, &l.UploadFolder, &l.ReleasedDays, &l.VideoEvents, &l.VideoDates, &l.BookSeries); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// Library returns one library, or catalog.ErrNotFound.
func (d *DB) Library(ctx context.Context, id int64) (catalog.Library, error) {
	var l catalog.Library
	err := d.Pool.QueryRow(ctx, sqlLibrary, id).Scan(&l.ID, &l.Name, &l.MediaType, &l.Paths, &l.CreatedAt, &l.PreferLocalMetadata, &l.PosterOverlays, &l.RetryNotFoundDays, &l.UnratedMinAge, &l.Analysis, &l.ScannedAt, &l.Kind, &l.OnHome, &l.SubtitleLanguages, &l.UploadFolder, &l.ReleasedDays, &l.VideoEvents, &l.VideoDates, &l.BookSeries)
	if errors.Is(err, pgx.ErrNoRows) {
		return l, catalog.ErrNotFound
	}
	return l, err
}

// LibraryTitles returns every title in the library with its editions and versions.
func (d *DB) LibraryTitles(ctx context.Context, libraryID int64) ([]catalog.Title, error) {
	return d.queryTitles(ctx, sqlLibraryTitles, libraryID, catalog.Person(ctx))
}

func (d *DB) queryTitles(ctx context.Context, sql string, args ...any) ([]catalog.Title, error) {
	rows, err := d.Pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []catalog.Title{}
	var coverURL, posterOverride, backdropOverride string
	var preferLocal bool
	for rows.Next() {
		var t catalog.Title
		var e catalog.Edition
		var v catalog.Version
		var ec catalog.EditionCache
		var cacheSources, diffFull, cacheFacts, castJSON, creditsJSON, extraJSON, ratingsJSON []byte
		var p catalog.TitleProgress
		if err := rows.Scan(
			&t.ID, &t.LibraryID, &t.MediaType, &t.Name, &t.SortName, &t.Year, &t.TMDbID,
			&t.OriginalTitle, &t.Overview, &t.Tagline, &t.ReleaseDate, &t.RuntimeMinutes,
			&t.PosterPath, &t.BackdropPath, &t.IMDbID, &t.Genres, &t.Rating,
			&t.CollectionID, &t.CollectionName, &t.MatchStatus, &t.MatchError, &t.Artist,
			&t.Series, &t.SeriesIndex, &t.Narrator,
			&t.CoverVersionID, &t.TrackCount,
			&t.SeasonCount, &t.EpisodeCount,
			&t.CacheState, &t.CacheWithdrawn, &cacheSources,
			&e.ID, &e.EditionTypeID, &e.DisplayName, &e.ShortLabel, &e.RuntimeSeconds,
			&e.FromCache, &ec.Status, &ec.DisplayName, &ec.RuntimeMin, &ec.RuntimeSources,
			&ec.DifferenceShort, &diffFull, &ec.Confidence, &cacheFacts,
			&v.ID, &v.Path, &v.SizeBytes, &v.Label, &v.Container, &v.VideoCodec,
			&v.Width, &v.Height, &v.HDR, &v.AudioCodec, &v.AudioChannels,
			&v.DurationSeconds, &v.Bitrate, &v.EditionLocked, &v.Missing,
			&castJSON, &t.Directors, &t.AddedAt,
			&p.VersionID, &p.PositionSeconds, &p.Locator, &p.UpdatedAt, &p.DurationSeconds, &p.PageCount,
			&p.SeasonNumber, &p.EpisodeNumber, &p.EpisodeName,
			&t.MBID, &t.Album, &t.AlbumYear, &creditsJSON,
			&t.LockedFields, &t.Publisher, &coverURL, &preferLocal,
			&t.MBReleaseGroupID, &t.OLWorkID, &t.ComicVineID,
			&posterOverride, &backdropOverride,
			&t.ASIN, &t.ISBN, &t.GoogleBooksID, &t.MatchSource, &t.EpisodeOrder, &extraJSON, &ratingsJSON,
			&t.FileRating, &t.MinAge, &t.MinAgeSource, &t.LibraryMinAge, &v.Explicit, &v.FileAge, &t.LibraryKind,
		); err != nil {
			return nil, err
		}
		// Rows arrive grouped by title, then edition; fold them into a tree.
		if n := len(out); n == 0 || out[n-1].ID != t.ID {
			t.Editions = []catalog.Edition{}
			if t.Genres == nil {
				t.Genres = []string{}
			}
			if posterOverride != "" {
				// Art a person chose wins over everything.
				t.PosterURL, t.PosterCustom = posterOverride, true
			} else if t.PosterPath != "" {
				t.PosterURL = tmdb.ImageBaseURL + "w500" + t.PosterPath
			} else if coverURL != "" && !(preferLocal && t.CoverVersionID != 0) {
				// Art a lookup found; a library that prefers its files keeps
				// the file's own cover when there is one.
				t.PosterURL = coverURL
			}
			t.LockedFields, t.Locked = splitLocks(t.LockedFields)
			if backdropOverride != "" {
				t.BackdropURL, t.BackdropCustom = backdropOverride, true
			} else if t.BackdropPath != "" {
				t.BackdropURL = tmdb.ImageBaseURL + "w1280" + t.BackdropPath
			}
			t.Cast = castMembers(castJSON)
			if len(ratingsJSON) > 0 {
				_ = json.Unmarshal(ratingsJSON, &t.ContentRatings)
			}
			if len(extraJSON) > 0 {
				var x catalog.CacheExtra
				if json.Unmarshal(extraJSON, &x) == nil && !x.Empty() {
					t.CacheExtra = &x
				}
			}
			if len(creditsJSON) > 0 {
				var c catalog.TitleCredits
				if json.Unmarshal(creditsJSON, &c) == nil && c.Song != "" {
					t.Credits = &c
				}
			}
			if len(t.Directors) == 0 {
				t.Directors = nil
			}
			if p.VersionID != 0 {
				t.Progress = &p
			}
			if t.CacheState == "cached" && len(cacheSources) > 2 {
				t.CacheSources = json.RawMessage(cacheSources)
			}
			out = append(out, t)
		}
		title := &out[len(out)-1]
		if n := len(title.Editions); n == 0 || title.Editions[n-1].ID != e.ID {
			e.Versions = []catalog.Version{}
			if ec.Status != "" {
				if len(diffFull) > 2 {
					ec.DifferenceFull = json.RawMessage(diffFull)
				}
				if len(cacheFacts) > 2 {
					ec.Facts = json.RawMessage(cacheFacts)
				}
				e.Cache = &ec
			}
			title.Editions = append(title.Editions, e)
		}
		if v.ID != 0 {
			ed := &title.Editions[len(title.Editions)-1]
			ed.Versions = append(ed.Versions, v)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if err := d.addHomeVideos(ctx, out); err != nil {
		return nil, err
	}
	return out, d.addMarks(ctx, out)
}

// KnownVersions implements scan.Store.
func (d *DB) KnownVersions(ctx context.Context, libraryID int64) (map[string]scan.KnownVersion, error) {
	rows, err := d.Pool.Query(ctx, sqlKnownVersions, libraryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]scan.KnownVersion{}
	for rows.Next() {
		var k scan.KnownVersion
		var path string
		if err := rows.Scan(&k.ID, &path, &k.Size, &k.ReadVersion); err != nil {
			return nil, err
		}
		out[path] = k
	}
	return out, rows.Err()
}

// FindOrCreateTitle implements scan.Store.
func (d *DB) FindOrCreateTitle(ctx context.Context, libraryID int64, mediaType string, p scan.ParsedName) (int64, error) {
	var id int64
	err := d.Pool.QueryRow(ctx, sqlFindTitle, libraryID, p.Title, p.Year, p.Artist).Scan(&id)
	if err == nil {
		if p.TMDbID > 0 || p.IMDbID != "" || p.TVDBID > 0 {
			if _, err := d.Pool.Exec(ctx, sqlApplyHints, id, p.TMDbID, p.IMDbID, p.TVDBID); err != nil {
				return 0, err
			}
		}
		return id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, err
	}
	err = d.Pool.QueryRow(ctx, sqlInsertTitle, libraryID, mediaType, p.Title, p.SortName, p.Year, p.TMDbID, p.Artist,
		p.IMDbID, p.TVDBID).Scan(&id)
	return id, err
}

// FindOrCreateEdition implements scan.Store.
func (d *DB) FindOrCreateEdition(ctx context.Context, titleID int64, editionTypeID string, runtimeSeconds int) (int64, error) {
	var id int64
	err := d.Pool.QueryRow(ctx, sqlUpsertEdition, titleID, editionTypeID, runtimeSeconds).Scan(&id)
	return id, err
}

// UpsertVersion implements scan.Store.
func (d *DB) UpsertVersion(ctx context.Context, editionID int64, v scan.NewVersion) error {
	i := v.Info
	_, err := d.Pool.Exec(ctx, sqlUpsertVersion,
		editionID, v.Path, v.SizeBytes, v.Fingerprint, i.Label(), i.Container,
		i.VideoCodec, i.Width, i.Height, i.HDR, i.AudioCodec, i.AudioChannels,
		i.DurationSeconds, i.Bitrate, v.EpisodeID, v.LastEpisode, v.TrackID, v.PageCount, v.Explicit, v.FileAge, v.ReadVersion)
	if err != nil {
		return err
	}
	// A file a person filed by hand stays where they put it; the edition (and
	// a title) the scan made for it from its name is removed if it's empty.
	if _, err := d.Pool.Exec(ctx, sqlDropScanLeftovers, editionID, v.Path); err != nil {
		return err
	}
	// A file a deleted library kept things for gets them back.
	return d.restoreKept(ctx, editionID, v.Path, v.Fingerprint)
}

// FinishScan implements scan.Store: each file's inode, and when the
// library's scan ended.
func (d *DB) FinishScan(ctx context.Context, libraryID int64, inodes map[string]uint64) error {
	paths := make([]string, 0, len(inodes))
	nums := make([]*int64, 0, len(inodes))
	for p, n := range inodes {
		paths = append(paths, p)
		if n == 0 {
			nums = append(nums, nil)
		} else {
			v := int64(n) // bigint; the bits are what matter
			nums = append(nums, &v)
		}
	}
	return pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			UPDATE versions v SET inode = x.inode
			FROM unnest($1::text[], $2::bigint[]) AS x(path, inode)
			WHERE v.path = x.path AND v.inode IS DISTINCT FROM x.inode`, paths, nums); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE libraries SET scanned_at = now() WHERE id = $1`, libraryID)
		return err
	})
}

// sqlSpaceFiles is each present file once per library: two paths to one
// file (same inode and fingerprint) are one file.
const sqlSpaceFiles = `
	WITH f AS (
		SELECT t.library_id, t.id AS title_id, v.size_bytes,
		       CASE WHEN v.inode IS NOT NULL AND v.fingerprint IS NOT NULL
		            THEN v.inode::text || ':' || v.fingerprint ELSE 'v' || v.id::text END AS k
		FROM versions v JOIN editions e ON e.id = v.edition_id JOIN titles t ON t.id = e.title_id
		WHERE v.missing_since IS NULL
	), lf AS (
		SELECT library_id, k, max(size_bytes) AS size FROM f GROUP BY library_id, k
	)`

// SpaceUsed is each library's space as of its last scan, and the total
// with each file counted once.
func (d *DB) SpaceUsed(ctx context.Context) (catalog.SpaceUsed, error) {
	out := catalog.SpaceUsed{Libraries: []catalog.LibrarySpace{}}
	rows, err := d.Pool.Query(ctx, sqlSpaceFiles+`,
		shared AS (SELECT k FROM lf GROUP BY k HAVING count(*) > 1),
		titles AS (SELECT library_id, count(DISTINCT title_id) AS n FROM f GROUP BY library_id),
		sums AS (
			SELECT library_id, count(*) AS files, sum(size) AS bytes,
			       COALESCE(sum(size) FILTER (WHERE k IN (SELECT k FROM shared)), 0) AS shared
			FROM lf GROUP BY library_id)
		SELECT l.id, COALESCE(t.n, 0), COALESCE(s.files, 0), COALESCE(s.bytes, 0), COALESCE(s.shared, 0), l.scanned_at
		FROM libraries l LEFT JOIN titles t ON t.library_id = l.id LEFT JOIN sums s ON s.library_id = l.id
		ORDER BY l.id`)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var s catalog.LibrarySpace
		if err := rows.Scan(&s.LibraryID, &s.Titles, &s.Files, &s.Bytes, &s.SharedBytes, &s.ScannedAt); err != nil {
			rows.Close()
			return out, err
		}
		out.Libraries = append(out.Libraries, s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	err = d.Pool.QueryRow(ctx, sqlSpaceFiles+`
		SELECT count(*), COALESCE(sum(size), 0) FROM (SELECT k, max(size) AS size FROM lf GROUP BY k) one`).Scan(&out.Files, &out.Bytes)
	return out, err
}

// SetMissing implements scan.Store.
func (d *DB) SetMissing(ctx context.Context, ids []int64, missing bool) error {
	if len(ids) == 0 {
		return nil
	}
	q := sqlSetPresent
	if missing {
		q = sqlSetMissing
	}
	_, err := d.Pool.Exec(ctx, q, ids)
	return err
}

// Version returns one file by ID, or catalog.ErrNotFound.
func (d *DB) Version(ctx context.Context, id int64) (catalog.Version, error) {
	var v catalog.Version
	err := d.Pool.QueryRow(ctx, sqlVersion, id).Scan(
		&v.ID, &v.Path, &v.SizeBytes, &v.Label, &v.Container, &v.VideoCodec, &v.Width, &v.Height,
		&v.HDR, &v.AudioCodec, &v.AudioChannels, &v.DurationSeconds, &v.Bitrate, &v.EditionLocked, &v.Missing, &v.LastEpisode, &v.PageCount)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, catalog.ErrNotFound
	}
	return v, err
}

// FindOrCreateEpisode implements scan.Store.
func (d *DB) FindOrCreateEpisode(ctx context.Context, titleID int64, season, episode int, name string) (int64, error) {
	var id int64
	err := d.Pool.QueryRow(ctx, sqlFindOrCreateEpisode, titleID, season, episode, name).Scan(&id)
	return id, err
}

// TitleEpisodes returns a show's seasons and episodes with their files, or
// catalog.ErrNotFound when there's no such title.
func (d *DB) TitleEpisodes(ctx context.Context, titleID int64) ([]catalog.Season, error) {
	var exists bool
	if err := d.Pool.QueryRow(ctx, sqlTitleExists, titleID).Scan(&exists); err != nil {
		return nil, err
	}
	if !exists {
		return nil, catalog.ErrNotFound
	}
	rows, err := d.Pool.Query(ctx, sqlTitleEpisodes, titleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []catalog.Season{}
	for rows.Next() {
		var s catalog.Season
		var e catalog.Episode
		var v catalog.Version
		var poster, still string
		if err := rows.Scan(
			&s.Number, &s.Name, &s.Overview, &poster, &s.AirDate,
			&e.ID, &e.Number, &e.Name, &e.Overview, &e.AirDate, &e.RuntimeMinutes, &still, &e.Rating,
			&v.ID, &v.Path, &v.SizeBytes, &v.Label, &v.Container, &v.VideoCodec,
			&v.Width, &v.Height, &v.HDR, &v.AudioCodec, &v.AudioChannels,
			&v.DurationSeconds, &v.Bitrate, &v.EditionLocked, &v.Missing, &v.LastEpisode,
		); err != nil {
			return nil, err
		}
		// Rows arrive grouped by season, then episode; fold them into a tree.
		if n := len(out); n == 0 || out[n-1].Number != s.Number {
			if poster != "" {
				s.PosterURL = tmdb.ImageBaseURL + "w342" + poster
			}
			s.Episodes = []catalog.Episode{}
			out = append(out, s)
		}
		season := &out[len(out)-1]
		if n := len(season.Episodes); n == 0 || season.Episodes[n-1].ID != e.ID {
			e.Season = s.Number
			if strings.HasPrefix(still, "http") {
				e.StillURL = still // TheTVDB's images are full addresses
			} else if still != "" {
				e.StillURL = tmdb.ImageBaseURL + "w300" + still
			}
			e.Versions = []catalog.Version{}
			season.Episodes = append(season.Episodes, e)
		}
		if v.ID != 0 {
			ep := &season.Episodes[len(season.Episodes)-1]
			ep.Versions = append(ep.Versions, v)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	catalog.LinkMultiEpisodeFiles(out)
	return out, d.markEpisodesWatched(ctx, titleID, out)
}

// FindOrCreateTrack implements scan.Store.
func (d *DB) FindOrCreateTrack(ctx context.Context, titleID int64, disc, number int, name, artist string) (int64, error) {
	var id int64
	err := d.Pool.QueryRow(ctx, sqlFindTrackOtherDisc, titleID, disc, number, name).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, err
	}
	err = d.Pool.QueryRow(ctx, sqlFindOrCreateTrack, titleID, disc, number, name, artist).Scan(&id)
	return id, err
}

// SetGenres implements scan.Store.
func (d *DB) SetGenres(ctx context.Context, titleID int64, genres []string) error {
	_, err := d.Pool.Exec(ctx, sqlSetGenres, titleID, genres)
	return err
}

// AlbumTracks returns an album's tracks per edition, or catalog.ErrNotFound
// when there's no such title.
func (d *DB) AlbumTracks(ctx context.Context, titleID int64) ([]catalog.AlbumEdition, error) {
	var exists bool
	if err := d.Pool.QueryRow(ctx, sqlTitleExists, titleID).Scan(&exists); err != nil {
		return nil, err
	}
	if !exists {
		return nil, catalog.ErrNotFound
	}
	rows, err := d.Pool.Query(ctx, sqlAlbumTracks, titleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []catalog.AlbumEdition{}
	for rows.Next() {
		var editionID int64
		var tr catalog.Track
		var v catalog.Version
		if err := rows.Scan(&editionID, &tr.ID, &tr.Disc, &tr.Number, &tr.Name, &tr.Artist,
			&v.ID, &v.Path, &v.SizeBytes, &v.Label, &v.Container, &v.AudioCodec, &v.AudioChannels,
			&v.DurationSeconds, &v.Bitrate, &v.Missing, &v.PageCount, &v.Explicit, &v.FileAge,
			&tr.ReleaseDate, &tr.ReleasePrecision, &tr.ReleaseFrom); err != nil {
			return nil, err
		}
		if n := len(out); n == 0 || out[n-1].EditionID != editionID {
			out = append(out, catalog.AlbumEdition{EditionID: editionID, Tracks: []catalog.Track{}})
		}
		ed := &out[len(out)-1]
		if n := len(ed.Tracks); n == 0 || ed.Tracks[n-1].ID != tr.ID {
			tr.Versions = []catalog.Version{}
			ed.Tracks = append(ed.Tracks, tr)
		}
		t := &ed.Tracks[len(ed.Tracks)-1]
		t.Versions = append(t.Versions, v)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	return out, d.addChapters(ctx, out)
}

// addChapters fills in the chapter marks of every file in eds.
func (d *DB) addChapters(ctx context.Context, eds []catalog.AlbumEdition) error {
	byID := map[int64]*catalog.Version{}
	var ids []int64
	for ei := range eds {
		for ti := range eds[ei].Tracks {
			for vi := range eds[ei].Tracks[ti].Versions {
				v := &eds[ei].Tracks[ti].Versions[vi]
				byID[v.ID] = v
				ids = append(ids, v.ID)
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := d.Pool.Query(ctx, sqlVersionChapters, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var c catalog.Chapter
		if err := rows.Scan(&id, &c.Start, &c.End, &c.Name); err != nil {
			return err
		}
		if v := byID[id]; v != nil {
			v.Chapters = append(v.Chapters, c)
		}
	}
	return rows.Err()
}

// SetFileIDs implements scan.Store. A title not found (or held for review)
// is looked up again when its files bring an ID it didn't have.
func (d *DB) SetFileIDs(ctx context.Context, titleID int64, ids scan.FileIDs) error {
	_, err := d.Pool.Exec(ctx, `
		UPDATE titles SET
		    match_status = CASE WHEN match_status IN ('not_found', 'review')
		                          AND ((NULLIF($2, '') IS NOT NULL AND asin IS DISTINCT FROM $2)
		                            OR (NULLIF($3, '') IS NOT NULL AND isbn IS DISTINCT FROM $3)
		                            OR (NULLIF($4, '') IS NOT NULL AND hint_mb_release_group IS DISTINCT FROM $4)
		                            OR (NULLIF($5, '') IS NOT NULL AND hint_mb_release IS DISTINCT FROM $5)
		                            OR (NULLIF($6::integer, 0) IS NOT NULL AND hint_comicvine_volume IS DISTINCT FROM $6)
		                            OR (NULLIF($7::integer, 0) IS NOT NULL AND hint_comicvine_issue IS DISTINCT FROM $7))
		                        THEN 'unmatched' ELSE match_status END,
		    asin = COALESCE(NULLIF($2, ''), asin),
		    isbn = COALESCE(NULLIF($3, ''), isbn),
		    hint_mb_release_group = COALESCE(NULLIF($4, ''), hint_mb_release_group),
		    hint_mb_release = COALESCE(NULLIF($5, ''), hint_mb_release),
		    hint_comicvine_volume = COALESCE(NULLIF($6::integer, 0), hint_comicvine_volume),
		    hint_comicvine_issue = COALESCE(NULLIF($7::integer, 0), hint_comicvine_issue)
		WHERE id = $1`, titleID, ids.ASIN, ids.ISBN, ids.MBReleaseGroup, ids.MBRelease, ids.CVVolume, ids.CVIssue)
	return err
}

// SetBookInfo implements scan.Store.
func (d *DB) SetBookInfo(ctx context.Context, titleID int64, series string, index float64, narrator, overview string) error {
	_, err := d.Pool.Exec(ctx, sqlSetBookInfo, titleID, series, index, narrator, overview)
	return err
}

// SaveChapters implements scan.Store.
func (d *DB) SaveChapters(ctx context.Context, path string, chapters []mediainfo.Chapter) error {
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, sqlDeleteChapters, path); err != nil {
		return err
	}
	for i, c := range chapters {
		if _, err := tx.Exec(ctx, sqlInsertChapter, path, i, c.Start, c.End, c.Name); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// Progress returns where playback of a title stopped; ok is false when it
// hasn't been played.
func (d *DB) Progress(ctx context.Context, titleID int64) (catalog.Progress, bool, error) {
	var p catalog.Progress
	err := d.Pool.QueryRow(ctx, sqlGetProgress, titleID, catalog.Person(ctx)).Scan(&p.VersionID, &p.PositionSeconds, &p.Locator, &p.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, false, nil
	}
	return p, err == nil, err
}

// SaveProgress records where playback of a title stopped. It returns
// catalog.ErrNotFound when the file isn't one of the title's.
func (d *DB) SaveProgress(ctx context.Context, titleID int64, p catalog.Progress) (catalog.Progress, error) {
	who := catalog.Person(ctx)
	err := d.Pool.QueryRow(ctx, sqlSaveProgress, titleID, p.VersionID, p.PositionSeconds, p.Locator, who).Scan(&p.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, catalog.ErrNotFound
	}
	if err == nil && who != nil {
		_, err = d.Pool.Exec(ctx, sqlRecordPlay, *who, titleID, p.VersionID)
	}
	if err == nil {
		err = d.markFinished(ctx, titleID, p)
	}
	return p, err
}

// castMembers reads titles.cast_members, adding image URLs; nil when empty.
func castMembers(raw []byte) []catalog.CastMember {
	var stored []storedCast
	if len(raw) <= 2 || json.Unmarshal(raw, &stored) != nil {
		return nil
	}
	out := make([]catalog.CastMember, 0, len(stored))
	for _, c := range stored {
		m := catalog.CastMember{Name: c.Name, Character: c.Character}
		if c.ProfilePath != "" {
			m.ProfileURL = tmdb.ImageBaseURL + "w185" + c.ProfilePath
		}
		out = append(out, m)
	}
	return out
}
