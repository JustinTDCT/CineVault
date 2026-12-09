package db

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/scan"
)

// itemLock in locked_fields locks the whole title.
const itemLock = "*"

// splitLocks separates the whole-title lock from the field locks.
func splitLocks(stored []string) (fields []string, locked bool) {
	fields = []string{}
	for _, f := range stored {
		if f == itemLock {
			locked = true
		} else {
			fields = append(fields, f)
		}
	}
	return fields, locked
}

// EditTitle saves a person's edit of a title's details and locks every field
// it changes. It returns catalog.ErrNotFound for an unknown title.
func (d *DB) EditTitle(ctx context.Context, id int64, e catalog.TitleEdit) error {
	var sets []string
	var args []any
	// Empty, not nil: a nil list reaches SQL as NULL, and nothing equals NULL.
	locks, unlock := []string{}, []string{}
	add := func(field, assignment string, v any) {
		args = append(args, v)
		sets = append(sets, strings.ReplaceAll(assignment, "?", "$"+itoa(len(args)+1)))
		if !slices.Contains(locks, field) {
			locks = append(locks, field)
		}
	}
	if e.Name != nil {
		name := strings.TrimSpace(*e.Name)
		add(catalog.FieldName, "name = ?", name)
		if e.SortName == nil {
			// A sort title set by hand stays; otherwise it follows the name.
			args = append(args, scan.SortName(name))
			sets = append(sets, "sort_name = CASE WHEN 'sort_name' = ANY(locked_fields) THEN sort_name ELSE $"+itoa(len(args)+1)+" END")
		}
	}
	if e.SortName != nil {
		// Kept as typed ("SW11 Star Wars"); lists sort it ignoring case.
		sort := strings.TrimSpace(*e.SortName)
		if sort == "" {
			// Back to sorting by the name.
			name := ""
			if e.Name != nil {
				name = strings.TrimSpace(*e.Name)
			} else if err := d.Pool.QueryRow(ctx, `SELECT name FROM titles WHERE id = $1`, id).Scan(&name); errors.Is(err, pgx.ErrNoRows) {
				return catalog.ErrNotFound
			} else if err != nil {
				return err
			}
			args = append(args, scan.SortName(name))
			sets = append(sets, "sort_name = $"+itoa(len(args)+1))
			unlock = append(unlock, catalog.FieldSortName)
		} else {
			add(catalog.FieldSortName, "sort_name = ?", sort)
		}
	}
	if e.OriginalTitle != nil {
		add(catalog.FieldOriginalTitle, "original_title = NULLIF(?, '')", strings.TrimSpace(*e.OriginalTitle))
	}
	if e.Tagline != nil {
		add(catalog.FieldTagline, "tagline = NULLIF(?, '')", strings.TrimSpace(*e.Tagline))
	}
	if e.Directors != nil {
		add(catalog.FieldDirectors, "directors = ?::text[]", cleanList(*e.Directors))
	}
	if e.Year != nil {
		add(catalog.FieldYear, "year = NULLIF(?::integer, 0)", *e.Year)
	}
	if e.Artist != nil {
		add(catalog.FieldArtist, "artist = NULLIF(?, '')", strings.TrimSpace(*e.Artist))
	}
	if e.Overview != nil {
		add(catalog.FieldOverview, "overview = NULLIF(?, '')", strings.TrimSpace(*e.Overview))
	}
	if e.Genres != nil {
		add(catalog.FieldGenres, "genres = ?::text[]", cleanList(*e.Genres))
	}
	if e.Series != nil {
		add(catalog.FieldSeries, "series = NULLIF(?, '')", strings.TrimSpace(*e.Series))
	}
	if e.SeriesIndex != nil {
		add(catalog.FieldSeriesIndex, "series_index = NULLIF(?::numeric, 0)", *e.SeriesIndex)
	}
	if e.Narrator != nil {
		add(catalog.FieldNarrator, "narrator = NULLIF(?, '')", strings.TrimSpace(*e.Narrator))
	}
	if e.Publisher != nil {
		add(catalog.FieldPublisher, "publisher = NULLIF(?, '')", strings.TrimSpace(*e.Publisher))
	}
	if e.ContentRating != nil && e.ContentRatingRegion != "" {
		// Replaces the region's rating in the list (or takes it away), and
		// locks it: lookups and the cache leave it alone from now on.
		rating, region := strings.TrimSpace(*e.ContentRating), strings.ToUpper(strings.TrimSpace(e.ContentRatingRegion))
		args = append(args, region, rating)
		r, rt := "$"+itoa(len(args)), "$"+itoa(len(args)+1)
		sets = append(sets, `content_ratings = COALESCE((SELECT jsonb_agg(x) FROM jsonb_array_elements(COALESCE(content_ratings, '[]'::jsonb)) x
			WHERE upper(x->>'country') <> `+r+`::text), '[]'::jsonb) ||
			CASE WHEN `+rt+`::text <> '' THEN jsonb_build_array(jsonb_build_object('country', `+r+`::text, 'rating', `+rt+`::text)) ELSE '[]'::jsonb END`)
		if !slices.Contains(locks, catalog.FieldContentRating) {
			locks = append(locks, catalog.FieldContentRating)
		}
	}
	if len(sets) == 0 {
		return d.titleExists(ctx, id)
	}
	args = append(args, locks, unlock)
	sql := "UPDATE titles SET " + strings.Join(sets, ", ") +
		", locked_fields = ARRAY(SELECT DISTINCT f FROM unnest(locked_fields || $" + itoa(len(args)) + "::text[]) f" +
		" WHERE NOT f = ANY($" + itoa(len(args)+1) + "::text[]) ORDER BY 1)" +
		", updated_at = now() WHERE id = $1"
	tag, err := d.Pool.Exec(ctx, sql, append([]any{id}, args...)...)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return catalog.ErrNotFound
	}
	return nil
}

// cleanList trims a list's items and drops empty and repeated ones.
func cleanList(in []string) []string {
	out := []string{}
	for _, x := range in {
		if x = strings.TrimSpace(x); x != "" && !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}

// SetTitleLocks replaces a title's locks: the whole-title lock and the
// fields kept as edited. Unlocking a field lets the next lookup change it.
func (d *DB) SetTitleLocks(ctx context.Context, id int64, l catalog.TitleLocks) (catalog.TitleLocks, error) {
	stored := []string{}
	for _, f := range l.Fields {
		if f = strings.TrimSpace(f); f != "" && f != itemLock && !slices.Contains(stored, f) {
			stored = append(stored, f)
		}
	}
	slices.Sort(stored)
	if l.Locked {
		stored = append([]string{itemLock}, stored...)
	}
	tag, err := d.Pool.Exec(ctx, `UPDATE titles SET locked_fields = $2::text[], updated_at = now() WHERE id = $1`, id, stored)
	if err != nil {
		return l, err
	}
	if tag.RowsAffected() == 0 {
		return l, catalog.ErrNotFound
	}
	fields, locked := splitLocks(stored)
	return catalog.TitleLocks{Locked: locked, Fields: fields}, nil
}

// SetLibraryFolders renames a library and sets its folders. A name another
// library has returns catalog.ErrConflict.
func (d *DB) SetLibraryFolders(ctx context.Context, libraryID int64, name string, paths []string) (catalog.Library, error) {
	tag, err := d.Pool.Exec(ctx, `UPDATE libraries SET name = $2, paths = $3 WHERE id = $1`, libraryID, name, paths)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" { // unique_violation
		return catalog.Library{}, catalog.ErrConflict
	}
	if err != nil {
		return catalog.Library{}, err
	}
	if tag.RowsAffected() == 0 {
		return catalog.Library{}, catalog.ErrNotFound
	}
	return d.Library(ctx, libraryID)
}

// SetPreferLocalMetadata sets a library's choice of its files' metadata over
// lookups.
func (d *DB) SetPreferLocalMetadata(ctx context.Context, libraryID int64, prefer bool) (catalog.Library, error) {
	tag, err := d.Pool.Exec(ctx, `UPDATE libraries SET prefer_local_metadata = $2 WHERE id = $1`, libraryID, prefer)
	if err != nil {
		return catalog.Library{}, err
	}
	if tag.RowsAffected() == 0 {
		return catalog.Library{}, catalog.ErrNotFound
	}
	return d.Library(ctx, libraryID)
}

// SetLibrarySubtitleLanguages sets a library's subtitle languages; nil
// uses the server's.
func (d *DB) SetLibrarySubtitleLanguages(ctx context.Context, libraryID int64, langs []string) (catalog.Library, error) {
	tag, err := d.Pool.Exec(ctx, `UPDATE libraries SET subtitle_languages = $2 WHERE id = $1`, libraryID, langs)
	if err != nil {
		return catalog.Library{}, err
	}
	if tag.RowsAffected() == 0 {
		return catalog.Library{}, catalog.ErrNotFound
	}
	return d.Library(ctx, libraryID)
}

// SetLibraryOnHome sets whether a library's titles show in Home's Spotlight
// and Recently added.
func (d *DB) SetLibraryOnHome(ctx context.Context, libraryID int64, on bool) (catalog.Library, error) {
	tag, err := d.Pool.Exec(ctx, `UPDATE libraries SET on_home = $2 WHERE id = $1`, libraryID, on)
	if err != nil {
		return catalog.Library{}, err
	}
	if tag.RowsAffected() == 0 {
		return catalog.Library{}, catalog.ErrNotFound
	}
	return d.Library(ctx, libraryID)
}

// SetUnratedMinAge sets what a library's titles with no rating count as (0
// all ages, 13 for 13+); nil hides them from accounts with an age limit.
func (d *DB) SetUnratedMinAge(ctx context.Context, libraryID int64, age *int) (catalog.Library, error) {
	tag, err := d.Pool.Exec(ctx, `UPDATE libraries SET unrated_min_age = $2 WHERE id = $1`, libraryID, age)
	if err != nil {
		return catalog.Library{}, err
	}
	if tag.RowsAffected() == 0 {
		return catalog.Library{}, catalog.ErrNotFound
	}
	return d.Library(ctx, libraryID)
}

// SetLibraryAnalysis changes which analysis tasks a library turns on or
// off itself: true or false sets a task, nil makes it follow the server.
func (d *DB) SetLibraryAnalysis(ctx context.Context, libraryID int64, set map[string]*bool) (catalog.Library, error) {
	on := map[string]bool{}
	var follow []string
	for id, v := range set {
		if v == nil {
			follow = append(follow, id)
		} else {
			on[id] = *v
		}
	}
	tag, err := d.Pool.Exec(ctx, `UPDATE libraries SET analysis = (analysis || $2::jsonb) - COALESCE($3::text[], '{}') WHERE id = $1`,
		libraryID, on, follow)
	if err != nil {
		return catalog.Library{}, err
	}
	if tag.RowsAffected() == 0 {
		return catalog.Library{}, catalog.ErrNotFound
	}
	return d.Library(ctx, libraryID)
}

// SetRetryNotFoundDays sets how often a library's titles that weren't found
// are looked up again (0 never).
func (d *DB) SetRetryNotFoundDays(ctx context.Context, libraryID int64, days int) (catalog.Library, error) {
	tag, err := d.Pool.Exec(ctx, `UPDATE libraries SET retry_not_found_days = $2 WHERE id = $1`, libraryID, days)
	if err != nil {
		return catalog.Library{}, err
	}
	if tag.RowsAffected() == 0 {
		return catalog.Library{}, catalog.ErrNotFound
	}
	return d.Library(ctx, libraryID)
}

// LibrariesDueForRetry lists libraries whose "not found" titles are due to
// be looked up again.
func (d *DB) LibrariesDueForRetry(ctx context.Context) ([]catalog.Library, error) {
	rows, err := d.Pool.Query(ctx, `SELECT id FROM libraries
		WHERE retry_not_found_days > 0
		  AND (not_found_retried_at IS NULL OR not_found_retried_at < now() - make_interval(days => retry_not_found_days))
		ORDER BY id`)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	out := make([]catalog.Library, 0, len(ids))
	for _, id := range ids {
		l, err := d.Library(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, nil
}

// RetryNotFound sends a library's titles that weren't found, and weren't
// looked up in the last days, back to be matched; it returns how many.
func (d *DB) RetryNotFound(ctx context.Context, libraryID int64, days int) (int, error) {
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE titles SET match_status = 'unmatched'
		WHERE library_id = $1 AND match_status = 'not_found' AND NOT '*' = ANY(locked_fields)
		  AND COALESCE(match_checked_at, updated_at) < now() - make_interval(days => $2)`, libraryID, days)
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE libraries SET not_found_retried_at = now() WHERE id = $1`, libraryID); err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), tx.Commit(ctx)
}

// SetPosterOverlays saves a library's poster overlay layout (JSON, already
// checked); nil goes back to the default for its kind.
func (d *DB) SetPosterOverlays(ctx context.Context, libraryID int64, layout []byte) (catalog.Library, error) {
	var v any
	if layout != nil {
		v = string(layout)
	}
	tag, err := d.Pool.Exec(ctx, `UPDATE libraries SET poster_overlays = $2::jsonb WHERE id = $1`, libraryID, v)
	if err != nil {
		return catalog.Library{}, err
	}
	if tag.RowsAffected() == 0 {
		return catalog.Library{}, catalog.ErrNotFound
	}
	return d.Library(ctx, libraryID)
}

func (d *DB) titleExists(ctx context.Context, id int64) error {
	var ok bool
	if err := d.Pool.QueryRow(ctx, sqlTitleExists, id).Scan(&ok); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if !ok {
		return catalog.ErrNotFound
	}
	return nil
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

// SetLibraryUploadFolder sets where camera uploads into a Pictures library
// go ("" none).
func (d *DB) SetLibraryUploadFolder(ctx context.Context, libraryID int64, folder string) (catalog.Library, error) {
	if folder == "." {
		folder = ""
	}
	if _, err := d.Pool.Exec(ctx, `UPDATE libraries SET upload_folder = NULLIF($2, '') WHERE id = $1`, libraryID, folder); err != nil {
		return catalog.Library{}, err
	}
	return d.Library(ctx, libraryID)
}

// SetLibraryBookSeries turns a book or audiobook library's Series tab on
// or off.
func (d *DB) SetLibraryBookSeries(ctx context.Context, libraryID int64, on bool) (catalog.Library, error) {
	tag, err := d.Pool.Exec(ctx, `UPDATE libraries SET book_series = $2 WHERE id = $1`, libraryID, on)
	if err != nil {
		return catalog.Library{}, err
	}
	if tag.RowsAffected() == 0 {
		return catalog.Library{}, catalog.ErrNotFound
	}
	return d.Library(ctx, libraryID)
}

// SetLibraryVideoSwitches turns a personal or adult clip library's events
// and recorded-on dates on or off (nil leaves one as it is).
func (d *DB) SetLibraryVideoSwitches(ctx context.Context, libraryID int64, events, dates *bool) (catalog.Library, error) {
	err := pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		var changed bool
		if err := tx.QueryRow(ctx, `UPDATE libraries l SET video_events = COALESCE($2, l.video_events), video_dates = COALESCE($3, l.video_dates)
			FROM libraries o WHERE l.id = $1 AND o.id = l.id RETURNING o.video_dates IS DISTINCT FROM l.video_dates`,
			libraryID, events, dates).Scan(&changed); err != nil {
			return err
		}
		if !changed {
			return nil
		}
		// Camera-named videos are named by date only when dates are on: the
		// next scan reads the library's files again to rename them.
		_, err := tx.Exec(ctx, `UPDATE versions v SET read_version = 0 FROM editions e JOIN titles t ON t.id = e.title_id
			WHERE v.edition_id = e.id AND t.library_id = $1`, libraryID)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return catalog.Library{}, catalog.ErrNotFound
	}
	if err != nil {
		return catalog.Library{}, err
	}
	return d.Library(ctx, libraryID)
}

// SetLibraryReleasedDays sets how far back "Recently released" reaches (0:
// the default).
func (d *DB) SetLibraryReleasedDays(ctx context.Context, libraryID int64, days int) (catalog.Library, error) {
	if _, err := d.Pool.Exec(ctx, `UPDATE libraries SET released_days = NULLIF($2, 0) WHERE id = $1`, libraryID, days); err != nil {
		return catalog.Library{}, err
	}
	return d.Library(ctx, libraryID)
}
