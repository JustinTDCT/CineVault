-- 0029: which version of the scanner last read each file. A scan skips a
-- file whose path and size haven't changed, unless the scanner has since
-- learned to read more from that kind of file (scan.ReadVersions): then
-- it's read once more. Version 1 reads explicit and clean marks (music,
-- music videos) and ComicInfo ages (comics), from migration 0028.
ALTER TABLE versions ADD COLUMN read_version smallint NOT NULL DEFAULT 0;
