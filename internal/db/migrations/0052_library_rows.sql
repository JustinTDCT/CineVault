-- A library's Recommended tab: which rows it shows and in what order. The
-- row with no user is the admin's default for the library; a person's own
-- row replaces it for them (Library recommendations spec).
CREATE TABLE library_rows (
    library_id bigint NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
    user_id    bigint REFERENCES users(id) ON DELETE CASCADE,
    rows       jsonb NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX library_rows_default ON library_rows (library_id) WHERE user_id IS NULL;
CREATE UNIQUE INDEX library_rows_person ON library_rows (library_id, user_id) WHERE user_id IS NOT NULL;
