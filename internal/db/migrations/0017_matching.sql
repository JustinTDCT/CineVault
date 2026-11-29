-- 0017: better matching (docs/decisions/0003).
--
-- IDs from file and folder names, .plexmatch and .nfo files: tmdb_id was
-- already filled from {tmdb-…}; IMDb and TVDB IDs are kept here until the
-- matcher turns them into a TMDb ID. A show's TVDB series goes in tvdb_id
-- (there since 0001), for TVDB episode orders.
ALTER TABLE titles
    ADD COLUMN hint_imdb_id     text,
    -- A show's episode order: NULL or 'tmdb' (TMDb's aired order),
    -- 'tmdb-group:<id>' (a TMDb episode group), or 'tvdb:<type>' (TVDB's
    -- official, dvd, absolute… order).
    ADD COLUMN episode_order    text,
    -- When a lookup last ran for the title, for retrying "not found".
    ADD COLUMN match_checked_at timestamptz,
    -- IDs an album's or comic's files carry (Picard's MusicBrainz tags,
    -- ComicInfo.xml's Comic Vine link), looked up before any search.
    ADD COLUMN hint_mb_release_group text,
    ADD COLUMN hint_mb_release       text,
    ADD COLUMN hint_comicvine_volume integer,
    ADD COLUMN hint_comicvine_issue  integer;

-- "review": a close match that wasn't certain enough to take; Fix Match
-- shows the candidates.
ALTER TABLE titles DROP CONSTRAINT IF EXISTS titles_match_status_check;
ALTER TABLE titles ADD CONSTRAINT titles_match_status_check
    CHECK (match_status IN ('unmatched', 'matched', 'not_found', 'error', 'review'));

-- How often titles that weren't found are looked up again, in days (0:
-- never), and when that last ran.
ALTER TABLE libraries
    ADD COLUMN retry_not_found_days integer NOT NULL DEFAULT 7 CHECK (retry_not_found_days BETWEEN 0 AND 365),
    ADD COLUMN not_found_retried_at timestamptz;

-- Where an episode's details came from ('tmdb', 'tvdb'): an episode with
-- none is fetched again. TVDB episodes have no TMDb ID.
ALTER TABLE episodes ADD COLUMN details_from text;
UPDATE episodes SET details_from = 'tmdb' WHERE tmdb_id IS NOT NULL;
