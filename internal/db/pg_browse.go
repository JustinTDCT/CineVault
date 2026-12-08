package db

import (
	"context"
	"fmt"
	"strings"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// Browsing a library a page at a time, from a letter on (as Jellyfin's
// A–Z picker does), so a library of thousands never loads all at once.
//
// Sorted by title, a library grouped by artist sorts by artist, then title,
// and its letter is the artist's; any other sorts by its sort name. Titles
// that don't start with A–Z come first, under "#". Other sorts (date added,
// release date, year, rating, runtime) put titles without a value last.
// Filters (genres, age ratings, years) apply to every sort and to the
// letter counts.

func browseKey(byArtist bool) string {
	if byArtist {
		return `lower(COALESCE(NULLIF(t.artist, ''), 'unknown artist'))`
	}
	return `lower(t.sort_name)`
}

func browseLetter(key string) string {
	return `(CASE WHEN upper(left(` + key + `, 1)) COLLATE "C" BETWEEN 'A' AND 'Z' THEN upper(left(` + key + `, 1)) ELSE '#' END) COLLATE "C"`
}

// ageLabel is catalog.AgeLabel in SQL: "All ages", "13+", or NULL.
func ageLabel(age string) string {
	return `(CASE WHEN ` + age + ` = 0 THEN 'All ages' WHEN ` + age + ` > 0 THEN (` + age + `)::text || '+' END)`
}

// fileRatingExpr is what a title's files say (catalog.Title.FileRating):
// music and music videos "Explicit" when every file is explicit, songs "All
// ages" when every one is clean; books and comics the highest age inside
// their files; NULL when they say nothing.
const fileRatingExpr = `(CASE
	WHEN t.media_type IN ('music', 'musicvideo') THEN (
		SELECT CASE WHEN count(*) > 0 AND bool_and(COALESCE(fx.explicit, fx.explicit_shared) IS TRUE) THEN 'Explicit'
		            WHEN t.media_type = 'music' AND count(*) > 0 AND bool_and(COALESCE(fx.explicit, fx.explicit_shared) IS FALSE) THEN 'All ages' END
		FROM versions fx JOIN editions fe ON fe.id = fx.edition_id
		WHERE fe.title_id = t.id AND fx.missing_since IS NULL)
	WHEN t.media_type IN ('book', 'audiobook', 'comic') THEN (
		SELECT ` + `(CASE WHEN max(fx.file_age) = 0 THEN 'All ages' WHEN max(fx.file_age) > 0 THEN max(fx.file_age)::text || '+' END)` + `
		FROM versions fx JOIN editions fe ON fe.id = fx.edition_id
		WHERE fe.title_id = t.id AND fx.missing_since IS NULL)
	END)`

// ratingExpr is a title's age rating in the region ($region), in
// catalog.EffectiveRating's order: 18+ in an adult library; one set by hand; the cache's
// certificates for a subscriber ($sub), else TMDb's; what its files say;
// the cache's age (a subscriber's); its metadata sources' age; its
// library's "titles with no rating count as"; ” for none.
func ratingExpr(region, sub string) string {
	return `CASE WHEN (SELECT al.kind IN ('adult_clip', 'adult_movie') FROM libraries al WHERE al.id = t.library_id)
		THEN ` + ageLabel(`18`) + ` ELSE COALESCE((SELECT NULLIF(r->>'rating', '') FROM jsonb_array_elements(
		CASE WHEN ` + sub + ` AND NOT ('content_rating' = ANY(t.locked_fields))
		          AND jsonb_typeof(t.cache_extra->'content_ratings') = 'array'
		          AND jsonb_array_length(t.cache_extra->'content_ratings') > 0
		     THEN t.cache_extra->'content_ratings' ELSE COALESCE(t.content_ratings, '[]'::jsonb) END) r
		WHERE upper(r->>'country') = ` + region + ` LIMIT 1),
		` + fileRatingExpr + `,
		CASE WHEN ` + sub + ` AND jsonb_typeof(t.cache_extra->'min_age') = 'number'
		     THEN ` + ageLabel(`(t.cache_extra->>'min_age')::int`) + ` END,
		` + ageLabel(`t.min_age`) + `,
		(SELECT ` + ageLabel(`ul.unrated_min_age`) + ` FROM libraries ul WHERE ul.id = t.library_id),
		'') END`
}

// accessWhere is the condition that leaves out what a viewer may not see:
// hidden libraries, and with an age limit, titles rated above it or unrated
// (unless allowed). It appends its arguments with arg; "" when nothing is
// left out.
func accessWhere(f catalog.TitleFilter, arg func(any) string) string {
	var where []string
	if len(f.Hidden) > 0 {
		where = append(where, `NOT (t.library_id = ANY(`+arg(f.Hidden)+`::bigint[]))`)
	}
	if f.Limited {
		allowed := f.Allowed
		if allowed == nil {
			allowed = []string{}
		}
		r := ratingExpr(arg(strings.ToUpper(f.Region))+"::text", arg(f.Subscribed)+"::boolean")
		where = append(where, `(`+r+` = ANY(`+arg(allowed)+`::text[]) OR (`+r+` = '' AND `+arg(f.AllowUnrated)+`::boolean))`)
	}
	return strings.Join(where, " AND ")
}

// addedExpr is when a title's newest file was added (as the title list says).
const addedExpr = `COALESCE((SELECT max(x.added_at) FROM versions x JOIN editions xe ON xe.id = x.edition_id
	WHERE xe.title_id = t.id AND x.missing_since IS NULL), t.created_at)`

// sortExpr is the ORDER BY value of a sort other than title.
func sortExpr(sort string) string {
	switch sort {
	case catalog.SortAdded:
		return addedExpr
	case catalog.SortReleased:
		return `COALESCE(t.release_date, make_date(t.year, 1, 1))`
	case catalog.SortYear:
		return `t.year`
	case catalog.SortRating:
		return `t.rating`
	case catalog.SortRuntime:
		return `t.runtime_minutes`
	case catalog.SortRecorded:
		return `(SELECT hv.recorded_at FROM home_videos hv WHERE hv.title_id = t.id)`
	}
	return ""
}

// browseWhere is the filter for a library's titles; it appends its
// arguments to args ($1 is the library).
func browseWhere(q catalog.BrowseQuery, args *[]any) string {
	arg := func(v any) string {
		*args = append(*args, v)
		return fmt.Sprintf("$%d", len(*args))
	}
	where := []string{`t.library_id = $1`, `EXISTS (SELECT 1 FROM editions e WHERE e.title_id = t.id)`}
	if len(q.Genres) > 0 {
		where = append(where, `t.genres && `+arg(q.Genres)+`::text[]`)
	}
	if len(q.Ratings) > 0 {
		ratings := make([]string, len(q.Ratings))
		for i, r := range q.Ratings {
			if r != catalog.RatingNone {
				ratings[i] = r
			}
		}
		region, sub := arg(strings.ToUpper(q.Region)), arg(q.Subscribed)
		where = append(where, ratingExpr(region+"::text", sub+"::boolean")+` = ANY(`+arg(ratings)+`::text[])`)
	}
	if q.Artist != "" {
		where = append(where, `lower(t.artist) = lower(`+arg(q.Artist)+`::text)`)
	}
	if q.Series != "" {
		where = append(where, `lower(t.series) = lower(`+arg(q.Series)+`::text)`)
	}
	if q.YearFrom > 0 {
		where = append(where, `t.year >= `+arg(q.YearFrom)+`::integer`)
	}
	if q.YearTo > 0 {
		where = append(where, `t.year <= `+arg(q.YearTo)+`::integer`)
	}
	if a := accessWhere(q.Access, arg); a != "" {
		where = append(where, a)
	}
	return strings.Join(where, " AND ")
}

// BrowseTitles returns a page of a library's titles in the query's order
// and filters, and whether more follow.
func (d *DB) BrowseTitles(ctx context.Context, libraryID int64, q catalog.BrowseQuery) ([]catalog.Title, bool, error) {
	args := []any{libraryID}
	where := browseWhere(q, &args)
	dir := "ASC"
	if q.Desc {
		dir = "DESC"
	}
	var order string
	if expr := sortExpr(q.Sort); expr != "" {
		order = fmt.Sprintf(`%s %s NULLS LAST, lower(t.sort_name), t.id`, expr, dir)
	} else {
		key := browseKey(q.ByArtist)
		letter := browseLetter(key)
		from := q.From
		if from == "" {
			from = "#"
		}
		if q.Desc {
			// Z to A, "#" last; From then means "up to that letter".
			if q.From != "" {
				args = append(args, from)
				where += fmt.Sprintf(` AND %s <= $%d`, letter, len(args))
			}
			order = fmt.Sprintf(`%[1]s = '#' ASC, %[1]s DESC, %[2]s DESC, lower(t.sort_name) DESC, t.year DESC NULLS LAST, t.id DESC`, letter, key)
		} else {
			args = append(args, from)
			where += fmt.Sprintf(` AND %s >= $%d`, letter, len(args))
			order = fmt.Sprintf(`%[1]s = '#' DESC, %[1]s, %[2]s, lower(t.sort_name), t.year NULLS LAST, t.id`, letter, key)
		}
	}
	args = append(args, q.Offset, q.Limit+1)
	sql := fmt.Sprintf(`SELECT t.id FROM titles t WHERE %s ORDER BY %s OFFSET $%d LIMIT $%d`,
		where, order, len(args)-1, len(args))
	rows, err := d.Pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, false, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, false, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	more := len(ids) > q.Limit
	if more {
		ids = ids[:q.Limit]
	}
	if len(ids) == 0 {
		return []catalog.Title{}, false, nil
	}
	titles, err := d.queryTitles(ctx, sqlTitlesByID, ids, catalog.Person(ctx))
	if err != nil {
		return nil, false, err
	}
	// queryTitles returns them in its own order; put them back in ours.
	pos := make(map[int64]int, len(ids))
	for i, id := range ids {
		pos[id] = i
	}
	out := make([]catalog.Title, len(ids))
	n := 0
	for _, t := range titles {
		if i, ok := pos[t.ID]; ok {
			out[i] = t
			n++
		}
	}
	if n != len(ids) { // a title went between the two queries
		kept := out[:0]
		for _, t := range out {
			if t.ID != 0 {
				kept = append(kept, t)
			}
		}
		out = kept
	}
	return out, more, nil
}

// Title returns one title with its editions and versions, or
// catalog.ErrNotFound.
func (d *DB) Title(ctx context.Context, id int64) (catalog.Title, error) {
	ts, err := d.queryTitles(ctx, sqlTitlesByID, []int64{id}, catalog.Person(ctx))
	if err != nil {
		return catalog.Title{}, err
	}
	if len(ts) == 0 {
		return catalog.Title{}, catalog.ErrNotFound
	}
	return ts[0], nil
}

// LibraryLetters counts a library's titles that pass the query's filters by
// first letter, # first. Like LibraryTitles, it counts only titles with an
// edition.
func (d *DB) LibraryLetters(ctx context.Context, libraryID int64, q catalog.BrowseQuery) ([]catalog.LetterCount, error) {
	args := []any{libraryID}
	where := browseWhere(q, &args)
	letter := browseLetter(browseKey(q.ByArtist))
	rows, err := d.Pool.Query(ctx, fmt.Sprintf(`
		SELECT l, count(*) FROM (SELECT %s AS l FROM titles t WHERE %s) x
		GROUP BY l ORDER BY l = '#' DESC, l`, letter, where), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []catalog.LetterCount{}
	for rows.Next() {
		var c catalog.LetterCount
		if err := rows.Scan(&c.Letter, &c.Count); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// LibraryFacets lists what a library's titles can be filtered by: genres
// and age ratings (in the region) by how many titles have them, and the
// range of years. Filters don't narrow it, so a choice never disappears.
func (d *DB) LibraryFacets(ctx context.Context, libraryID int64, q catalog.BrowseQuery) (catalog.Facets, error) {
	f := catalog.Facets{Genres: []catalog.FacetCount{}, Ratings: []catalog.FacetCount{}}
	region, subscribed := q.Region, q.Subscribed
	// What the viewer can see ($2 and $3 are the region and subscribed in
	// every query below; the access filter's arguments follow).
	base := []any{libraryID, strings.ToUpper(region), subscribed}
	has := `t.library_id = $1 AND EXISTS (SELECT 1 FROM editions e WHERE e.title_id = t.id)`
	if a := accessWhere(q.Access, func(v any) string {
		base = append(base, v)
		return fmt.Sprintf("$%d", len(base))
	}); a != "" {
		has += " AND " + a
	}
	has += " AND $2::text IS NOT NULL AND $3::boolean IS NOT NULL"
	count := func(sql string, args ...any) ([]catalog.FacetCount, error) {
		rows, err := d.Pool.Query(ctx, sql, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := []catalog.FacetCount{}
		for rows.Next() {
			var c catalog.FacetCount
			if err := rows.Scan(&c.Value, &c.Count); err != nil {
				return nil, err
			}
			out = append(out, c)
		}
		return out, rows.Err()
	}
	var err error
	if f.Genres, err = count(`
		SELECT g, count(*) FROM titles t, unnest(t.genres) g WHERE `+has+` AND g <> ''
		GROUP BY g ORDER BY count(*) DESC, g LIMIT 100`, base...); err != nil {
		return f, err
	}
	if f.Ratings, err = count(`
		SELECT rn, n FROM (
		    SELECT CASE WHEN r = '' THEN '`+catalog.RatingNone+`' ELSE r END AS rn, count(*) AS n
		    FROM (SELECT `+ratingExpr("$2::text", "$3::boolean")+` AS r FROM titles t WHERE `+has+`) x GROUP BY 1) c
		ORDER BY rn = '`+catalog.RatingNone+`', n DESC, rn`, base...); err != nil {
		return f, err
	}
	err = d.Pool.QueryRow(ctx, `SELECT COALESCE(min(t.year), 0), COALESCE(max(t.year), 0) FROM titles t WHERE `+has,
		base...).Scan(&f.YearMin, &f.YearMax)
	return f, err
}

// RateTitles sets, by hand, the age rating in region of every title a
// browse query finds (all of them, not one page), as Edit details does for
// one; "" takes the region's rating away. Returns how many changed.
func (d *DB) RateTitles(ctx context.Context, libraryID int64, q catalog.BrowseQuery, region, rating string) (int, error) {
	args := []any{libraryID}
	where := browseWhere(q, &args)
	args = append(args, strings.ToUpper(region), strings.TrimSpace(rating))
	r, rt := fmt.Sprintf("$%d", len(args)-1), fmt.Sprintf("$%d", len(args))
	tag, err := d.Pool.Exec(ctx, `UPDATE titles t SET
		content_ratings = COALESCE((SELECT jsonb_agg(x) FROM jsonb_array_elements(COALESCE(t.content_ratings, '[]'::jsonb)) x
			WHERE upper(x->>'country') <> `+r+`::text), '[]'::jsonb) ||
			CASE WHEN `+rt+`::text <> '' THEN jsonb_build_array(jsonb_build_object('country', `+r+`::text, 'rating', `+rt+`::text)) ELSE '[]'::jsonb END,
		locked_fields = ARRAY(SELECT DISTINCT f FROM unnest(t.locked_fields || ARRAY['`+catalog.FieldContentRating+`']) f ORDER BY 1),
		updated_at = now()
		WHERE `+where, args...)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}
