-- How recent "Recently released" is on a library's Recommended tab, in
-- days (Library recommendations spec, 8 Dec); null is the default, 30.
ALTER TABLE libraries ADD COLUMN released_days integer CHECK (released_days BETWEEN 1 AND 3650);
