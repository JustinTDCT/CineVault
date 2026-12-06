-- 0044: subtitle downloads through the CineVault Cache (Subtitle downloads
-- spec). A library can want its own languages (NULL: the server's).
ALTER TABLE libraries ADD COLUMN subtitle_languages text[];

-- Each subtitle downloaded for a file. path is where it was written: beside
-- the video when that folder can be written, else the data folder.
CREATE TABLE subtitle_downloads (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    version_id  bigint NOT NULL REFERENCES versions (id) ON DELETE CASCADE,
    language    text NOT NULL,
    forced      boolean NOT NULL DEFAULT false,
    sdh         boolean NOT NULL DEFAULT false,
    cache_id    text NOT NULL,
    release     text NOT NULL DEFAULT '',
    score       integer NOT NULL,
    hash_match  boolean NOT NULL DEFAULT false,
    path        text NOT NULL,
    shift_ms    integer NOT NULL DEFAULT 0,
    by_hand     boolean NOT NULL DEFAULT false,
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (version_id, language, forced)
);

-- What the background job knows about each file and wanted language:
-- present (the file has it, inside, beside or downloaded), missing (search
-- again at next_at) or gave_up. checked_size is the file's size when it
-- was checked, so a replaced file is checked again.
CREATE TABLE subtitle_wants (
    version_id    bigint NOT NULL REFERENCES versions (id) ON DELETE CASCADE,
    language      text NOT NULL,
    forced        boolean NOT NULL DEFAULT false,
    state         text NOT NULL CHECK (state IN ('present', 'missing', 'gave_up')),
    tries         integer NOT NULL DEFAULT 0,
    next_at       timestamptz,
    checked_size  bigint NOT NULL,
    last_error    text,
    updated_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (version_id, language, forced)
);
CREATE INDEX subtitle_wants_next_idx ON subtitle_wants (next_at) WHERE state = 'missing';
