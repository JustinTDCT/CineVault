-- 0026: accounts, phase 4. Watch progress and the Home layout belong to a
-- person, and every play is recorded with who watched (spec §7).
--
-- Progress with no user is from before accounts: the owner takes it when
-- the owner account is made (or now, if it already exists). A server
-- without accounts (tests) keeps saving it with no user.
ALTER TABLE playback_progress ADD COLUMN user_id bigint REFERENCES users (id) ON DELETE CASCADE;
UPDATE playback_progress SET user_id = (SELECT id FROM users WHERE kind = 'owner' LIMIT 1);
ALTER TABLE playback_progress DROP CONSTRAINT playback_progress_pkey;
CREATE UNIQUE INDEX playback_progress_person_title ON playback_progress ((COALESCE(user_id, 0)), title_id);
CREATE INDEX playback_progress_user_recent ON playback_progress (user_id, updated_at DESC);

-- A person's own Home layout; none means the server's default (the
-- "home" setting).
ALTER TABLE users ADD COLUMN home_layout jsonb;

-- Progress a deleted library kept, one row per person. The old single
-- progress columns on kept_titles move here and are no longer used.
CREATE TABLE kept_progress (
    kept_id          bigint NOT NULL REFERENCES kept_titles (id) ON DELETE CASCADE,
    user_id          bigint REFERENCES users (id) ON DELETE CASCADE,
    fingerprint      text NOT NULL,
    position_seconds numeric(10, 3) NOT NULL,
    locator          text,
    updated_at       timestamptz
);
CREATE UNIQUE INDEX kept_progress_person ON kept_progress (kept_id, (COALESCE(user_id, 0)));
INSERT INTO kept_progress (kept_id, user_id, fingerprint, position_seconds, locator, updated_at)
SELECT id, (SELECT id FROM users WHERE kind = 'owner' LIMIT 1),
       progress_fingerprint, progress_seconds, progress_locator, progress_updated_at
FROM kept_titles WHERE progress_fingerprint IS NOT NULL AND progress_seconds IS NOT NULL;
UPDATE kept_titles SET progress_fingerprint = NULL, progress_seconds = NULL,
                       progress_locator = NULL, progress_updated_at = NULL;

-- Every play: one row per sitting (saves less than 30 minutes apart),
-- with roughly how long was watched. Kept when the person or the title
-- is removed; their names stay for reports. source is what they were when they
-- watched: 'household' or 'guest' ('link' comes with linked servers).
CREATE TABLE plays (
    id          bigserial PRIMARY KEY,
    title_id    bigint REFERENCES titles (id) ON DELETE SET NULL,
    title_name  text NOT NULL,
    version_id  bigint REFERENCES versions (id) ON DELETE SET NULL,
    user_id     bigint REFERENCES users (id) ON DELETE SET NULL,
    viewer_name text NOT NULL,
    source      text NOT NULL CHECK (source IN ('household', 'guest', 'link')),
    started_at  timestamptz NOT NULL DEFAULT now(),
    last_at     timestamptz NOT NULL DEFAULT now(),
    seconds     numeric(10, 1) NOT NULL DEFAULT 0
);
CREATE INDEX plays_title ON plays (title_id, started_at DESC);
CREATE INDEX plays_user_recent ON plays (user_id, title_id, last_at DESC);
