-- 0013: artwork a person chose for a title (the Edit dialog's Poster and
-- Background), and images they uploaded.
--
-- poster_override and backdrop_override are image URLs: an outside one
-- (TMDb, the Cover Art Archive, a URL the person entered) or this server's
-- /api/art/{id} for an upload. While set they win over every lookup and
-- cache record; clearing one goes back to the automatic art.

ALTER TABLE titles
    ADD COLUMN poster_override   text,
    ADD COLUMN backdrop_override text;

-- Uploaded images live in the database, so backups keep them with the
-- titles. One per title and kind: a new upload replaces the old.
CREATE TABLE title_art (
    id            bigserial PRIMARY KEY,
    title_id      bigint NOT NULL REFERENCES titles (id) ON DELETE CASCADE,
    kind          text NOT NULL CHECK (kind IN ('poster', 'background')),
    content_type  text NOT NULL CHECK (content_type IN ('image/jpeg', 'image/png', 'image/webp')),
    data          bytea NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX title_art_title_idx ON title_art (title_id, kind);
