# Library recommendations (the Recommended tab) and the update check

Draft 1, 8 Dec 2026. Decisions complete; built 8 Dec (migrations 0052–0054). Tried on .60 on 8 Dec, all ✓, including the additions below (`17dc58b`, schema 54).

## Recommended tab

Plex opens a library on **Recommended** (rows such as Continue Watching, Recently Released, Recently Added, Top Unwatched, Recently Watched, Top in a genre); Jellyfin has a **Suggestions** tab (Continue Watching, Latest, Because you watched, Starring, Directed by). CineVault does the same for every kind of library.

### Decisions (owner, 8 Dec)

1. **Tabs:** Recommended | Library | Collections | Genres; music has Recommended | Albums | Songs | Playlists | Collections | Genres; Pictures has Recommended | Pictures | Map. A library opens on the tab last used there (kept in the browser), Recommended the first time. An address with filters opens Library.
2. **Rows by kind** (all on by default, in this order):
   - Films: Continue watching, Recently released, Recently added, Top unwatched, Recently watched, Because you watched *X*, Starring *Y*, Directed by *Z*, Top in a genre (three genres).
   - TV: Continue watching, Recently aired (shows with an episode you have that aired in the window), New episodes, Recently added shows, Top unwatched, Recently watched, Because you watched *X*, Top in a genre.
   - Music videos: Recently added, Recently released, Recently played, Most played, Artists you play (an artist opens the library filtered by them), Recently watched, Not watched yet, Top in a genre (added 8 Dec after testing).
   - Music: Recently added, Recently released, Recently played, Most played, Artists you play, Playlists, Top in a genre.
   - Books, audiobooks, comics: Continue reading (listening), Next in the series, Recently added, Recently released, Recently finished, Top in a genre.
   - Pictures: On this day, Recently added, Places (three).
   - Adult films: Continue watching, Recently released, Recently added, Recently watched, Not watched yet.
   - Personal videos and adult clips (no release dates): Continue watching, Recently added, Recently watched, Not watched yet.
3. **Recently released** (8 Dec, after testing) shows only titles whose **release date** falls in the library's window, newest first: 30 days by default, set per library by an admin in its Settings… ("Recently released means … days", 1–3650; `libraries.released_days`, migration 0053, `released_days` on PATCH `/api/libraries/{id}`). A year alone doesn't count (owner, 8 Dec: keep that rule). Every library with release dates has the row and the setting (owner, 8 Dec): films, TV ("Recently aired means … days"), music videos, music, books, audiobooks, comics and adult films; not pictures, personal videos or adult clips. Where full dates come from: TMDb (films, TV episodes), MusicBrainz (albums: new matches keep the first release date; existing albums are filled in, below), Google Books and Audible when they give a day. Open Library and Comic Vine mostly give a year, so those books and comics only show when another source had the date.
   - **Music video genres** (owner, 8 Dec): matching kept the recording, album and year but no genres, so no "Top in" rows. Now a background pass asks MusicBrainz for the recording's genres, else its album's, else its artist's (at most four, locks respected), for every matched music video, and again when one is matched to a new recording. The same pass fills in existing albums' full release dates. It runs a minute after start, after each match and every hour (again 15 minutes after a MusicBrainz error), one request a second (`internal/match/fill.go`, `titles.filled_at`, migration 0054); "filled in from MusicBrainz" in the log says what it did. Albums that already have a full date (the CineVault Cache gives many) are never asked about.
4. **"Top" uses the rating already stored** (TMDb's). **Because you watched** takes the last title the person watched in the library and scores the others by shared genres (2 each), directors (3), the first 8 billed cast (3 each) and film series (4); 3 or more to show. **Starring** picks an actor billed in the top five of 3 or more titles, **Directed by** a director of 2 or more, **Top in** a genre with 4 or more titles, **Places** a town with 3 or more pictures. These picks change once a day and differ per person. Nothing is sent anywhere.
5. **Who chooses the rows:** an admin sets each library's default (Customize rows… → For everyone); anyone can keep their own (Just for me) and go back to the library's.

### Built

- `internal/catalog/recommend.go` (rows per kind, layouts), `internal/db/pg_recommend.go` (the queries), `internal/server/recommend.go`; migration 0052 `library_rows` (library, user or none for the default, rows).
- API: `GET /api/libraries/{id}/recommended` → `{"rows": [{"id", "label", "kind": "titles|artists|playlists|pictures", "genre", "titles", "artists", "playlists", "pictures"}]}`; `GET …/recommended/layout` (`?default=1` for admins); `PUT …/recommended/layout` (admins, the default); `PUT|DELETE …/recommended/mine`; `GET /api/collections?library={id}` for the Collections tab.
- Collections tab: only collections holding something from that library (as the owner saw on .60).
- Web: `components/RecommendedView.tsx` (rows that scroll sideways with ‹ ›, Customize rows…), tabs in `pages/LibraryPage.tsx`, Recommended in `PicturesView`. A "Top in" row's See all opens Library filtered by that genre, best rated first; the Genres tab lists genres with counts.

### Later

Rows from collections ("More from the Middle-earth collection"), "Because you listened" for music, per-row lengths, and Recommended on Home pulling from several libraries.

## Update check

### Decisions (owner, 8 Dec)

1. While CineVault is in development, **any newer commit on GitHub's main** is an update.
2. Checked on **every page load** and with **Check now**. The server asks GitHub at most every 10 minutes and sends the last answer's ETag, so unchanged answers don't count against GitHub's 60-an-hour limit; Check now always asks.
3. Admins see **Update available** under the version in the side menu; Settings → General lists what's new and the update command, with a switch to stop checking. It never updates by itself.

### Built

- `internal/updates` (GitHub's compare API, `JustinTDCT/CineVault`, the build's commit from `make`; "-dirty" builds compared by their commit), `internal/server/updates.go`, setting `updates`.
- API (admins): `GET /api/settings/updates`, `POST /api/settings/updates/check`, `PUT /api/settings/updates {"checking"}`.
- A build made without `make` doesn't know its commit and says it can't be compared.

## Tried on .60 (8 Dec)

Everything above, by the owner: the update check (Update available appeared after a push), the tabs and rows, Customize rows… for one person and for everyone, the Collections and Genres tabs, the released window (14/30/365 days) on films, TV, music and books, the setting absent on Photos, music video rows and genres. The fill pass ran against the real MusicBrainz: 8 music videos got genres, 5 albums got dates; 61 albums already had dates from the CineVault Cache and were skipped. After that run, `17dc58b` made it retry 15 minutes after a MusicBrainz error and run hourly.
