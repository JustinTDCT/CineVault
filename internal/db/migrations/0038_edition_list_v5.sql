-- Edition List version 5 (pkg/editionlist changes in the same commit), from
-- the first research run with Claude Haiku 5.5: albums' and books' "Special
-- Edition" and "(With DVD)" are Deluxe/Expanded, and books' "2nd ed.", "2d
-- ed." and "New edition" are Revised. Admins' own aliases are kept.
UPDATE edition_types SET aliases = aliases || ARRAY(
        SELECT a FROM unnest(ARRAY['special edition', 'with dvd', 'cd dvd']) AS a
        WHERE NOT (a = ANY (edition_types.aliases)))
WHERE id = 'deluxe' AND builtin;

UPDATE edition_types SET aliases = aliases || ARRAY(
        SELECT a FROM unnest(ARRAY['2nd edition', '2nd ed', '2d ed', 'second edition', 'new edition', 'new ed']) AS a
        WHERE NOT (a = ANY (edition_types.aliases)))
WHERE id = 'revised' AND builtin;
