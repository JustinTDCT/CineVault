package db

import (
	"context"
	"fmt"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// Browsing a library a page at a time, from a letter on (as Jellyfin's
// A–Z picker does), so a library of thousands never loads all at once.
//
// A library grouped by artist sorts by artist, then title, and its letter
// is the artist's; any other sorts by its sort name. Titles that don't start
// with A–Z come first, under "#".

func browseKey(byArtist bool) string {
	if byArtist {
		return `lower(COALESCE(NULLIF(t.artist, ''), 'unknown artist'))`
	}
	return `lower(t.sort_name)`
}

func browseLetter(key string) string {
	return `(CASE WHEN upper(left(` + key + `, 1)) COLLATE "C" BETWEEN 'A' AND 'Z' THEN upper(left(` + key + `, 1)) ELSE '#' END) COLLATE "C"`
}

// BrowseTitles returns up to limit titles of a library from offset, starting
// at the letter from ("" or "#" for the start), and whether more follow.
func (d *DB) BrowseTitles(ctx context.Context, libraryID int64, byArtist bool, from string, offset, limit int) ([]catalog.Title, bool, error) {
	key := browseKey(byArtist)
	letter := browseLetter(key)
	if from == "" {
		from = "#"
	}
	sql := fmt.Sprintf(`
		SELECT t.id FROM titles t
		WHERE t.library_id = $1 AND %[1]s >= $2
		  AND EXISTS (SELECT 1 FROM editions e WHERE e.title_id = t.id)
		ORDER BY %[1]s = '#' DESC, %[1]s, %[2]s, lower(t.sort_name), t.year NULLS LAST, t.id
		OFFSET $3 LIMIT $4`, letter, key)
	rows, err := d.Pool.Query(ctx, sql, libraryID, from, offset, limit+1)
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
	more := len(ids) > limit
	if more {
		ids = ids[:limit]
	}
	if len(ids) == 0 {
		return []catalog.Title{}, false, nil
	}
	titles, err := d.queryTitles(ctx, sqlTitlesByID, ids)
	return titles, more, err
}

// Title returns one title with its editions and versions, or
// catalog.ErrNotFound.
func (d *DB) Title(ctx context.Context, id int64) (catalog.Title, error) {
	ts, err := d.queryTitles(ctx, sqlTitlesByID, []int64{id})
	if err != nil {
		return catalog.Title{}, err
	}
	if len(ts) == 0 {
		return catalog.Title{}, catalog.ErrNotFound
	}
	return ts[0], nil
}

// LibraryLetters counts a library's titles by first letter, # first. Like
// LibraryTitles, it counts only titles with an edition.
func (d *DB) LibraryLetters(ctx context.Context, libraryID int64, byArtist bool) ([]catalog.LetterCount, error) {
	letter := browseLetter(browseKey(byArtist))
	rows, err := d.Pool.Query(ctx, fmt.Sprintf(`
		SELECT l, count(*) FROM (
		  SELECT %[1]s AS l FROM titles t
		  WHERE t.library_id = $1 AND EXISTS (SELECT 1 FROM editions e WHERE e.title_id = t.id)
		) x
		GROUP BY l ORDER BY l = '#' DESC, l`, letter), libraryID)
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
