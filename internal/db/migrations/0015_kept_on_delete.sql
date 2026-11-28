-- 0015: what a person chose to keep when they deleted a library, so a
-- library rebuilt over the same files (moved to a new drive or share) gets
-- it back.
--
-- Titles are found again by their files' fingerprints (size plus a hash of
-- each end, spec §6), which don't change when files move. When a scan adds
-- a file with a kept fingerprint, its new title gets back what was kept:
-- its match and details (with the person's edits and locks), the poster
-- and background they chose or uploaded, and where playback stopped. Each
-- row goes once all of it has been given back.

CREATE TABLE kept_titles (
    id                   bigserial PRIMARY KEY,
    media_type           text NOT NULL,
    fingerprints         text[] NOT NULL CHECK (cardinality(fingerprints) > 0),
    -- The title's columns as JSON (no IDs, file-name or cache columns);
    -- null when details weren't kept.
    details              jsonb,
    poster_override      text,
    backdrop_override    text,
    -- Where playback stopped, and which file it was on.
    progress_fingerprint text,
    progress_seconds     numeric(10, 3),
    progress_locator     text,
    progress_updated_at  timestamptz,
    -- Set once details and art have gone to a new title; progress waits
    -- for its own file.
    restored             boolean NOT NULL DEFAULT false,
    -- The deleted title's ID, only to copy its uploads while deleting.
    old_title_id         bigint NOT NULL,
    kept_at              timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX kept_titles_fingerprints_idx ON kept_titles USING gin (fingerprints);

-- Uploaded posters and backgrounds of kept titles. old_art_id is the
-- upload's old ID, to point the kept poster_override (/api/art/{id}) at
-- the copy made for the new title.
CREATE TABLE kept_art (
    id            bigserial PRIMARY KEY,
    kept_id       bigint NOT NULL REFERENCES kept_titles (id) ON DELETE CASCADE,
    old_art_id    bigint NOT NULL,
    kind          text NOT NULL CHECK (kind IN ('poster', 'background')),
    content_type  text NOT NULL,
    data          bytea NOT NULL
);
CREATE INDEX kept_art_kept_idx ON kept_art (kept_id);

-- A deleted library's poster overlay layout. The next new library of the
-- same kind takes it (one with the same name first), and it goes.
CREATE TABLE kept_overlays (
    id            bigserial PRIMARY KEY,
    library_name  text NOT NULL,
    media_type    text NOT NULL,
    layout        jsonb NOT NULL,
    kept_at       timestamptz NOT NULL DEFAULT now()
);
