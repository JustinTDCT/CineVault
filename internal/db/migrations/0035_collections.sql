-- 0035: collections (docs/specs/collections-and-viewing-orders.md). A
-- collection groups titles across libraries, owned or not, and has its own
-- orders: release, name and date added worked out when read, and custom
-- orders stored here with their sections.
CREATE TABLE collections (
    id                 bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name               text NOT NULL CHECK (name <> ''),
    description        text NOT NULL DEFAULT '',
    -- Made from this TMDb collection (auto-creation); null when made by hand.
    tmdb_collection_id integer UNIQUE,
    -- How its titles show in library grids: both (the members and the
    -- collection's card), card (the card only) or members (no card).
    display            text NOT NULL DEFAULT 'both' CHECK (display IN ('both', 'card', 'members')),
    -- release, name, added or custom:<order id>.
    default_order      text NOT NULL DEFAULT 'release',
    poster_url         text NOT NULL DEFAULT '',
    backdrop_url       text NOT NULL DEFAULT '',
    -- When TMDb's list of the collection's films was last read.
    fetched_at         timestamptz,
    created_at         timestamptz NOT NULL DEFAULT now()
);

-- What's in a collection. An entry is a TMDb movie or show (owned when any
-- library has a title with that ID, a placeholder otherwise), or one title
-- with no TMDb ID (title_id). The name, year, poster and overview are kept
-- for placeholders.
CREATE TABLE collection_entries (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    collection_id bigint NOT NULL REFERENCES collections (id) ON DELETE CASCADE,
    kind          text NOT NULL CHECK (kind IN ('movie', 'tv')),
    tmdb_id       integer,
    title_id      bigint REFERENCES titles (id) ON DELETE CASCADE,
    name          text NOT NULL DEFAULT '',
    year          integer,
    release_date  date,
    poster_url    text NOT NULL DEFAULT '',
    overview      text NOT NULL DEFAULT '',
    added_at      timestamptz NOT NULL DEFAULT now(),
    CHECK ((tmdb_id IS NULL) <> (title_id IS NULL))
);
CREATE UNIQUE INDEX collection_entries_tmdb ON collection_entries (collection_id, kind, tmdb_id) WHERE tmdb_id IS NOT NULL;
CREATE UNIQUE INDEX collection_entries_title ON collection_entries (collection_id, title_id) WHERE title_id IS NOT NULL;
CREATE INDEX collection_entries_by_tmdb ON collection_entries (kind, tmdb_id);

-- Custom orders: entries and section headings in order. Entries not placed
-- follow at the end, so new members always show.
CREATE TABLE collection_orders (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    collection_id bigint NOT NULL REFERENCES collections (id) ON DELETE CASCADE,
    name          text NOT NULL CHECK (name <> ''),
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE collection_order_items (
    order_id bigint NOT NULL REFERENCES collection_orders (id) ON DELETE CASCADE,
    position integer NOT NULL,
    entry_id bigint REFERENCES collection_entries (id) ON DELETE CASCADE,
    section  text,
    PRIMARY KEY (order_id, position),
    CHECK ((entry_id IS NULL) <> (section IS NULL))
);

-- Each person's chosen order per collection (user_id null before accounts).
CREATE TABLE collection_choices (
    user_id       bigint REFERENCES users (id) ON DELETE CASCADE,
    collection_id bigint NOT NULL REFERENCES collections (id) ON DELETE CASCADE,
    chosen        text NOT NULL
);
CREATE UNIQUE INDEX collection_choices_one ON collection_choices (COALESCE(user_id, 0), collection_id);

-- TMDb collections an admin deleted, so auto-creation doesn't make them again.
CREATE TABLE collections_dismissed (
    tmdb_collection_id integer PRIMARY KEY
);
