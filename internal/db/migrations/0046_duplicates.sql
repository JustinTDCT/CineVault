-- 0046: the Duplicates page (Duplicates spec). A run compares the pHashes
-- of the chosen libraries' files (all: none listed) and keeps the groups
-- it found; only the latest run is kept. What the person decided for a
-- group (Ignore, Merge, Delete) is kept by the group's key (its kind and
-- files), so the next run doesn't ask again; a delete that couldn't remove
-- every file stays listed with the files to delete by hand.
CREATE TABLE duplicate_runs (
    id          bigserial PRIMARY KEY,
    library_ids bigint[] NOT NULL DEFAULT '{}',
    started_at  timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz,
    error       text,
    -- files compared; of them with a Deep scan; files in the libraries
    -- with no pHash yet
    files       integer NOT NULL DEFAULT 0,
    deep_files  integer NOT NULL DEFAULT 0,
    unhashed    integer NOT NULL DEFAULT 0
);

CREATE TABLE duplicate_groups (
    id          bigserial PRIMARY KEY,
    run_id      bigint NOT NULL REFERENCES duplicate_runs (id) ON DELETE CASCADE,
    group_key   text NOT NULL,
    kind        text NOT NULL CHECK (kind IN ('same', 'trimmed', 'cut', 'picture')),
    version_ids bigint[] NOT NULL,
    shared      real
);
CREATE INDEX duplicate_groups_run ON duplicate_groups (run_id);

CREATE TABLE duplicate_decisions (
    group_key       text PRIMARY KEY,
    kind            text NOT NULL,
    version_ids     bigint[] NOT NULL,
    action          text NOT NULL CHECK (action IN ('ignore', 'merge', 'delete')),
    keep_version_id bigint,
    -- done, or delete_failed: some files couldn't be removed (they were
    -- merged instead); failures lists them: [{"path", "error"}]
    state           text NOT NULL DEFAULT 'done' CHECK (state IN ('done', 'delete_failed')),
    failures        jsonb NOT NULL DEFAULT '[]',
    note            text NOT NULL DEFAULT '',
    user_id         bigint REFERENCES users (id) ON DELETE SET NULL,
    decided_at      timestamptz NOT NULL DEFAULT now()
);
