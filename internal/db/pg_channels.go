package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/channels"
)

// Channels (migration 0047).

// Where personal channels' numbers start; server-wide ones from 1.
const personalNumbers = 100

const sqlChannelCols = `c.id, c.number, c.name, COALESCE(c.owner_id, 0), COALESCE(u.name, ''), c.scope, c.share_with,
	COALESCE((SELECT array_agg(p.user_id ORDER BY p.user_id) FROM channel_picks p WHERE p.channel_id = c.id), '{}'),
	c.rules, c.record_history, c.rating, c.item_count, c.total_seconds, c.stale, c.cursor,
	COALESCE((SELECT m.state FROM channel_members m WHERE m.channel_id = c.id AND m.user_id = $1::bigint), ''),
	EXISTS (SELECT 1 FROM channel_pins p WHERE p.channel_id = c.id AND p.user_id = $1::bigint)`

func scanChannel(r pgx.Row) (catalog.Channel, error) {
	var c catalog.Channel
	var rules, cursor []byte
	err := r.Scan(&c.ID, &c.Number, &c.Name, &c.OwnerID, &c.OwnerName, &c.Scope, &c.ShareWith, &c.Picks,
		&rules, &c.RecordHistory, &c.Rating, &c.ItemCount, &c.TotalSeconds, &c.Stale, &cursor, &c.Member, &c.Pinned)
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(rules, &c.Rules); err != nil {
		return c, fmt.Errorf("channel %d rules: %w", c.ID, err)
	}
	_ = json.Unmarshal(cursor, &c.Cursor)
	return c, nil
}

// Channels lists every channel, with the person's own list entry for each
// (the server picks what the person sees).
func (d *DB) Channels(ctx context.Context) ([]catalog.Channel, error) {
	rows, err := d.Pool.Query(ctx, `SELECT `+sqlChannelCols+` FROM channels c LEFT JOIN users u ON u.id = c.owner_id ORDER BY c.number`,
		catalog.Person(ctx))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (catalog.Channel, error) { return scanChannel(r) })
}

// Channel reads one channel, or catalog.ErrNotFound.
func (d *DB) Channel(ctx context.Context, id int64) (catalog.Channel, error) {
	c, err := scanChannel(d.Pool.QueryRow(ctx, `SELECT `+sqlChannelCols+` FROM channels c LEFT JOIN users u ON u.id = c.owner_id WHERE c.id = $2`,
		catalog.Person(ctx), id))
	if errors.Is(err, pgx.ErrNoRows) {
		return c, catalog.ErrNotFound
	}
	return c, err
}

// SaveChannel creates a channel (ID 0) or changes one, marking it stale so
// its items and schedule ahead are made again. A number of 0 takes the
// next free one (from 1 for server-wide channels, from 100 for others);
// catalog.ErrConflict when the number is taken.
func (d *DB) SaveChannel(ctx context.Context, c catalog.Channel) (int64, error) {
	rules, err := json.Marshal(c.Rules)
	if err != nil {
		return 0, err
	}
	var owner *int64
	if c.OwnerID != 0 {
		owner = &c.OwnerID
	}
	id := c.ID
	err = pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `LOCK TABLE channels IN SHARE ROW EXCLUSIVE MODE`); err != nil {
			return err
		}
		number := c.Number
		if number == 0 {
			from := personalNumbers
			if c.Scope == catalog.ChannelServer {
				from = 1
			}
			if c.ID != 0 {
				// Keep its number unless it must move between ranges.
				var cur int
				if err := tx.QueryRow(ctx, `SELECT number FROM channels WHERE id = $1`, c.ID).Scan(&cur); err == nil &&
					(cur >= personalNumbers) == (from == personalNumbers) {
					number = cur
				}
			}
			if number == 0 {
				if err := tx.QueryRow(ctx, `SELECT min(n) FROM generate_series($1::int, $1::int + 10000) n
					WHERE NOT EXISTS (SELECT 1 FROM channels WHERE number = n)`, from).Scan(&number); err != nil {
					return err
				}
			}
		}
		var taken bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM channels WHERE number = $1 AND id <> $2)`, number, c.ID).Scan(&taken); err != nil {
			return err
		}
		if taken {
			return catalog.ErrConflict
		}
		if c.ID == 0 {
			if err := tx.QueryRow(ctx, `INSERT INTO channels (number, name, owner_id, scope, share_with, rules, record_history, cursor)
				VALUES ($1, $2, $3, $4, $5, $6, $7, jsonb_build_object('seed', floor(random() * 9007199254740991)::bigint))
				RETURNING id`, number, c.Name, owner, c.Scope, c.ShareWith, rules, c.RecordHistory).Scan(&id); err != nil {
				return err
			}
		} else {
			tag, err := tx.Exec(ctx, `UPDATE channels SET number = $2, name = $3, scope = $4, share_with = $5, rules = $6,
				record_history = $7, stale = (stale OR rules <> $6::jsonb), updated_at = now() WHERE id = $1`,
				c.ID, number, c.Name, c.Scope, c.ShareWith, rules, c.RecordHistory)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return catalog.ErrNotFound
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM channel_picks WHERE channel_id = $1`, id); err != nil {
			return err
		}
		if c.Scope == catalog.ChannelShared && c.ShareWith == "picked" && len(c.Picks) > 0 {
			if _, err := tx.Exec(ctx, `INSERT INTO channel_picks (channel_id, user_id)
				SELECT $1, u.id FROM users u WHERE u.id = ANY($2) ON CONFLICT DO NOTHING`, id, c.Picks); err != nil {
				return err
			}
		}
		return nil
	})
	return id, err
}

// DeleteChannel deletes a channel; those who added it lose it.
func (d *DB) DeleteChannel(ctx context.Context, id int64) error {
	_, err := d.Pool.Exec(ctx, `DELETE FROM channels WHERE id = $1`, id)
	return err
}

// SetChannelMember sets the person's own list entry for a channel:
// "added", "hidden", or "" to clear it.
func (d *DB) SetChannelMember(ctx context.Context, id int64, state string) error {
	who := catalog.Person(ctx)
	if who == nil {
		return nil
	}
	if state == "" {
		_, err := d.Pool.Exec(ctx, `DELETE FROM channel_members WHERE channel_id = $1 AND user_id = $2`, id, *who)
		return err
	}
	_, err := d.Pool.Exec(ctx, `INSERT INTO channel_members (channel_id, user_id, state) VALUES ($1, $2, $3)
		ON CONFLICT (channel_id, user_id) DO UPDATE SET state = EXCLUDED.state`, id, *who, state)
	return err
}

// PinChannel pins a channel to the person's side menu, or unpins it.
func (d *DB) PinChannel(ctx context.Context, id int64, pinned bool) error {
	who := catalog.Person(ctx)
	if who == nil {
		return nil
	}
	if !pinned {
		_, err := d.Pool.Exec(ctx, `DELETE FROM channel_pins WHERE channel_id = $1 AND user_id = $2`, id, *who)
		return err
	}
	_, err := d.Pool.Exec(ctx, `INSERT INTO channel_pins (channel_id, user_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, id, *who)
	return err
}

// MarkChannelsStale marks every channel to be made again (after a scan).
func (d *DB) MarkChannelsStale(ctx context.Context) error {
	_, err := d.Pool.Exec(ctx, `UPDATE channels SET stale = true`)
	return err
}

// itemsQuery is the SQL for the items the rules pick (one file per film,
// episode, music video or song: the default edition's best).
func itemsQuery(rules channels.Rules, f catalog.ChannelItemFilter) (string, []any) {
	var args []any
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	var groups []string
	for _, g := range rules.Groups {
		conds := []string{`t.library_id = ANY(` + arg(g.Libraries) + `::bigint[])`}
		if len(g.Genres) > 0 {
			conds = append(conds, `t.genres && `+arg(g.Genres)+`::text[]`)
		}
		year := `COALESCE(NULLIF(t.year, 0), t.album_year)`
		if g.YearFrom != 0 {
			conds = append(conds, year+` >= `+arg(g.YearFrom)+`::int`)
		}
		if g.YearTo != 0 {
			conds = append(conds, year+` <= `+arg(g.YearTo)+`::int`)
		}
		if g.MinMinutes != 0 {
			conds = append(conds, `v.duration_seconds >= `+arg(g.MinMinutes*60)+`::int`)
		}
		if g.MaxMinutes != 0 {
			conds = append(conds, `v.duration_seconds <= `+arg(g.MaxMinutes*60)+`::int`)
		}
		groups = append(groups, "("+strings.Join(conds, " AND ")+")")
	}
	where := []string{`v.missing_since IS NULL`, `COALESCE(v.duration_seconds, 0) > 0`,
		`t.media_type IN ('movie', 'tv', 'musicvideo', 'music')`,
		`(t.media_type <> 'music' OR v.track_id IS NOT NULL)`,
		"(" + strings.Join(groups, " OR ") + ")"}
	if a := accessWhere(f.Rated, arg); a != "" {
		where = append(where, a)
	}
	if f.NoExplicit {
		where = append(where, `NOT COALESCE(v.explicit, v.explicit_shared, false)`)
	}
	return `
		SELECT DISTINCT ON (t.id, COALESCE(v.episode_id, 0), COALESCE(v.track_id, 0))
		       v.id, t.id, v.episode_id, v.track_id, v.duration_seconds::float8, t.media_type,
		       COALESCE(to_char(ep.air_date, 'YYYY-MM-DD'), to_char(t.release_date, 'YYYY-MM-DD'), NULLIF(t.year, 0)::text, t.album_year::text, ''),
		       COALESCE(ep.season_number, 0), COALESCE(ep.episode_number, 0), COALESCE(tr.disc_number, 0), COALESCE(tr.track_number, 0)
		FROM versions v
		JOIN editions e ON e.id = v.edition_id
		JOIN edition_types et ON et.id = e.edition_type_id
		JOIN titles t ON t.id = e.title_id
		LEFT JOIN episodes ep ON ep.id = v.episode_id
		LEFT JOIN tracks tr ON tr.id = v.track_id
		WHERE ` + strings.Join(where, " AND ") + `
		ORDER BY t.id, COALESCE(v.episode_id, 0), COALESCE(v.track_id, 0), et.is_default DESC, et.sort_order,
		         COALESCE(v.width, 0) * COALESCE(v.height, 0) DESC, v.id`, args
}

func scanItems(rows pgx.Rows) ([]channels.Item, error) {
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (channels.Item, error) {
		var it channels.Item
		var ep, tr *int64
		err := r.Scan(&it.VersionID, &it.TitleID, &ep, &tr, &it.Seconds, &it.MediaType, &it.Released,
			&it.Season, &it.Episode, &it.Disc, &it.Track)
		if ep != nil {
			it.EpisodeID = *ep
		}
		if tr != nil {
			it.TrackID = *tr
		}
		return it, err
	})
}

// ChannelPreview counts what rules would play, and its rating.
func (d *DB) ChannelPreview(ctx context.Context, rules channels.Rules, f catalog.ChannelItemFilter) (catalog.ChannelSummary, error) {
	sql, args := itemsQuery(rules, f)
	rows, err := d.Pool.Query(ctx, sql, args...)
	if err != nil {
		return catalog.ChannelSummary{}, err
	}
	items, err := scanItems(rows)
	if err != nil {
		return catalog.ChannelSummary{}, err
	}
	s := catalog.ChannelSummary{Items: len(items)}
	ids := make([]int64, len(items))
	for i, it := range items {
		s.Seconds += it.Seconds
		ids[i] = it.VersionID
	}
	s.Rating, err = d.highestRating(ctx, ids, f.Region, f.Subscribed)
	return s, err
}

// highestRating is the highest age rating among the files' titles (an
// explicit file counts as Explicit); "" when none is rated.
func (d *DB) highestRating(ctx context.Context, versions []int64, region string, subscribed bool) (string, error) {
	if len(versions) == 0 {
		return "", nil
	}
	rows, err := d.Pool.Query(ctx, `
		SELECT DISTINCT CASE WHEN COALESCE(v.explicit, v.explicit_shared, false) THEN '`+catalog.RatingExplicit+`'
		                ELSE `+ratingExpr("$2::text", "$3::boolean")+` END
		FROM versions v JOIN editions e ON e.id = v.edition_id JOIN titles t ON t.id = e.title_id
		WHERE v.id = ANY($1)`, versions, strings.ToUpper(region), subscribed)
	if err != nil {
		return "", err
	}
	ratings, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return "", err
	}
	best, bestAge := "", -1
	for _, r := range ratings {
		if age, ok := catalog.RatingAgeFor(region, r); ok && age > bestAge {
			best, bestAge = r, age
		}
	}
	return best, nil
}

// RebuildChannelItems makes a channel's items again from its rules, with
// its count, length and rating, and clears stale.
func (d *DB) RebuildChannelItems(ctx context.Context, c catalog.Channel, f catalog.ChannelItemFilter) ([]channels.Item, error) {
	sql, args := itemsQuery(c.Rules, f)
	rows, err := d.Pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	items, err := scanItems(rows)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(items))
	total := 0.0
	for i, it := range items {
		ids[i] = it.VersionID
		total += it.Seconds
	}
	rating, err := d.highestRating(ctx, ids, f.Region, f.Subscribed)
	if err != nil {
		return nil, err
	}
	err = pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM channel_items WHERE channel_id = $1`, c.ID); err != nil {
			return err
		}
		rows := make([][]any, len(items))
		for i, it := range items {
			var ep, tr *int64
			if it.EpisodeID != 0 {
				ep = &items[i].EpisodeID
			}
			if it.TrackID != 0 {
				tr = &items[i].TrackID
			}
			rows[i] = []any{c.ID, it.VersionID, it.TitleID, ep, tr, it.Seconds, it.MediaType, it.Released, it.Season, it.Episode, it.Disc, it.Track}
		}
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"channel_items"},
			[]string{"channel_id", "version_id", "title_id", "episode_id", "track_id", "seconds", "media_type", "released", "season", "episode", "disc", "track"},
			pgx.CopyFromRows(rows)); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE channels SET item_count = $2, total_seconds = $3, rating = $4, stale = false WHERE id = $1`,
			c.ID, len(items), total, rating)
		return err
	})
	return items, err
}

// ChannelItems reads a channel's items as last made.
func (d *DB) ChannelItems(ctx context.Context, id int64) ([]channels.Item, error) {
	rows, err := d.Pool.Query(ctx, `SELECT version_id, title_id, episode_id, track_id, seconds, media_type, released, season, episode, disc, track
		FROM channel_items WHERE channel_id = $1 ORDER BY version_id`, id)
	if err != nil {
		return nil, err
	}
	return scanItems(rows)
}

// ChannelVisible reports which channels show nothing the filter leaves out
// (a person's libraries and age limit): every item must pass.
func (d *DB) ChannelVisible(ctx context.Context, ids []int64, f catalog.TitleFilter, explicitOK bool) (map[int64]bool, error) {
	out := map[int64]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	args := []any{ids, explicitOK}
	pass := accessWhere(f, func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	})
	if pass == "" {
		pass = "true"
	}
	rows, err := d.Pool.Query(ctx, `
		SELECT c.id FROM channels c WHERE c.id = ANY($1) AND NOT EXISTS (
		    SELECT 1 FROM channel_items ci JOIN titles t ON t.id = ci.title_id JOIN versions v ON v.id = ci.version_id
		    WHERE ci.channel_id = c.id
		      AND (NOT (`+pass+`) OR (NOT $2::boolean AND COALESCE(v.explicit, v.explicit_shared, false))))`, args...)
	if err != nil {
		return nil, err
	}
	vis, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	for _, id := range vis {
		out[id] = true
	}
	return out, err
}

// ScheduleEnd is when a channel's schedule runs out (zero when empty).
func (d *DB) ScheduleEnd(ctx context.Context, id int64) (time.Time, error) {
	var end *time.Time
	err := d.Pool.QueryRow(ctx, `SELECT max(starts_at + make_interval(secs => seconds)) FROM channel_schedule WHERE channel_id = $1`, id).Scan(&end)
	if end == nil {
		return time.Time{}, err
	}
	return *end, err
}

// ReplaceScheduleAfter drops a channel's entries starting after from (the
// one playing stays), so changed rules take over from the next item.
func (d *DB) ReplaceScheduleAfter(ctx context.Context, id int64, from time.Time) error {
	_, err := d.Pool.Exec(ctx, `DELETE FROM channel_schedule WHERE channel_id = $1 AND starts_at > $2`, id, from)
	return err
}

// AppendSchedule adds entries and saves where the cursor got to; old
// entries (ended over 6 hours ago) go.
func (d *DB) AppendSchedule(ctx context.Context, id int64, entries []channels.Entry, cur channels.Cursor) error {
	c, err := json.Marshal(cur)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		if len(entries) > 0 {
			rows := make([][]any, len(entries))
			for i, e := range entries {
				var ep, tr *int64
				if e.Item.EpisodeID != 0 {
					ep = &entries[i].Item.EpisodeID
				}
				if e.Item.TrackID != 0 {
					tr = &entries[i].Item.TrackID
				}
				rows[i] = []any{id, e.Start, e.Item.Seconds, e.Item.VersionID, e.Item.TitleID, ep, tr}
			}
			if _, err := tx.CopyFrom(ctx, pgx.Identifier{"channel_schedule"},
				[]string{"channel_id", "starts_at", "seconds", "version_id", "title_id", "episode_id", "track_id"},
				pgx.CopyFromRows(rows)); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE channels SET cursor = $2 WHERE id = $1`, id, c); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM channel_schedule WHERE channel_id = $1 AND starts_at + make_interval(secs => seconds) < now() - interval '6 hours'`, id)
		return err
	})
}

// Schedule reads channels' entries overlapping [from, to), in time order,
// with what's needed to show them.
func (d *DB) Schedule(ctx context.Context, ids []int64, from, to time.Time) ([]catalog.ChannelEntry, error) {
	rows, err := d.Pool.Query(ctx, `
		SELECT s.channel_id, s.starts_at, s.seconds, s.version_id, s.title_id, t.library_id, t.media_type, t.name, COALESCE(t.year, 0),
		       COALESCE(ep.season_number, 0), COALESCE(ep.episode_number, 0), COALESCE(ep.name, ''),
		       COALESCE(tr.name, CASE WHEN t.media_type = 'musicvideo' THEN t.name END, ''),
		       COALESCE(tr.artist, t.artist, ''), CASE WHEN t.media_type = 'music' THEN t.name ELSE COALESCE(t.album, '') END,
		       COALESCE(v.explicit, v.explicit_shared, false)
		FROM channel_schedule s
		JOIN titles t ON t.id = s.title_id
		JOIN versions v ON v.id = s.version_id
		LEFT JOIN episodes ep ON ep.id = s.episode_id
		LEFT JOIN tracks tr ON tr.id = s.track_id
		WHERE s.channel_id = ANY($1) AND s.starts_at < $3 AND s.starts_at + make_interval(secs => s.seconds) > $2
		ORDER BY s.channel_id, s.starts_at`, ids, from, to)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (catalog.ChannelEntry, error) {
		var e catalog.ChannelEntry
		err := r.Scan(&e.ChannelID, &e.Start, &e.Seconds, &e.VersionID, &e.TitleID, &e.LibraryID, &e.MediaType, &e.Title, &e.Year,
			&e.Season, &e.Episode, &e.EpisodeName, &e.Song, &e.Artist, &e.Album, &e.Explicit)
		return e, err
	})
}

// ChannelEntry reads one item of a channel as an entry (for On demand).
func (d *DB) ChannelEntryFor(ctx context.Context, channelID, versionID int64) (catalog.ChannelEntry, error) {
	var e catalog.ChannelEntry
	err := d.Pool.QueryRow(ctx, `
		SELECT ci.channel_id, ci.seconds, ci.version_id, ci.title_id, t.library_id, t.media_type, t.name, COALESCE(t.year, 0),
		       COALESCE(ep.season_number, 0), COALESCE(ep.episode_number, 0), COALESCE(ep.name, ''),
		       COALESCE(tr.name, CASE WHEN t.media_type = 'musicvideo' THEN t.name END, ''),
		       COALESCE(tr.artist, t.artist, ''), CASE WHEN t.media_type = 'music' THEN t.name ELSE COALESCE(t.album, '') END,
		       COALESCE(v.explicit, v.explicit_shared, false)
		FROM channel_items ci
		JOIN titles t ON t.id = ci.title_id
		JOIN versions v ON v.id = ci.version_id
		LEFT JOIN episodes ep ON ep.id = ci.episode_id
		LEFT JOIN tracks tr ON tr.id = ci.track_id
		WHERE ci.channel_id = $1 AND ci.version_id = $2`, channelID, versionID).Scan(
		&e.ChannelID, &e.Seconds, &e.VersionID, &e.TitleID, &e.LibraryID, &e.MediaType, &e.Title, &e.Year,
		&e.Season, &e.Episode, &e.EpisodeName, &e.Song, &e.Artist, &e.Album, &e.Explicit)
	if errors.Is(err, pgx.ErrNoRows) {
		return e, catalog.ErrNotFound
	}
	return e, err
}

// OnDemand reads the person's On demand place in a channel; false when
// they have none.
func (d *DB) OnDemand(ctx context.Context, channelID int64) (channels.Cursor, int64, float64, bool, error) {
	var cur []byte
	var version *int64
	var pos float64
	err := d.Pool.QueryRow(ctx, `SELECT cursor, version_id, position_seconds FROM channel_ondemand
		WHERE channel_id = $1 AND user_id IS NOT DISTINCT FROM $2::bigint`, channelID, catalog.Person(ctx)).Scan(&cur, &version, &pos)
	if errors.Is(err, pgx.ErrNoRows) {
		return channels.Cursor{}, 0, 0, false, nil
	} else if err != nil {
		return channels.Cursor{}, 0, 0, false, err
	}
	var c channels.Cursor
	_ = json.Unmarshal(cur, &c)
	v := int64(0)
	if version != nil {
		v = *version
	}
	return c, v, pos, true, nil
}

// SaveOnDemand keeps the person's On demand place (nothing without a person).
func (d *DB) SaveOnDemand(ctx context.Context, channelID int64, c channels.Cursor, versionID int64, pos float64) error {
	who := catalog.Person(ctx)
	if who == nil {
		return nil
	}
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	_, err = d.Pool.Exec(ctx, `INSERT INTO channel_ondemand (channel_id, user_id, cursor, version_id, position_seconds)
		VALUES ($1, $2, $3, NULLIF($4, 0), $5)
		ON CONFLICT (channel_id, user_id) DO UPDATE SET cursor = EXCLUDED.cursor, version_id = EXCLUDED.version_id,
		    position_seconds = EXCLUDED.position_seconds, updated_at = now()`, channelID, *who, b, versionID, pos)
	return err
}

// RecordChannelPlay records a play for History from a channel that keeps
// them (the same sittings as playing a title).
func (d *DB) RecordChannelPlay(ctx context.Context, titleID, versionID int64) error {
	who := catalog.Person(ctx)
	if who == nil {
		return nil
	}
	_, err := d.Pool.Exec(ctx, sqlRecordPlay, *who, titleID, versionID)
	return err
}

// ChannelPeople lists everyone on the server, for sharing a channel.
func (d *DB) ChannelPeople(ctx context.Context) ([]catalog.ChannelPerson, error) {
	rows, err := d.Pool.Query(ctx, `SELECT id, name, kind FROM users ORDER BY lower(name)`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (catalog.ChannelPerson, error) {
		var p catalog.ChannelPerson
		return p, r.Scan(&p.ID, &p.Name, &p.Kind)
	})
}
