-- 0040: perceptual hashes of videos (Settings → Analysis → Gather pHash),
-- gathered in the background after files are ingested.

-- One row per file once it's been hashed or queued by hand. quick is nine
-- hashes spread from 10% to 90% of the file; deep (Deep scan) is one hash
-- every deep_step seconds from the start. Each hash is 8 big-endian bytes;
-- 0 is a blank or unreadable frame. size_bytes is the file's size when
-- hashed: a file that changed is hashed again.
CREATE TABLE version_phash (
    version_id        bigint PRIMARY KEY REFERENCES versions (id) ON DELETE CASCADE,
    size_bytes        bigint NOT NULL,
    duration_seconds  double precision,
    quick             bytea,
    quick_at          timestamptz,
    deep              bytea,
    deep_step         real,
    deep_at           timestamptz,
    -- 'done' or 'failed' (tried again after 30 days, or when queued by hand)
    state             text NOT NULL DEFAULT 'done' CHECK (state IN ('done', 'failed')),
    error             text,
    -- Run now: hash this file whatever the settings say (and deep scan it
    -- when want_deep).
    queued            boolean NOT NULL DEFAULT false,
    want_deep         boolean NOT NULL DEFAULT false,
    updated_at        timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX version_phash_queued_idx ON version_phash (version_id) WHERE queued;
