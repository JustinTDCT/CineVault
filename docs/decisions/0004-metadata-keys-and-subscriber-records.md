# 0004: Built-in keys, and the cache as the authority for subscribers

Date: 29 Nov 2026. Status: accepted (owner, 29 Nov 2026). Goes with cache
decision 16 (one combined record per title).

## Decision

1. **Free servers** get what Jellyfin-style servers offer, from the
   approved sources CineVault already reads: TMDb, TheTVDB, MusicBrainz,
   Open Library, Google Books and Comic Vine, plus Fanart.tv artwork.
   They fetch with **built-in keys**, so nothing needs setting up.
2. **Built-in keys** are never committed. `make release` reads
   `~/.config/cinevault/builtin-keys.env` (mode 600, outside the repo) and
   builds the keys into the program (`-ldflags -X`). A development build
   without that file has none and works as before.
3. **Each key can be overridden** in Settings → Metadata with the user's
   own, which then wins (more requests for them, newer Fanart.tv images
   with a personal key). Keys set there are stored in the server's
   settings, shown only by their last 4 characters, and never logged or
   sent anywhere but their provider. Environment variables still work.
4. **Subscribers:** the cache's combined record is the authority for every
   field it carries (details, ratings, artwork, editions, credits). The
   server applies it over what it fetched itself, except fields a person
   edited or locked, and art a person chose: custom data always wins.
5. **A lapsed subscription** keeps what the cache sent, but subscriber
   features turn off: music video credits and the record's extras
   (ratings, artwork, awards, network…) stop showing, and no more records
   are fetched. Fields already written and editions stay.
6. **Licences** are the owner's to arrange (TMDb commercial terms, IMDb
   ratings, Discogs, TheTVDB credit). The code uses whatever keys it is
   given.

## As built (29 Nov 2026)

- `internal/metakeys`: TMDb, TheTVDB (and PIN), Comic Vine, Google Books
  and Fanart.tv. Your keys live in the `metadata.keys` setting; the API is
  `GET /api/settings/metadata-keys`, `PUT` and `DELETE …/{id}`, which never
  return a key, only where it comes from and your key's last 4
  characters. Clients read the key at each call. A source with no key at
  all at start (no matcher wired) needs a restart once a key is set.
- `make release` reads `BUILTIN_TMDB_TOKEN`, `BUILTIN_TVDB_KEY`,
  `BUILTIN_COMICVINE_KEY`, `BUILTIN_GOOGLE_BOOKS_KEY` and
  `BUILTIN_FANART_KEY` from `~/.config/cinevault/builtin-keys.env`.
- Cache records (migration 0018): `details` are written with the rules of
  every automatic write (original title, overview, tagline, release date,
  runtime, genres, collection, cast, directors, IMDb ID; a locked or edited
  field keeps its value, as does one a library takes from its files; an
  empty value never clears one). The rest (ratings, artwork, awards,
  network and status, writers, creators, studios, countries, languages,
  content ratings, label, pages, ISBNs, IDs) is `titles.cache_extra`, sent
  as the title's `cache_extra` only while subscribed. Title pages show the
  ratings, awards, a show's network, and the clear logo in place of the
  name. Artwork goes through the server's own image store.
- **Not built yet:** Fanart.tv artwork for free servers (the key is
  there); free servers get what they had before.
