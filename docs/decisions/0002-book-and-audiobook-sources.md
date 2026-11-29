# 0002: Where book and audiobook details come from

Date: 28 Nov 2026. Status: accepted.

## Context

Books and audiobooks were looked up on Open Library only. On the test
library, 17 of 36 audiobooks weren't found, all by one self-published
author. Open Library had 4 of them, filed without the leading "The"; it has
none of the other 13. An earlier CineVault (archived, `788edbb`) used
Audnexus by ASIN, and `audiobookarr` searched Audible's catalogue first.

## Decision

Lookups try one source after another and stop at the first match:

| | Audiobooks | Books |
|---|---|---|
| 1 | Audible, by the ASIN in the file name (`[asin-B08G9PRS1K]`, `{ASIN.…}`, `[B0…]`) or tags (`asin`, `audible_asin`), only when turned on | Open Library by the EPUB's ISBN |
| 2 | Open Library (ISBN, then main title, title without "The/A/An", whole name) | Open Library search |
| 3 | Google Books (ISBN, then the same titles) | Google Books |

- A source that fails (timeout, quota) stops the lookup, so the title is
  tried again later rather than taking a lesser source's match.
- A title the files give a new ASIN or ISBN is looked up again even if it
  wasn't found before.
- Fix Match lists every source's results, each marked with its source.
- `titles.match_source` records where the match came from (migration 0016).

## Terms

- **Open Library**: open data; matches get a CineVault Cache key and are
  shared as before.
- **Google Books** (official API, terms at
  developers.google.com/books/terms): Google Books is credited wherever its
  data shows (the title page says "Details from Google Books"), and apps may
  not charge users without Google's permission. The cache is a paid
  subscription, so Google Books matches have no cache key: they are never
  looked up in, synced with or shared to the cache. An API key is optional
  (`CINEVAULT_GOOGLE_BOOKS_KEY`); without one requests share a small
  anonymous quota.
- **Audible** uses Audible's own catalogue API, which Amazon doesn't publish
  for other apps; its Conditions of Use don't allow unauthorised automated
  access. It is therefore **off by default** (Settings → General → Audible
  for audiobooks, stored as the `metadata.sources` setting), used only by
  exact ASIN (never to search), and its matches stay on the server like
  Google Books'. Audnexus was not used: it can't search, and its data is
  Audible's.

## Consequences

- The 13 books by that author can match on Google Books (if it has them),
  without narrator or runtime.
- Audible search by title (as `audiobookarr` did) would find them all with
  narrators and series, but isn't built: it goes further than an exact-ID
  lookup on the same terms problem. Revisit if the owner wants it.
