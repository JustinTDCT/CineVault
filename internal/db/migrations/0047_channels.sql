-- 0047: Channels (Channels spec, phase 1). Subscribers only: without a
-- subscription nothing here is shown or built, but nothing is deleted.

CREATE TABLE channels (
    id             bigserial PRIMARY KEY,
    -- One numbering for the whole server (decision 14).
    number         integer NOT NULL UNIQUE CHECK (number > 0),
    name           text NOT NULL CHECK (name <> ''),
    -- Whose it is: a person's, or the server's (null: made by an admin
    -- for everyone).
    owner_id       bigint REFERENCES users (id) ON DELETE CASCADE,
    -- personal: just the owner; shared: offered to others (share_with);
    -- server: everyone on the server (made by an admin).
    scope          text NOT NULL DEFAULT 'personal' CHECK (scope IN ('personal', 'shared', 'server')),
    share_with     text NOT NULL DEFAULT 'everyone' CHECK (share_with IN ('everyone', 'picked')),
    rules          jsonb NOT NULL,
    record_history boolean NOT NULL DEFAULT false,
    -- The live schedule's place: seed, round, position (channels.Cursor).
    cursor         jsonb NOT NULL DEFAULT '{}',
    -- The channel's rating (highest of what it plays), in the server's
    -- region; '' when nothing it plays is rated.
    rating         text NOT NULL DEFAULT '',
    item_count     integer NOT NULL DEFAULT 0,
    total_seconds  double precision NOT NULL DEFAULT 0,
    -- Set when the rules or the libraries changed: the items and the
    -- schedule ahead are made again.
    stale          boolean NOT NULL DEFAULT true,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now()
);

-- Picked people a shared channel is offered to.
CREATE TABLE channel_picks (
    channel_id bigint NOT NULL REFERENCES channels (id) ON DELETE CASCADE,
    user_id    bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    PRIMARY KEY (channel_id, user_id)
);

-- A person's own list: shared channels they added, server-wide ones they
-- hid.
CREATE TABLE channel_members (
    channel_id bigint NOT NULL REFERENCES channels (id) ON DELETE CASCADE,
    user_id    bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    state      text NOT NULL CHECK (state IN ('added', 'hidden')),
    PRIMARY KEY (channel_id, user_id)
);

-- What a channel can play, from its rules (made again when stale).
CREATE TABLE channel_items (
    channel_id bigint NOT NULL REFERENCES channels (id) ON DELETE CASCADE,
    version_id bigint NOT NULL REFERENCES versions (id) ON DELETE CASCADE,
    title_id   bigint NOT NULL REFERENCES titles (id) ON DELETE CASCADE,
    episode_id bigint REFERENCES episodes (id) ON DELETE CASCADE,
    track_id   bigint REFERENCES tracks (id) ON DELETE CASCADE,
    seconds    double precision NOT NULL,
    media_type text NOT NULL,
    released   text NOT NULL DEFAULT '',
    season     integer NOT NULL DEFAULT 0,
    episode    integer NOT NULL DEFAULT 0,
    disc       integer NOT NULL DEFAULT 0,
    track      integer NOT NULL DEFAULT 0,
    PRIMARY KEY (channel_id, version_id)
);

-- The live schedule, kept 48 hours ahead; the same for everyone.
CREATE TABLE channel_schedule (
    channel_id bigint NOT NULL REFERENCES channels (id) ON DELETE CASCADE,
    starts_at  timestamptz NOT NULL,
    seconds    double precision NOT NULL,
    version_id bigint NOT NULL REFERENCES versions (id) ON DELETE CASCADE,
    title_id   bigint NOT NULL REFERENCES titles (id) ON DELETE CASCADE,
    episode_id bigint REFERENCES episodes (id) ON DELETE CASCADE,
    track_id   bigint REFERENCES tracks (id) ON DELETE CASCADE,
    PRIMARY KEY (channel_id, starts_at)
);

-- A person's On demand place in a channel.
CREATE TABLE channel_ondemand (
    channel_id       bigint NOT NULL REFERENCES channels (id) ON DELETE CASCADE,
    user_id          bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    cursor           jsonb NOT NULL,
    version_id       bigint REFERENCES versions (id) ON DELETE SET NULL,
    position_seconds double precision NOT NULL DEFAULT 0,
    updated_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (channel_id, user_id)
);
