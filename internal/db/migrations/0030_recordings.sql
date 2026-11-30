-- 0030: each song's and music video's MusicBrainz recording, found by its
-- audio fingerprint (Chromaprint's fpcalc, looked up on AcoustID), and
-- explicit or clean marks other servers' files gave that recording,
-- shared through the CineVault Cache. A file's own mark (explicit) always
-- wins over a shared one (explicit_shared). README: "Recordings and
-- fingerprints".
ALTER TABLE versions
    ADD COLUMN mb_recording_id text,
    ADD COLUMN fp_state text CHECK (fp_state IN ('matched', 'not_found', 'failed')),
    ADD COLUMN fp_checked_at timestamptz,
    ADD COLUMN explicit_shared boolean;
CREATE INDEX versions_fp_due ON versions (id) WHERE fp_checked_at IS NULL;
