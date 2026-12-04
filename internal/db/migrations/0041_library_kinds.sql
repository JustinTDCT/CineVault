-- 0041: kinds of library beyond their media type. A kind decides whether
-- titles are looked up online, whether they always count as 18+, and
-- whether they stay out of shared places (Home's spotlight and Recently
-- added, TMDb collections, the CineVault Cache). Personal videos, adult
-- clips and adult movies are films underneath (media type "movie"), so
-- editions, playback and analysis work as for any film.
--   personal     Personal videos: home videos, not looked up
--   adult_clip   Adult clips: not looked up, always 18+
--   adult_movie  Adult movies (released films): looked up on TMDb with its
--                adult titles, always 18+
-- Every other library's kind is its media type.
ALTER TABLE libraries ADD COLUMN kind text;
UPDATE libraries SET kind = media_type;
ALTER TABLE libraries ALTER COLUMN kind SET NOT NULL;
ALTER TABLE libraries ADD CONSTRAINT libraries_kind_check CHECK (
    kind = media_type OR (media_type = 'movie' AND kind IN ('personal', 'adult_clip', 'adult_movie')));

-- A library made without a kind gets its media type.
CREATE FUNCTION libraries_default_kind() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.kind IS NULL THEN
        NEW.kind := NEW.media_type;
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER libraries_default_kind BEFORE INSERT ON libraries
    FOR EACH ROW EXECUTE FUNCTION libraries_default_kind();
