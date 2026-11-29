-- 0018: the CineVault Cache's combined record (cache decision 16, decision
-- 0004). Details it carries are written into the title's own fields (unless
-- edited or locked); the rest (ratings, artwork, awards, network…) is kept
-- here and shown only while the server is subscribed.
ALTER TABLE titles ADD COLUMN cache_extra jsonb;
