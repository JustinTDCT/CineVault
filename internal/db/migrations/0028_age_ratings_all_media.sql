-- 0028: age ratings for books, comics, music and music videos.
--
-- A file can say it's explicit or clean (music, music videos: its edition,
-- an iTunes advisory tag, "(Explicit)" in its name) or carry an age (a
-- comic's ComicInfo.xml AgeRating). A title can get an age from its
-- metadata sources (Google Books, Open Library) or the cache. A library
-- can say what its titles with no rating count as. See the README's
-- "Age ratings for every library".
ALTER TABLE versions ADD COLUMN explicit boolean;
ALTER TABLE versions ADD COLUMN file_age smallint CHECK (file_age BETWEEN 0 AND 21);
ALTER TABLE titles ADD COLUMN min_age smallint CHECK (min_age BETWEEN 0 AND 21);
ALTER TABLE titles ADD COLUMN min_age_source text;
ALTER TABLE libraries ADD COLUMN unrated_min_age smallint CHECK (unrated_min_age BETWEEN 0 AND 21);

-- What's already known from editions: the Explicit and Clean editions.
UPDATE versions v SET explicit = (e.edition_type_id = 'explicit')
FROM editions e WHERE e.id = v.edition_id AND e.edition_type_id IN ('explicit', 'clean');
