-- Edition List version 3: "remixed" is an alias of the Extended/Remix
-- edition, so "Vapor Trails Remixed" is the remix of Vapor Trails.
-- pkg/editionlist changes in the same commit.
UPDATE edition_types
SET aliases = aliases || '{remixed}'
WHERE id = 'extended_mix' AND builtin AND NOT ('remixed' = ANY (aliases));
