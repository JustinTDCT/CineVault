-- 0057: books and audiobooks (Book series spec, LIB-07): whether the
-- library shows a Series tab. On by default; only book and audiobook
-- libraries use it.
ALTER TABLE libraries ADD COLUMN book_series boolean NOT NULL DEFAULT true;
