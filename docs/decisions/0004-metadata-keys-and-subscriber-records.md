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
   features turn off: music video credits, cache editions and ratings stop
   showing, and no more records are fetched. The server's own lookups
   resume for new titles.
6. **Licences** are the owner's to arrange (TMDb commercial terms, IMDb
   ratings, Discogs, TheTVDB credit). The code uses whatever keys it is
   given.
