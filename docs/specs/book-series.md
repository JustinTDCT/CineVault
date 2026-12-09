# Books and audiobooks: series, authors and up next (LIB-07)

Draft 1, 9 Dec 2026. Decisions complete (owner, 9 Dec: 1–6 yes). Tried on .60 9 Dec: all ✓; then the missing-book card was redrawn to match the covers' shape (a dashed outline with the number) and Up next got its countdown.

Audiobooks and ebooks already know their author, series and number in it (from their files, Audible, Open Library or Google Books), and an audiobook's edition (Unabridged, Abridged, Dramatized). This adds pages to see a series and an author's books together, and the next book when one ends.

## Decisions (owner, 9 Dec)

1. **Series page** (`/libraries/{id}/series/{name}`): the series' books in order, with the author, how many books, **Continue the series** (the first book you haven't finished, or the one you're partway through) and the gaps ("Book 3 isn't in your library": whole numbers from 1 to the highest you have). The "The Expanse, book 2" line on a title page links to it. Audiobooks and ebooks both.
2. **Series tab** in audiobook and ebook libraries: each series as its first book's cover, with its name, author and how many books, A–Z. **A per-library switch** turns it off (Settings… → "Show a Series tab").
3. **Author page** (`/libraries/{id}/authors/{name}`): the author's books grouped by series (each series in order, linking to its page), then the books not in a series, newest first. The author's name on a title page links to it.
4. **Up next when an audiobook ends**: the player offers the next book in the series (the next number after this one's). The Play button counts down from 10 ("Play in 7", with a shrinking bar) and then starts it (owner, 9 Dec, after trying it); Play starts it at once, and Not now, Open or × stop the countdown.
5. **Recommended rows**: **Continue the series** (the existing "Next in the series" row, renamed) and **More by authors you read** (books by authors you've finished or started a book by, that you haven't started yourself).
6. **Edition** (Unabridged, Abridged, Dramatized, Revised, Annotated, Omnibus) on the title page and the card; Original (ebooks' plain edition) isn't shown. **No origin country**: none of the book sources give it reliably.

Series and authors match ignoring case ("The Expanse" and "the expanse" are one series); a series' name and author shown are its most common spelling.

## How it's kept

- Migration 0057: `libraries.book_series` (on by default).
- No new tables: series and authors come from `titles.series`, `series_index` and `artist`.

## API

- `GET /api/libraries/{id}/series` → `[{name, author, count, highest, first}]` (`first`: the first book, a title, for its cover); 404 when the library's Series tab is off or it isn't a book or audiobook library.
- `GET /api/libraries/{id}/series/books?name=` → `{name, author, books: [titles in order], next_id, missing: [3, 5]}`.
- `GET /api/libraries/{id}/authors/books?name=` → `{name, books: [titles]}` (series books first, by series and number; then the rest, newest first).
- `PATCH /api/libraries/{id}` `{"book_series": bool}`.
- Recommended row `authors` ("More by authors you read").

## Later

Books in a series you don't have, from Audible or Open Library (to show titles in the gaps); reading order vs publication order.
