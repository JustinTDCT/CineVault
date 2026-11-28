-- 0014: what each library draws on its posters (the overlay designer in
-- Settings → Libraries). NULL: the default layout for the library's kind.
ALTER TABLE libraries ADD COLUMN poster_overlays jsonb;
