-- 0031: look up again every file migration 0030's first lookups called
-- "not found". They asked AcoustID for metadata it didn't recognise (a
-- literal "+" between the meta values), so every answer came back without
-- recordings.
UPDATE versions SET fp_state = NULL, fp_checked_at = NULL, mb_recording_id = NULL
WHERE fp_state = 'not_found';
