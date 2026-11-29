-- Edition List version 4 (pkg/editionlist changes in the same commit), from
-- the first full research run: bonus-track and super deluxe releases are
-- Deluxe/Expanded, books get Deluxe/Collector's, Anniversary and Illustrated
-- editions, and albums get Spatial/Surround mixes (Dolby Atmos, 360 Reality
-- Audio, multichannel). Admins' own aliases on these entries are kept.
UPDATE edition_types SET
    media_types = media_types || '{book}',
    aliases = aliases || ARRAY(
        SELECT a FROM unnest(ARRAY['bonus track version', 'bonus tracks', 'bonus disc', 'bonus disc edition',
                                   'super deluxe', 'legacy edition', 'collector''s edition', 'collectors edition']) AS a
        WHERE NOT (a = ANY (edition_types.aliases)))
WHERE id = 'deluxe' AND builtin AND NOT ('book' = ANY (media_types));

UPDATE edition_types SET media_types = media_types || '{book}'
WHERE id = 'anniversary' AND builtin AND NOT ('book' = ANY (media_types));

INSERT INTO edition_types (id, display_name, short_label, media_types, aliases, sort_order, is_default, builtin) VALUES
    ('spatial', 'Spatial/Surround', 'Spatial', '{music}',
     '{spatial,"spatial audio","dolby atmos",atmos,"360 reality audio",surround,multichannel,quadraphonic,5.1}', 355, false, true),
    ('illustrated', 'Illustrated', 'Illustrated', '{book}', '{illustrated,"illustrated edition"}', 640, false, true)
ON CONFLICT (id) DO NOTHING;
