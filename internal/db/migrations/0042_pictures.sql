-- 0042: Pictures libraries. A picture is a title with one file, read from
-- the file alone (never looked up online) and organised by the person; it's
-- sorted and grouped by its type, when it was taken and where.
-- Edition List version 6 (pkg/editionlist changes in the same commit):
-- a picture's one edition is Original.

ALTER TABLE libraries DROP CONSTRAINT libraries_media_type_check;
ALTER TABLE libraries ADD CONSTRAINT libraries_media_type_check
    CHECK (media_type IN ('movie', 'tv', 'music', 'musicvideo', 'audiobook', 'book', 'comic', 'picture'));

ALTER TABLE titles DROP CONSTRAINT titles_media_type_check;
ALTER TABLE titles ADD CONSTRAINT titles_media_type_check
    CHECK (media_type IN ('movie', 'tv', 'music', 'musicvideo', 'audiobook', 'book', 'comic', 'picture'));

UPDATE edition_types SET media_types = media_types || '{picture}'
WHERE id = 'original' AND builtin AND NOT ('picture' = ANY (media_types));

-- What a picture file says about itself. taken_at is the camera's clock
-- (no time zone); taken_from_file is true when the picture had no date in
-- it and taken_at is the file's modified time instead. place, region and
-- country name the nearest town to latitude and longitude, from CineVault's
-- built-in copy of GeoNames (nothing is sent anywhere).
CREATE TABLE picture_info (
    version_id       bigint PRIMARY KEY REFERENCES versions (id) ON DELETE CASCADE,
    format           text NOT NULL,
    width            integer,
    height           integer,
    taken_at         timestamp NOT NULL,
    taken_from_file  boolean NOT NULL DEFAULT false,
    camera           text,
    orientation      smallint,
    latitude         double precision,
    longitude        double precision,
    place            text,
    region           text,
    country          text,
    country_code     text
);
CREATE INDEX picture_info_taken_idx ON picture_info (taken_at);
