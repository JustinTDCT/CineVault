-- 0036: films taken out of a collection by hand, so making collections from
-- TMDb doesn't put them back. Adding one again by hand clears it.
CREATE TABLE collection_removed (
    collection_id bigint NOT NULL REFERENCES collections (id) ON DELETE CASCADE,
    kind          text NOT NULL,
    tmdb_id       integer NOT NULL,
    PRIMARY KEY (collection_id, kind, tmdb_id)
);
