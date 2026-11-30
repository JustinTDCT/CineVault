-- 0032: a fingerprint AcoustID knows as several recordings, none named
-- like the song, is "ambiguous" (tried again after a week), not "not
-- found". The files called not found so far are looked up again with the
-- better choice (the song's name and length).
ALTER TABLE versions DROP CONSTRAINT versions_fp_state_check;
ALTER TABLE versions ADD CONSTRAINT versions_fp_state_check
    CHECK (fp_state IN ('matched', 'not_found', 'ambiguous', 'failed'));
UPDATE versions SET fp_state = NULL, fp_checked_at = NULL WHERE fp_state = 'not_found';
