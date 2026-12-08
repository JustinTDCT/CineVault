# Music: artists, playlists, shuffle and gapless

Draft 1, 8 Dec 2026. Decisions complete; built 8 Dec; on .60 and tried by the owner 8 Dec ("seems to work in testing").

Finishes LIB-02 (the music library). Covers MUS-03 (playlists, shareable), MUS-04 (M3U import), MUS-05 (gapless), MUS-11 (artist pages). Leaves MUS-01 (instant mix, artist radio), MUS-02 (smart playlists) and MUS-06 (lyrics) for later. Free: none of it needs a subscription.

## What was there

Albums matched to MusicBrainz with covers. Editions joined (a FLAC and an MP3 of one song are one track). The library grouped by artist with a letter rail. An album page with its songs. One audio player for the app with a queue, previous/next, and media keys.

## Decisions (owner, 8 Dec)

1. **Artist pages.** Photo and a short bio, then the artist's albums newest first in sections: **Albums**, **EPs & singles**, **Live**, **Compilations**, **Soundtracks & other**, then **Appears on** (songs by the artist on other artists' albums). **Play all**, **Shuffle**, and **Your most played** (from the person's own plays).
   - **Photo**, first found: `artist.jpg`/`.png`, `folder.jpg`/`.png` or `photo.jpg` in the artist's folder (the folder above the album folders, when its name is the artist's); then the photo the artist's MusicBrainz entry links to (Wikidata's image, from Wikimedia Commons; free, no key); else a mosaic of album covers.
   - **Bio**: the opening of the artist's Wikipedia article (through Wikidata), with a link to it ("From Wikipedia").
   - Fanart.tv's artist art waits for the cache to carry artwork (a contract change), subscribers only.
2. **Playlists** work like Channels: a person's own, shareable with **Everyone** or **Picked people** (guests only when picked); others **Add** or **Make a copy**; admins make **server-wide** ones (others may **Hide** them). Songs are added from a song's ⋯ menu, a whole album, an artist, or the queue (**Save queue as playlist**); dragged to reorder. **Import M3U** (and M3U8) comes with it: lines matched to songs by file path, then by artist and title.
3. **Shuffle and repeat.** Shuffle on albums, artists, playlists and the Songs view; a shuffle switch in the player (the rest of the queue is shuffled; turning it off puts it back). Repeat: off → all → one. Both are remembered for the person (in the browser).
4. **Gapless: near-gapless now.** The next song is loaded ahead in a second player and starts the moment the current one ends. True sample-exact gapless (decoding or re-packaging on the server) later, if it's needed. An optional **crossfade**, off by default, 1–12 seconds, in the player's menu.
5. Later: instant mix and artist radio, smart playlists, synced lyrics.

Added by Claude, going with these:

6. **The queue**: **Play next** and **Add to queue** on songs, albums, artists and playlists; a queue panel (from the player) with the songs played, playing and next, drag to reorder, remove, **Clear**, **Save as playlist**.
7. **Songs view**: a music library has **Albums | Songs**. Songs is every song, sortable by name, artist, album, year, date added, length or plays, with a search box; **Play** and **Shuffle** play what's listed (shuffle all: up to 500 at random).
8. **Song plays are counted**: a song played for half its length or 4 minutes (as Last.fm counts) is a play, kept in `plays` with its file. That's what "most played" and the Songs view's plays sort use.
9. **Album types** come from MusicBrainz's release group (primary type and secondary types, e.g. "Album · Live"). New matches store them; albums matched before are filled in when their artist's page is first opened (one MusicBrainz call each, at its 1-a-second pace), and until then sit under Albums.
10. **Access**: everything follows the person's library access and age limit. A playlist shows only the songs the person may play; the others count as "n songs you can't play here".

## Data (migration 0050)

- `titles.release_type` (e.g. "album", "ep", "single", "album · live"), `titles.artist_mbid`.
- `artists`: one row per artist name (case-insensitive): MusicBrainz ID, Wikidata ID, bio and its link, photo URL and where it came from, when it was looked up and any error. Looked up again after 30 days, or 1 day after an error.
- `playlists` (owner, name, description, scope, share_with), `playlist_picks`, `playlist_members` (added or hidden), `playlist_items` (playlist, position, track).
- `plays`: an index on (user, version) for song plays.

## API

| Call | |
|---|---|
| `GET /api/libraries/{id}/songs` | `?sort=name\|artist\|album\|year\|added\|length\|plays&desc=&q=&artist=&offset=&limit=`; `?sort=random&limit=500` for Shuffle all |
| `GET /api/libraries/{id}/artists/{name}` | The artist page: photo, bio, sections, appears on, most played; `looking_up` while the photo, bio or album types are being fetched |
| `GET /api/artists/{id}/photo` | A photo from the artist's folder |
| `POST /api/versions/{id}/played` | `{"seconds"}`: counts a song play |
| `GET /api/playlists`, `POST` | The person's playlists (theirs, added, server-wide), offered, hidden; make one |
| `GET /api/playlists/{id}`, `PUT`, `DELETE` | One playlist with its songs; change name, description, sharing; delete |
| `POST /api/playlists/{id}/items` | `{"track_ids": [], "position"}`: add songs |
| `DELETE /api/playlists/{id}/items/{item}`, `PUT /api/playlists/{id}/order` | Remove one; reorder (`{"item_ids": []}`) |
| `POST /api/playlists/{id}/copy`, `PUT /api/playlists/{id}/member` | Make a copy; Add / Hide / Remove |
| `POST /api/playlists/import` | `{"name", "m3u"}`: a new playlist from an M3U, with what matched and what didn't |

## Built (8 Dec)

- Server: `internal/server/music.go` (Songs view, artist page, artist photo, song plays) and `playlists.go` (playlists, M3U import); `internal/db/pg_music.go`, `pg_playlists.go`; `internal/artistinfo` (Wikidata and Wikipedia); MusicBrainz artist search, artist links and album types (`internal/musicbrainz`); album types stored on new matches (`internal/match`).
- An artist's page starts a look-up in the background the first time it's opened (then after 30 days, or a day after an error): the album types of their matched albums, a photo in their folder, then MusicBrainz → Wikidata → Wikipedia. The page shows "looking up…" and asks again every few seconds.
- Web: `components/AudioPlayer.tsx` (two players taking turns; shuffle, repeat, queue, crossfade; plays counted), `QueuePanel.tsx`, `SongList.tsx` (the ⋯ menu on songs), `PlaylistDialogs.tsx`, `pages/ArtistPage.tsx`, `SongsView.tsx`, `PlaylistsPage.tsx`, `PlaylistPage.tsx`; `music.ts` (the queue's rules, tested). Albums' right-click menus now have Play next, Add to queue, Add to playlist… and Go to artist; the album page has Shuffle, Add to queue and Add to playlist…; the library's artist headings link to artist pages; the player's song and artist link to their pages; the side menu has Playlists.
- On .60 (8 Dec, `feea46c`, schema 50): pulled and tried by the owner; it works so far.
- Tested: Go unit and database tests, web tests, and live in the sandbox with a small FLAC library (the Songs view, an artist page with a folder photo, playlists, M3U import, the queue, near-gapless hand-over and crossfade checked in a browser). Not tested: the MusicBrainz, Wikidata and Wikipedia look-ups for real (the sandbox can't reach them), and a large library.

## Left out

- An Artists view (a grid of artists); exporting a playlist as M3U; a volume control; songs' own ratings and favourites.
