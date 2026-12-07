-- 0048: channels a person pinned to the side menu (owner, 6 Dec). The
-- side menu shows one Channels line (the Guide) and, under it, the
-- person's pinned channels.
CREATE TABLE channel_pins (
    channel_id bigint NOT NULL REFERENCES channels (id) ON DELETE CASCADE,
    user_id    bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    pinned_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (channel_id, user_id)
);
