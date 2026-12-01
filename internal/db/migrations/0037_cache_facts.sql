-- How well each fact of an edition is backed, as the CineVault Cache sends it
-- (cache decision 24): {"runtime": {"status": "confirmed", "sources": ["s2"]}}.
ALTER TABLE editions ADD COLUMN cache_facts jsonb;
