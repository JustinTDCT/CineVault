-- 0051: Pictures, phase 2 (Pictures spec): clips and RAW files, edits kept
-- in CineVault, and scaffolding for faces and camera upload.

-- A clip (phone video) or a camera RAW file.
ALTER TABLE picture_info ADD COLUMN video boolean NOT NULL DEFAULT false;
ALTER TABLE picture_info ADD COLUMN raw boolean NOT NULL DEFAULT false;

-- What a person changed about a picture (a title: a RAW and JPEG pair is
-- one picture), never written into its files and kept through rescans.
-- taken_at null: the file's date. place_set: the place is this one (its
-- names and position, or none when they're null) rather than the file's.
CREATE TABLE picture_edits (
    title_id        bigint PRIMARY KEY REFERENCES titles (id) ON DELETE CASCADE,
    taken_at        timestamp,
    taken_precision text NOT NULL DEFAULT 'time' CHECK (taken_precision IN ('time', 'day', 'month', 'year')),
    place_set       boolean NOT NULL DEFAULT false,
    latitude        double precision,
    longitude       double precision,
    place           text,
    region          text,
    country         text,
    country_code    text,
    rotate          smallint NOT NULL DEFAULT 0 CHECK (rotate IN (0, 90, 180, 270)),
    updated_at      timestamptz NOT NULL DEFAULT now()
);

-- Faces (scaffold; Pictures spec): the people found in pictures, matched on
-- this server only.
CREATE TABLE people (
    id         bigserial PRIMARY KEY,
    name       text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE faces (
    id         bigserial PRIMARY KEY,
    version_id bigint NOT NULL REFERENCES versions (id) ON DELETE CASCADE,
    person_id  bigint REFERENCES people (id) ON DELETE SET NULL,
    -- The face's box as fractions of the picture: {"x", "y", "w", "h"}.
    box        jsonb NOT NULL,
    embedding  real[],
    confidence real,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX faces_version ON faces (version_id);
CREATE INDEX faces_person ON faces (person_id) WHERE person_id IS NOT NULL;

-- Camera upload (scaffold): where uploads into a Pictures library go, a
-- folder inside the library the server can write to.
ALTER TABLE libraries ADD COLUMN upload_folder text;
