-- 0050: music (Music spec): album types and artist IDs, artist pages,
-- playlists, and counting song plays.

-- MusicBrainz's release group type, lower case: "album", "ep", "single",
-- "album · live", "album · compilation"…; null until known. artist_mbid is
-- the album artist's MusicBrainz ID (the first credited).
ALTER TABLE titles ADD COLUMN release_type text;
ALTER TABLE titles ADD COLUMN artist_mbid uuid;
CREATE INDEX titles_artist_lower ON titles (lower(artist)) WHERE media_type = 'music';

-- One row per artist name (any case): what the artist page shows.
CREATE TABLE artists (
    id             bigserial PRIMARY KEY,
    name_key       text NOT NULL UNIQUE, -- lower(name)
    name           text NOT NULL,
    musicbrainz_id uuid,
    wikidata_id    text,
    bio            text NOT NULL DEFAULT '',
    bio_url        text NOT NULL DEFAULT '',
    -- photo_from: 'folder' (photo_path), 'commons' or 'wikipedia'
    -- (photo_url), or '' (album covers).
    photo_from     text NOT NULL DEFAULT '',
    photo_path     text NOT NULL DEFAULT '',
    photo_url      text NOT NULL DEFAULT '',
    looked_up_at   timestamptz,
    lookup_error   text NOT NULL DEFAULT ''
);

-- Playlists work like channels (0047): a person's own, shared with
-- everyone or picked people, or server-wide (made by an admin).
CREATE TABLE playlists (
    id          bigserial PRIMARY KEY,
    name        text NOT NULL CHECK (name <> ''),
    description text NOT NULL DEFAULT '',
    owner_id    bigint REFERENCES users (id) ON DELETE CASCADE,
    scope       text NOT NULL DEFAULT 'personal' CHECK (scope IN ('personal', 'shared', 'server')),
    share_with  text NOT NULL DEFAULT 'everyone' CHECK (share_with IN ('everyone', 'picked')),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE playlist_picks (
    playlist_id bigint NOT NULL REFERENCES playlists (id) ON DELETE CASCADE,
    user_id     bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    PRIMARY KEY (playlist_id, user_id)
);

CREATE TABLE playlist_members (
    playlist_id bigint NOT NULL REFERENCES playlists (id) ON DELETE CASCADE,
    user_id     bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    state       text NOT NULL CHECK (state IN ('added', 'hidden')),
    PRIMARY KEY (playlist_id, user_id)
);

-- A playlist's songs, in order. A song is a track (any of its files plays).
CREATE TABLE playlist_items (
    id          bigserial PRIMARY KEY,
    playlist_id bigint NOT NULL REFERENCES playlists (id) ON DELETE CASCADE,
    position    integer NOT NULL,
    track_id    bigint NOT NULL REFERENCES tracks (id) ON DELETE CASCADE,
    added_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX playlist_items_order ON playlist_items (playlist_id, position);

-- Song plays are rows in plays with the song's file.
CREATE INDEX plays_user_version ON plays (user_id, version_id);
