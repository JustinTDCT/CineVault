-- 0055: Home videos (Home videos spec, LIB-04): when personal videos and
-- adult clips were recorded, where, their folders as events, and names for
-- camera files.

-- Per library: folders shown as events, and recorded-on dates read and
-- shown. Both on by default; only personal and adult clip libraries use them.
ALTER TABLE libraries ADD COLUMN video_events boolean NOT NULL DEFAULT true;
ALTER TABLE libraries ADD COLUMN video_dates boolean NOT NULL DEFAULT true;

-- What a video file says about itself. recorded_at is the clock as it
-- showed (no time zone); recorded_from is 'file' (its tags) or 'name' (a
-- date in its file name). folder is its folder inside the library ('' for
-- the top folder). camera_named: its file name is a camera's (IMG_1234),
-- so its title is named by its date. tag_title and tag_description are a
-- title and description stored inside it.
CREATE TABLE video_info (
    version_id         bigint PRIMARY KEY REFERENCES versions (id) ON DELETE CASCADE,
    recorded_at        timestamp,
    recorded_precision text NOT NULL DEFAULT 'time' CHECK (recorded_precision IN ('time', 'day', 'month', 'year')),
    recorded_from      text CHECK (recorded_from IN ('file', 'name')),
    latitude           double precision,
    longitude          double precision,
    place              text,
    region             text,
    country            text,
    country_code       text,
    camera             text,
    folder             text NOT NULL DEFAULT '',
    camera_named       boolean NOT NULL DEFAULT false,
    tag_title          text,
    tag_description    text
);
CREATE INDEX video_info_folder_idx ON video_info (folder);

-- What a person changed (a title), never written into its files and kept
-- through rescans. recorded_at null: the file's date. place_set: the place
-- is this one (none when its names and position are null).
CREATE TABLE video_edits (
    title_id           bigint PRIMARY KEY REFERENCES titles (id) ON DELETE CASCADE,
    recorded_at        timestamp,
    recorded_precision text NOT NULL DEFAULT 'time' CHECK (recorded_precision IN ('time', 'day', 'month', 'year')),
    place_set          boolean NOT NULL DEFAULT false,
    latitude           double precision,
    longitude          double precision,
    place              text,
    region             text,
    country            text,
    country_code       text,
    updated_at         timestamptz NOT NULL DEFAULT now()
);

-- One row per title in a personal or adult clip library: what people see.
-- Hand edits over the title's earliest-recorded file (its first file when
-- none has a date); no dates when the library's are off; no place for
-- adult clips.
CREATE VIEW home_videos AS
SELECT t.id AS title_id, t.library_id, l.kind, l.video_events AS events_on,
       COALESCE(f.folder, '') AS folder,
       CASE WHEN NOT l.video_dates THEN NULL ELSE COALESCE(ve.recorded_at, f.recorded_at) END AS recorded_at,
       CASE WHEN ve.recorded_at IS NOT NULL THEN ve.recorded_precision ELSE COALESCE(f.recorded_precision, 'time') END AS recorded_precision,
       CASE WHEN NOT l.video_dates THEN NULL WHEN ve.recorded_at IS NOT NULL THEN 'hand' ELSE f.recorded_from END AS recorded_from,
       CASE WHEN l.kind <> 'personal' THEN NULL WHEN ve.place_set THEN ve.latitude ELSE f.latitude END AS latitude,
       CASE WHEN l.kind <> 'personal' THEN NULL WHEN ve.place_set THEN ve.longitude ELSE f.longitude END AS longitude,
       CASE WHEN l.kind <> 'personal' THEN NULL WHEN ve.place_set THEN ve.place ELSE f.place END AS place,
       CASE WHEN l.kind <> 'personal' THEN NULL WHEN ve.place_set THEN ve.region ELSE f.region END AS region,
       CASE WHEN l.kind <> 'personal' THEN NULL WHEN ve.place_set THEN ve.country ELSE f.country END AS country,
       CASE WHEN l.kind <> 'personal' THEN NULL ELSE f.camera END AS camera,
       COALESCE(f.camera_named, false) AS camera_named,
       f.version_id
FROM titles t
JOIN libraries l ON l.id = t.library_id AND l.kind IN ('personal', 'adult_clip')
LEFT JOIN LATERAL (
    SELECT vi.*, v.id AS vid FROM editions e
    JOIN versions v ON v.edition_id = e.id
    JOIN video_info vi ON vi.version_id = v.id
    WHERE e.title_id = t.id AND v.missing_since IS NULL
    ORDER BY vi.recorded_at NULLS LAST, v.id
    LIMIT 1) f ON true
LEFT JOIN video_edits ve ON ve.title_id = t.id;
