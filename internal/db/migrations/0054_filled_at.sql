-- When the background pass last filled in what matching didn't keep (8 Dec):
-- a music video's genres from MusicBrainz, an album's full release date.
-- Null: not yet. A music video matched to a new recording goes back to null.
ALTER TABLE titles ADD COLUMN filled_at timestamptz;
