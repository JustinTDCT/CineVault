-- 0045: the title menu's per-person marks (task 3): watched and unwatched,
-- the watchlist, and Remove from Continue. Like playback_progress, a row
-- with no user is from a server without accounts (tests).

-- A watched mark: a whole title (episode_id null), or one episode of a
-- show. A show counts as watched when every episode it has is.
CREATE TABLE watched (
    user_id    bigint REFERENCES users (id) ON DELETE CASCADE,
    title_id   bigint NOT NULL REFERENCES titles (id) ON DELETE CASCADE,
    episode_id bigint REFERENCES episodes (id) ON DELETE CASCADE,
    watched_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX watched_person_item ON watched ((COALESCE(user_id, 0)), title_id, (COALESCE(episode_id, 0)));

-- A person's watchlist, newest first on Home.
CREATE TABLE watchlist (
    user_id  bigint REFERENCES users (id) ON DELETE CASCADE,
    title_id bigint NOT NULL REFERENCES titles (id) ON DELETE CASCADE,
    added_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX watchlist_person_title ON watchlist ((COALESCE(user_id, 0)), title_id);
CREATE INDEX watchlist_recent ON watchlist (user_id, added_at DESC);

-- Remove from Continue keeps the place: the title just leaves the row
-- until it's played again.
ALTER TABLE playback_progress ADD COLUMN off_continue boolean NOT NULL DEFAULT false;

-- What was already played to 95% or more counts as watched: a film, a
-- music video, a book, or a show's episode (and the episodes a
-- multi-episode file holds). Audiobooks and comics in several files are
-- left to be marked by hand: one file's progress doesn't say the rest
-- was finished.
INSERT INTO watched (user_id, title_id, episode_id, watched_at)
SELECT pp.user_id, pp.title_id, NULL, pp.updated_at
FROM playback_progress pp
JOIN titles t ON t.id = pp.title_id
JOIN versions v ON v.id = pp.version_id
WHERE t.media_type IN ('movie', 'musicvideo')
  AND v.duration_seconds > 0 AND pp.position_seconds / v.duration_seconds >= 0.95
ON CONFLICT DO NOTHING;

INSERT INTO watched (user_id, title_id, episode_id, watched_at)
SELECT pp.user_id, pp.title_id, NULL, pp.updated_at
FROM playback_progress pp
JOIN titles t ON t.id = pp.title_id
JOIN versions v ON v.id = pp.version_id
WHERE t.media_type = 'book' AND pp.position_seconds >= 0.95
ON CONFLICT DO NOTHING;

INSERT INTO watched (user_id, title_id, episode_id, watched_at)
SELECT pp.user_id, pp.title_id, ep.id, pp.updated_at
FROM playback_progress pp
JOIN titles t ON t.id = pp.title_id AND t.media_type = 'tv'
JOIN versions v ON v.id = pp.version_id
JOIN episodes first ON first.id = v.episode_id
JOIN episodes ep ON ep.title_id = first.title_id AND ep.season_number = first.season_number
                AND ep.episode_number BETWEEN first.episode_number AND GREATEST(first.episode_number, COALESCE(v.last_episode, 0))
WHERE v.duration_seconds > 0 AND pp.position_seconds / v.duration_seconds >= 0.95
ON CONFLICT DO NOTHING;
