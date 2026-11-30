-- Accounts (accounts-and-sharing spec, phase 1). One owner per server;
-- household members, children and guests come with it. Passwords and PINs
-- are PBKDF2 hashes (internal/auth). Children and guests are made in phase
-- 3; their columns are here so the table doesn't change shape later.
CREATE TABLE users (
    id             bigserial PRIMARY KEY,
    kind           text NOT NULL CHECK (kind IN ('owner', 'member', 'child', 'guest')),
    parent_id      bigint REFERENCES users (id) ON DELETE SET NULL,
    name           text NOT NULL CHECK (name <> '' AND char_length(name) <= 60),
    email          text UNIQUE CHECK (email = lower(email) AND email LIKE '%@%'),
    password_hash  text,
    pin_hash       text,
    is_admin       boolean NOT NULL DEFAULT false,
    rating_region  text,
    age_limit      text,
    allow_unrated  boolean NOT NULL DEFAULT false,
    created_at     timestamptz NOT NULL DEFAULT now(),
    disabled_at    timestamptz,
    -- Owners and members sign in, so they have an email and a password.
    CHECK (kind NOT IN ('owner', 'member') OR (email IS NOT NULL AND password_hash IS NOT NULL)),
    CHECK (kind <> 'owner' OR is_admin)
);
CREATE UNIQUE INDEX users_one_owner ON users ((true)) WHERE kind = 'owner';

-- A signed-in device (browser). Only a SHA-256 of the cookie is stored.
CREATE TABLE device_sessions (
    token_sha256  bytea PRIMARY KEY,
    user_id       bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at    timestamptz NOT NULL DEFAULT now(),
    last_seen_at  timestamptz NOT NULL DEFAULT now(),
    expires_at    timestamptz NOT NULL
);
CREATE INDEX device_sessions_expires ON device_sessions (expires_at);

-- The profile chosen on a device in "Who's watching?". It ends with the
-- browser (a session cookie) or after 2 hours without use.
CREATE TABLE profile_sessions (
    token_sha256         bytea PRIMARY KEY,
    device_token_sha256  bytea NOT NULL REFERENCES device_sessions (token_sha256) ON DELETE CASCADE,
    user_id              bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at           timestamptz NOT NULL DEFAULT now(),
    last_seen_at         timestamptz NOT NULL DEFAULT now(),
    expires_at           timestamptz NOT NULL
);
CREATE INDEX profile_sessions_expires ON profile_sessions (expires_at);
