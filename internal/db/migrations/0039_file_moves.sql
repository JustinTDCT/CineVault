-- 0039: files moved by hand (editions spec §5). A person sets a file's
-- edition, moves it into another title, splits it off into a title of its
-- own, or merges two titles that are the same film. Each change is a batch
-- that can be undone while its files are still where it put them.

-- One change. into_title_id is where the files went; created_title is set
-- when the change made that title (a split), so undoing it removes it.
-- removed_title is a snapshot of a title the change emptied and removed
-- ({"title": {...}, "editions": [...], "art": [...], "aliases": [...],
-- "entries": [...]}), so undoing it brings the title back with its ID.
CREATE TABLE file_move_batches (
    id             bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    library_id     bigint NOT NULL REFERENCES libraries (id) ON DELETE CASCADE,
    into_title_id  bigint REFERENCES titles (id) ON DELETE CASCADE,
    created_title  boolean NOT NULL DEFAULT false,
    removed_title  jsonb,
    user_id        bigint REFERENCES users (id) ON DELETE SET NULL,
    created_at     timestamptz NOT NULL DEFAULT now()
);

-- Each file a change moved, and where it was before.
CREATE TABLE file_moves (
    batch_id           bigint NOT NULL REFERENCES file_move_batches (id) ON DELETE CASCADE,
    version_id         bigint NOT NULL REFERENCES versions (id) ON DELETE CASCADE,
    from_title_id      bigint NOT NULL, -- no reference: the title may have been removed
    from_edition_type  text NOT NULL,
    from_locked        boolean NOT NULL,
    to_edition_id      bigint NOT NULL,
    PRIMARY KEY (batch_id, version_id)
);
CREATE INDEX file_moves_version_idx ON file_moves (version_id);

-- Two titles a person said are different films (Keep apart, or a split):
-- not offered for merging again. title_a is the smaller ID.
CREATE TABLE titles_kept_apart (
    title_a     bigint NOT NULL REFERENCES titles (id) ON DELETE CASCADE,
    title_b     bigint NOT NULL REFERENCES titles (id) ON DELETE CASCADE,
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (title_a, title_b),
    CHECK (title_a < title_b)
);
CREATE INDEX titles_kept_apart_b_idx ON titles_kept_apart (title_b);
