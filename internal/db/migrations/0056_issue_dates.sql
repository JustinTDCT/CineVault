-- 0056: comic issues' release dates (LIB-06, 8 Dec). The issue's own file
-- (ComicInfo.xml Year, Month, Day) wins; else Comic Vine's on-sale date,
-- else its cover date (a month). Only comics use these.
ALTER TABLE tracks ADD COLUMN release_date date;
ALTER TABLE tracks ADD COLUMN release_precision text CHECK (release_precision IN ('day', 'month', 'year'));
ALTER TABLE tracks ADD COLUMN release_from text CHECK (release_from IN ('file', 'comicvine'));

-- When a comic series' issue dates were last asked of Comic Vine, and for
-- which volume (a new match asks again; so does a new issue file).
ALTER TABLE titles ADD COLUMN issue_dates_at timestamptz;
ALTER TABLE titles ADD COLUMN issue_dates_volume integer;
