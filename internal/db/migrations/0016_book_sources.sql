-- 0016: more sources for books and audiobooks (docs/decisions/0002).
--
-- asin and isbn are exact IDs the files carry (an audiobook's Audible ASIN
-- in its name or tags, an EPUB's ISBN), looked up before any search.
-- google_books_id is the Google Books volume of a book Open Library doesn't
-- have. match_source names where the match came from ("Open Library",
-- "Google Books", "Audible"), to credit it; only Open Library matches have
-- a CineVault Cache key, so the others stay on this server.

ALTER TABLE titles
    ADD COLUMN asin            text,
    ADD COLUMN isbn            text,
    ADD COLUMN google_books_id text,
    ADD COLUMN match_source    text;
