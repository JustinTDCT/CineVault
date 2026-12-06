package db

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// A person's marks on titles (migration 0045): watched, the watchlist,
// Remove from Continue; and their play history (plays, 0026). Every query
// is for catalog.Person(ctx); without one (a server without accounts) the
// marks have no user.

// ownedEpisode is true for an episode (ep) the library has: one with a
// file, or one held in another episode's file (S01E01-E02). An offline
// file still counts, so a share going away doesn't change what's watched.
const ownedEpisode = `EXISTS (SELECT 1 FROM versions ov JOIN episodes ox ON ox.id = ov.episode_id
	WHERE ox.title_id = ep.title_id AND ox.season_number = ep.season_number
	  AND (ox.id = ep.id OR (ox.episode_number < ep.episode_number AND ep.episode_number <= COALESCE(ov.last_episode, 0))))`

// hasFile is true for an episode (ep) with a file of its own: what a
// show's episode_count counts, and so what "every episode" means.
const hasFile = `EXISTS (SELECT 1 FROM versions x WHERE x.episode_id = ep.id)`

const mine = `IS NOT DISTINCT FROM $2::bigint`

// addMarks fills in the person's marks on titles just read.
func (d *DB) addMarks(ctx context.Context, ts []catalog.Title) error {
	if len(ts) == 0 {
		return nil
	}
	ids := make([]int64, len(ts))
	at := make(map[int64]int, len(ts))
	for i, t := range ts {
		ids[i], at[t.ID] = t.ID, i
	}
	rows, err := d.Pool.Query(ctx, `
		SELECT t.id,
		       EXISTS (SELECT 1 FROM watched w WHERE w.title_id = t.id AND w.episode_id IS NULL AND w.user_id `+mine+`),
		       CASE WHEN t.media_type = 'tv' THEN (SELECT count(*) FROM episodes ep JOIN watched w ON w.episode_id = ep.id AND w.user_id `+mine+`
		                                          WHERE ep.title_id = t.id AND `+hasFile+`) ELSE 0 END,
		       EXISTS (SELECT 1 FROM watchlist l WHERE l.title_id = t.id AND l.user_id `+mine+`),
		       COALESCE((SELECT pp.off_continue FROM playback_progress pp WHERE pp.title_id = t.id AND pp.user_id `+mine+`), false)
		FROM titles t WHERE t.id = ANY($1)`, ids, catalog.Person(ctx))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var whole, listed, off bool
		var seen int
		if err := rows.Scan(&id, &whole, &seen, &listed, &off); err != nil {
			return err
		}
		t := &ts[at[id]]
		t.OnWatchlist = listed
		if t.MediaType == "tv" {
			// EpisodeCount is the episodes with a file of their own (as
			// counted here), from the title's own query.
			t.WatchedEpisodes = seen
			t.Watched = t.EpisodeCount > 0 && seen >= t.EpisodeCount
		} else {
			t.Watched = whole
		}
		if t.Progress != nil {
			t.Progress.OffContinue = off
		}
	}
	return rows.Err()
}

// markEpisodesWatched sets the Watched mark on a show's episodes.
func (d *DB) markEpisodesWatched(ctx context.Context, titleID int64, seasons []catalog.Season) error {
	ids, err := d.ids(ctx, `SELECT episode_id FROM watched WHERE title_id = $1 AND episode_id IS NOT NULL AND user_id `+mine,
		titleID, catalog.Person(ctx))
	if err != nil || len(ids) == 0 {
		return err
	}
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		seen[id] = true
	}
	for si := range seasons {
		for ei := range seasons[si].Episodes {
			e := &seasons[si].Episodes[ei]
			e.Watched = seen[e.ID]
		}
	}
	return nil
}

// markFinished marks what a progress save finished: the file's episodes
// (and those a multi-episode file holds) for a show, else the whole title,
// which a film then leaves the watchlist for.
func (d *DB) markFinished(ctx context.Context, titleID int64, p catalog.Progress) error {
	who := catalog.Person(ctx)
	var mediaType string
	var duration float64
	var pages int
	var episode *int64
	var last bool
	err := d.Pool.QueryRow(ctx, `
		SELECT t.media_type, COALESCE(v.duration_seconds, 0)::float8, COALESCE(v.page_count, 0), v.episode_id,
		       NOT EXISTS (SELECT 1 FROM versions v2 JOIN tracks t2 ON t2.id = v2.track_id JOIN tracks t1 ON t1.id = v.track_id
		                   WHERE v2.edition_id = v.edition_id AND (t2.disc_number, t2.track_number) > (t1.disc_number, t1.track_number))
		FROM versions v JOIN editions e ON e.id = v.edition_id JOIN titles t ON t.id = e.title_id
		WHERE v.id = $1 AND e.title_id = $2`, p.VersionID, titleID).Scan(&mediaType, &duration, &pages, &episode, &last)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	} else if err != nil {
		return err
	}
	if !catalog.FinishedFile(mediaType, p.PositionSeconds, duration, pages) {
		return nil
	}
	if mediaType == "tv" {
		if episode == nil {
			return nil
		}
		_, err := d.Pool.Exec(ctx, `
			INSERT INTO watched (user_id, title_id, episode_id)
			SELECT $1::bigint, $2, ep.id
			FROM versions v JOIN episodes first ON first.id = v.episode_id
			JOIN episodes ep ON ep.title_id = first.title_id AND ep.season_number = first.season_number
			                AND ep.episode_number BETWEEN first.episode_number AND GREATEST(first.episode_number, COALESCE(v.last_episode, 0))
			WHERE v.id = $3
			ON CONFLICT DO NOTHING`, who, titleID, p.VersionID)
		return err
	}
	if !catalog.MarksWholeTitle(mediaType, last) {
		return nil
	}
	return d.markTitle(ctx, titleID, mediaType)
}

// markTitle marks a whole (non-show) title watched for the person.
func (d *DB) markTitle(ctx context.Context, titleID int64, mediaType string) error {
	who := catalog.Person(ctx)
	if _, err := d.Pool.Exec(ctx, `INSERT INTO watched (user_id, title_id) VALUES ($1::bigint, $2) ON CONFLICT DO NOTHING`, who, titleID); err != nil {
		return err
	}
	if catalog.LeavesWatchlistWhenWatched(mediaType) {
		if _, err := d.Pool.Exec(ctx, `DELETE FROM watchlist WHERE title_id = $1 AND user_id `+mine, titleID, who); err != nil {
			return err
		}
	}
	return nil
}

// SetWatched marks a title watched or unwatched for the person. For a
// show, episodes names which (they must be the show's); none means every
// episode it has. A film marked either way starts again from the
// beginning; a show's place moves on past episodes marked watched and back
// to them when unmarked. catalog.ErrNotFound for an unknown title.
func (d *DB) SetWatched(ctx context.Context, titleID int64, episodes []int64, watched bool) error {
	who := catalog.Person(ctx)
	var mediaType string
	if err := d.Pool.QueryRow(ctx, `SELECT media_type FROM titles WHERE id = $1`, titleID).Scan(&mediaType); errors.Is(err, pgx.ErrNoRows) {
		return catalog.ErrNotFound
	} else if err != nil {
		return err
	}
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if mediaType != "tv" {
		if watched {
			if _, err := tx.Exec(ctx, `INSERT INTO watched (user_id, title_id) VALUES ($2::bigint, $1) ON CONFLICT DO NOTHING`, titleID, who); err != nil {
				return err
			}
			if catalog.LeavesWatchlistWhenWatched(mediaType) {
				if _, err := tx.Exec(ctx, `DELETE FROM watchlist WHERE title_id = $1 AND user_id `+mine, titleID, who); err != nil {
					return err
				}
			}
		} else if _, err := tx.Exec(ctx, `DELETE FROM watched WHERE title_id = $1 AND user_id `+mine, titleID, who); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM playback_progress WHERE title_id = $1 AND user_id `+mine, titleID, who); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}

	all := len(episodes) == 0
	// The episodes meant: those named that are the show's, or all it has.
	targets := `SELECT ep.id FROM episodes ep WHERE ep.title_id = $1 AND ` +
		`(($3::bigint[] IS NULL AND ` + ownedEpisode + `) OR ep.id = ANY($3::bigint[]))`
	var named []int64
	if !all {
		named = episodes
	}
	if watched {
		if _, err := tx.Exec(ctx, `INSERT INTO watched (user_id, title_id, episode_id)
			SELECT $2::bigint, $1, id FROM (`+targets+`) x ON CONFLICT DO NOTHING`, titleID, who, named); err != nil {
			return err
		}
	} else {
		del := `DELETE FROM watched WHERE title_id = $1 AND user_id ` + mine + ` AND episode_id IN (` + targets + `)`
		if all {
			del = `DELETE FROM watched WHERE title_id = $1 AND user_id ` + mine + ` AND $3::bigint[] IS NULL`
		}
		if _, err := tx.Exec(ctx, del, titleID, who, named); err != nil {
			return err
		}
	}
	switch {
	case all:
		// The whole show, either way: nothing to pick up.
		_, err = tx.Exec(ctx, `DELETE FROM playback_progress WHERE title_id = $1 AND user_id `+mine+` AND $3::bigint[] IS NULL`, titleID, who, named)
	case watched:
		// The place was in an episode now watched: on to the next.
		_, err = tx.Exec(ctx, `UPDATE playback_progress pp SET position_seconds = v.duration_seconds, off_continue = false
			FROM versions v WHERE v.id = pp.version_id AND pp.title_id = $1 AND pp.user_id `+mine+`
			  AND v.duration_seconds > 0 AND v.episode_id IN (`+targets+`)`, titleID, who, named)
	default:
		// Unwatched again: start that episode over.
		_, err = tx.Exec(ctx, `DELETE FROM playback_progress pp USING versions v
			WHERE v.id = pp.version_id AND pp.title_id = $1 AND pp.user_id `+mine+` AND v.episode_id IN (`+targets+`)`, titleID, who, named)
	}
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// SetOnWatchlist adds a title to the person's watchlist or takes it off.
// catalog.ErrNotFound for an unknown title.
func (d *DB) SetOnWatchlist(ctx context.Context, titleID int64, on bool) error {
	who := catalog.Person(ctx)
	if !on {
		_, err := d.Pool.Exec(ctx, `DELETE FROM watchlist WHERE title_id = $1 AND user_id `+mine, titleID, who)
		return err
	}
	tag, err := d.Pool.Exec(ctx, `INSERT INTO watchlist (user_id, title_id) SELECT $2::bigint, id FROM titles WHERE id = $1
		ON CONFLICT DO NOTHING`, titleID, who)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		var ok bool
		if err := d.Pool.QueryRow(ctx, sqlTitleExists, titleID).Scan(&ok); err != nil {
			return err
		} else if !ok {
			return catalog.ErrNotFound
		}
	}
	return nil
}

// RemoveFromContinue takes a title out of the person's Continue row,
// keeping its place; playing it again brings it back.
func (d *DB) RemoveFromContinue(ctx context.Context, titleID int64) error {
	_, err := d.Pool.Exec(ctx, `UPDATE playback_progress SET off_continue = true WHERE title_id = $1 AND user_id `+mine,
		titleID, catalog.Person(ctx))
	return err
}

// WatchlistTitles returns the person's watchlist that they can see,
// newest first.
func (d *DB) WatchlistTitles(ctx context.Context, limit int, f catalog.TitleFilter) ([]catalog.Title, error) {
	args := []any{limit, catalog.Person(ctx)}
	ids, err := d.ids(ctx, `SELECT t.id FROM watchlist l JOIN titles t ON t.id = l.title_id
		WHERE l.user_id `+mine+` AND `+filtered(f, &args)+` ORDER BY l.added_at DESC, t.id DESC LIMIT $1`, args...)
	if err != nil {
		return nil, err
	}
	return d.titlesInOrder(ctx, ids)
}

// Plays returns play history, newest first: the person's own, or
// everyone's (for an admin), of one title or all. Titles the viewer can't
// see now are left out; plays of deleted titles stay, by name.
func (d *DB) Plays(ctx context.Context, q catalog.PlayQuery, f catalog.TitleFilter) ([]catalog.Play, error) {
	if q.Limit <= 0 || q.Limit > 500 {
		q.Limit = 100
	}
	if q.Before.IsZero() {
		q.Before = time.Now().Add(time.Hour)
	}
	args := []any{q.Limit, catalog.Person(ctx), q.Everyone, q.TitleID, q.Before}
	rows, err := d.Pool.Query(ctx, `
		SELECT p.id, COALESCE(p.title_id, 0), COALESCE(t.library_id, 0), COALESCE(t.name, p.title_name), COALESCE(t.media_type, ''),
		       CASE WHEN (SELECT count(*) FROM editions x WHERE x.title_id = e.title_id) > 1 THEN et.display_name ELSE '' END,
		       COALESCE(ep.season_number, 0), COALESCE(ep.episode_number, 0), COALESCE(ep.name, ''),
		       COALESCE(p.user_id, 0), p.viewer_name, p.source, p.started_at, p.last_at, p.seconds::float8
		FROM plays p
		LEFT JOIN titles t ON t.id = p.title_id
		LEFT JOIN versions v ON v.id = p.version_id
		LEFT JOIN editions e ON e.id = v.edition_id
		LEFT JOIN edition_types et ON et.id = e.edition_type_id
		LEFT JOIN episodes ep ON ep.id = v.episode_id
		WHERE (p.user_id `+mine+` OR $3::boolean)
		  AND ($4::bigint = 0 OR p.title_id = $4)
		  AND p.last_at < $5
		  AND (t.id IS NULL OR `+filtered(f, &args)+`)
		ORDER BY p.last_at DESC, p.id DESC LIMIT $1`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []catalog.Play{}
	for rows.Next() {
		var p catalog.Play
		var edition *string
		if err := rows.Scan(&p.ID, &p.TitleID, &p.LibraryID, &p.TitleName, &p.MediaType, &edition,
			&p.SeasonNumber, &p.EpisodeNumber, &p.EpisodeName,
			&p.UserID, &p.ViewerName, &p.Source, &p.StartedAt, &p.LastAt, &p.Seconds); err != nil {
			return nil, err
		}
		if edition != nil {
			p.Edition = *edition
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
