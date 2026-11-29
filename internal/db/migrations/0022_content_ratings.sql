-- Each country's age rating ("US" "R", "GB" "15") from TMDb, for every
-- server, subscribed or not: [{"country": "US", "rating": "R"}]. NULL means
-- not fetched yet (titles matched before this; the next match fetches them);
-- [] means TMDb has none. Subscribers' cache records carry their own list,
-- which wins (cache_extra.content_ratings).
ALTER TABLE titles ADD COLUMN content_ratings jsonb;
