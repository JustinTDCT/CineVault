-- Albums joined into one (two titles matched to the same MusicBrainz release
-- group): the joined title's file key (title, year, artist as the files say)
-- points at the album it was joined into, so the next scan files those songs
-- there and doesn't make the duplicate again.
CREATE TABLE title_aliases (
    library_id   bigint NOT NULL REFERENCES libraries (id) ON DELETE CASCADE,
    file_title   text NOT NULL,
    file_year    integer,
    file_artist  text NOT NULL DEFAULT '',
    title_id     bigint NOT NULL REFERENCES titles (id) ON DELETE CASCADE,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX title_aliases_key_idx
    ON title_aliases (library_id, lower(file_title), COALESCE(file_year, 0), lower(file_artist));
CREATE INDEX title_aliases_title_idx ON title_aliases (title_id);
