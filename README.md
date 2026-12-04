# CineVault

A self-hosted media server for movies, TV, music, audiobooks and books.

This is a fresh start (November 2026). Earlier work is preserved on these branches:

- `v2-archive`: the previous main branch, archived 26 Nov 2026
- `v1-archive`: the earlier archive

## Status (4 Dec 2026)

**Working and tested on the test server** (10.150.125.60, NVIDIA A2):
- Movies with editions and versions, matched to TMDb; playback with direct play or NVENC HLS conversion, throttled so FFmpeg pauses 3 min ahead
- TV shows with seasons and episodes (owned and missing)
- Music, music videos, audiobooks (chapters, resume, speed), ebooks (EPUB/MOBI/AZW3 reader, PDF in the browser) and comics (CBZ natively; CBR/CB7/CBT need `libarchive-tools`; comics haven't been tested on the server yet)
- Accounts, phases 1–4 (sign-in, Who's watching, members, children, guests, library access and age limits, each person's own progress and Home) and Require PIN to switch users (30 Nov)
- Songs and music videos identified by their sound with fpcalc and AcoustID: 1,043 of 1,054 files matched on .60 (30 Nov)
- The CineVault Cache client (`internal/cachesync`) against the cache on .59: lookups, update checks every 15 minutes while research is pending, editions with their sources and fact statuses (1–2 Dec; .60 runs schema 38)

**Built since 27 Nov 2026, newest first** (those tested on .60 are in the list above; Settings → Analysis and the library popup run on .60 but haven't been tried in full; everything below is deployed there):
- **Pictures libraries** (migration 0042, Edition List version 6, 4 Dec; **not yet on .60**). Add a library → **Pictures**: JPEG, PNG, GIF, WebP, AVIF, HEIC/HEIF, TIFF, BMP and camera RAW (DNG, CR2/CR3, NEF, ARW, RAF, ORF, RW2). Each picture is a title read from its file alone, never looked up online: its format, size, camera, when it was taken and where (EXIF), with the nearest town named from CineVault's built-in copy of GeoNames (nothing is sent anywhere; credited in About). A picture with no date inside gets the file's date and a **No date** mark. The page sorts and groups by **Date taken** (by month, newest or oldest first), **Place**, **Type**, **Folder** or **Name**, loading more as you scroll; a picture opens full screen with ← and →, its details (taken, where with a map link, camera, size, folder) and **Add to collection…**, so collections work as albums. Thumbnails, and full-size copies of formats browsers can't show (HEIC, TIFF, BMP), are made by ffmpeg, turned upright from the EXIF orientation and kept in the cache folder; most RAW files can't be shown and say so. Gather pHash fingerprints each picture once (never a deep scan). Pictures stay out of Home's shared rows and the CineVault Cache.
- **Personal videos, Adult clips and Adult movies** (migration 0041, 4 Dec; **not yet on .60**). Three new kinds in **Add a library → What's in it**, each a film library underneath (`libraries.kind`; media type `movie`), so editions, playback, Edit → Files and pHash work as for films. **Personal videos** and **Adult clips** are named from their files and never looked up online (no Fix match or Match again). Their cards show a still from a third of the way into the video in a wide card (unless art was set by hand), and unmatched films fall back to a still too; a card with no art at all cuts long names off instead of letting them spill out. **Adult movies** (released adult films) are matched on TMDb with its adult titles included (`include_adult`), Fix match too. Both adult kinds are **always 18+** whatever any source says (the title page says why), so accounts with an age limit never see them; they're **hidden from everyone but admins until given access** in Settings → Users → Access…, and **never shown to a child**, whatever is set. Personal and adult libraries stay out of shared places: Home's spotlight and Recently added, TMDb collections, and the CineVault Cache (no lookups, sharing or reports); their own library rows and each person's Continue still show them to whoever may see them. `POST /api/libraries` takes `"kind"` (or `"media_type"` as before); libraries and titles carry `kind` and `library_kind`.
- **Gather pHash, with Auto and Run now** (migration 0040, 4 Dec; **not yet on .60**). Settings → Analysis is now in sections. **Gather in the background:** **Gather pHash** takes a perceptual hash of nine frames spread through each video (films, TV, music videos), so copies at another size, quality or format can be recognised; its **Deep scan** checkbox also hashes a frame every second through the whole file (one decoding pass, the GPU used when ffmpeg can), so copies with the start or end cut off, and different cuts, can be found later. It runs after ingestion: a background worker takes one file at a time at low priority (`nice`), pauses while any scan or match is running or queued, and starts when a scan finishes, so new files are usable at once and are hashed after. **Gather frames** is shown "Coming later". Each gather task lists what stops happening automatically when it's off. **Features** (find duplicate videos, intros, previews, chapter pictures, commercials; all "Coming later") each name the gather task they need and become run-by-hand while it's off. Every task has an **Auto** switch, and built ones a **Run now** that works whether Auto is on or not (Gather pHash: every library on the Analysis page, one library in its Settings… popup; files already hashed are skipped, and a deep scan is added when Deep scan is on there). **Each library** can choose for itself in its Settings… popup, Deep scan included (4 Dec: the short-lived "By kind of library" section was taken out; choices live with the library). Hashes are kept per file (`version_phash`), redone when a file changes size; a file that can't be read is tried again after 30 days or on Run now. The duplicates page that uses the hashes is next.
- **Files filed by hand** (migration 0039, 3 Dec; editions spec §5; **not yet on .60**). **Edit… → Files** on a film or music video lists its files; each gets an **Edition** (from the Edition List) and **Belongs to**: this title, **another title** (search the library) or **a title of its own** (it keeps this title's match; use Fix match on it if it's a different film). Changes happen on Save. A file you change is locked there (`versions.edition_locked`), so scans leave it where you put it, and the edition or title a scan would have made from its name isn't left behind empty. When every file leaves a title it's merged away: each person's progress and plays go with the files, the old file name leads to the new title from then on (`title_aliases`), and collections it was in by hand get the new title. Two titles in one library matched to the same film (the same TMDb ID, for example after Fix match) show **Same film?** on both title pages, with **Merge** (choosing the edition the moving file is) or **Keep apart** (not offered again). Every change says what it did with **Undo**, which puts the files back and brings a merged-away title back with its ID, poster and file names, as long as the files haven't moved again since. TV episodes, albums and books aren't covered yet.
- **Edition List version 5** (migration 0038, 2 Dec; cache decision 30). Albums' and books' "Special Edition", "(With DVD)" and "CD/DVD" are Deluxe/Expanded; books' "2nd ed.", "second edition" and "New edition" are Revised.
- **Cache checks while research is pending** (1–2 Dec; cache decisions 25 and 26). The update check runs every 15 minutes instead of the chosen interval while any title waits on research, while the cache says listed titles are being researched again (`researching` in the sync answer), or when `GET /v1/subscription` reports a publish newer than the last check (`records_changed_at`). A manual schedule stays manual, and nothing is probed while backing off.
- **Each edition fact's status from the cache** (migration 0037, 1 Dec; cache decision 24). A title page's Cache panel lists each fact (exists, runtime, differences) as settled by an authoritative source, confirmed by independent sources, or from one source, with the sources' names.
- **Title page layout** (1 Dec). Long names step down in size, the poster sits at the top, a non-plain edition shows as a chip, the play button says "Play Extended", "Your copy" names the edition and its running time, and a film's running time is the chosen edition's.
- **Music videos with MTV-style credits** (cache decision 11). Each scan matches music videos to MusicBrainz (no key needed, one request a second, 503s retried with back-off): the recording, its album and year, shown on the title page. The album is the artist's own earliest official album or EP with the song (one named after the song itself counts as a single); releases by "Various Artists" never count, because every compilation's copy of a song can be its own MusicBrainz recording. A file name with no artist isn't matched. Matched videos are looked up, synced and shared with the CineVault Cache like movies, keyed by the MusicBrainz recording. On subscribed servers, the cache's credits (artist, "song", album (year), label and director) fade in at the bottom right of the picture (not the black bars around it) from 0:01 for 10 seconds, and again for the last 10 seconds, held to the end. Without a subscription there's no overlay, but music videos are still shared when sharing is on. Migration 0011
- **Lookups for every library** (migration 0012). Scans look albums up on MusicBrainz (release group, year, genres, cover from the Cover Art Archive), books and audiobooks on Open Library (work, author, first publication year, description, subjects, cover), falling back to Google Books, and Audible by ASIN when turned on (docs/decisions/0002) and comic series on Comic Vine (with `CINEVAULT_COMICVINE_KEY`: start year, publisher, description, cover). Lookups win over what the files say by default; a library's **Prefer what the files say** switch makes them only fill gaps. **Edit details** on a title page saves and locks the fields you change, and **Lock** stops every automatic change to a title. Matched albums, books, audiobooks and comics are looked up, synced and shared with the CineVault Cache like movies (kinds `album`, `book`, `audiobook`, `comic`).
- **Better matching** (migration 0017, docs/decisions/0003). IDs in file and folder names (`{tmdb-272}`, `[tmdbid-272]`, `{imdb-tt0372784}`, `[imdbid-…]`, `{tvdb-…}`), `.plexmatch` and Kodi `.nfo` files match movies and shows exactly; so do the IDs taggers write into files (Picard's MusicBrainz tags, ComicInfo.xml's Comic Vine link, an audiobook's `metadata.opf`). A close title that isn't certain is held as "review" for Fix Match instead of "not found". Titles not found are looked up again weekly (a setting per library). Shows can follow another episode order: TMDb's episode groups, or TheTVDB's DVD, absolute and other orders with `CINEVAULT_TVDB_KEY`.
- **Built-in keys and the cache as the authority for subscribers** (migration 0018, docs/decisions/0004). Settings → Metadata shows where each source's key comes from (built in, the environment, or your own) and lets you set your own, used at once. `make release` builds keys in from `~/.config/cinevault/builtin-keys.env`, never committed. For subscribers the CineVault Cache's combined record fills overview, tagline, dates, runtime, genres, cast and more (fields you edited or locked keep your value), and adds ratings (IMDb, Rotten Tomatoes, Metacritic, Letterboxd, Trakt…), awards and a clear logo on title pages; they stop showing if the subscription lapses.
- Settings in groups down the side, as in Plex and Jellyfin: General (version, database, TMDb), Libraries (scan, add), Playback (converting, FFmpeg, GPUs) and CineVault Cache. The Cache group has a master on/off switch (off: the server never contacts the cache) and a token field: the token is checked with the cache, saved in the database, and never shown again (only its last 4 characters)
- Movies and episodes save where you stopped and offer **Resume** (or Start over); a finished episode resumes at the next one
- Home: a spotlight that cycles through up to 5 titles (several editions, a cut the cache knows, new or half-watched first; the order changes daily), **Continue** across every kind of title, **Recently added**, a row per library and a tile per library. The server picks each row (`GET /api/home`), so Home reads only what it shows instead of every title of every library. **Customize Home…** at the bottom turns rows on or off and orders them; for now the layout is server-wide, and with accounts each person gets their own
- **Accounts, phase 1** (migration 0023, [docs/specs/accounts-and-sharing.md](docs/specs/accounts-and-sharing.md) decisions 11–14). Every API call now needs a signed-in device and a chosen profile. **First start after upgrading:** the log prints `setup_code=XXXX-XXXX`; open the web app and make the owner's account with it (the owner keeps all existing progress and settings). A device signs in once with email and password (30 days) and always opens on **Who's watching?**: picking a profile needs its 4–8 digit PIN (5 wrong tries lock that profile on that device for 5 minutes), and the choice lasts until the browser closes or 2 hours without use. Settings → **Users** (admins): add people, make admins (owner only), reset a PIN or password, turn accounts off or remove them. Settings → **My account**: change your PIN and password, switch profile, sign the device out. Members watch, listen and read; libraries, settings and title edits are for admins
- **When Who's watching comes back** (spec decision 11, changed 1 Dec). Settings → Users: **Back to Who's watching after** 5, 10, 15 or 30 minutes, 1, 2 (default) or 4 hours, or Never, with no use in any CineVault tab in the browser and nothing playing, like a screen lock; and **Ask in every new tab**, so a new tab starts on Who's watching while other tabs carry on (a reload doesn't ask). Closing the browser still ends the profile. A child who needs a grown-up's PIN to switch keeps their profile through both. `GET/PUT /api/settings/profile-lock {"idle_minutes", "every_tab"}`; `/api/auth/state` carries `lock`
- **Collections, phase 1** (migration 0035, [docs/specs/collections-and-viewing-orders.md](docs/specs/collections-and-viewing-orders.md)). **Collections** in the side menu: groups of movies and shows across libraries, each with its own orders, so library sorting stays as it is and nothing needs a second library. Every TMDb collection one of your movies belongs to becomes a collection (at start, hourly and after matching; TMDb's list of its films is read again every 30 days), with the films you don't have greyed as **Not in library**; the switch is **Make collections from TMDb** in Settings → Libraries, and a deleted one isn't made again. **Remove from <collection>** on any item's menu on a collection's page takes it out (migration 0036 remembers it, so TMDb doesn't put it back; adding it again by hand does). Admins also make collections by hand (**New collection**, or **Add to collection…** on a movie's or show's menu). Orders: Release order, By name and Date added, plus custom orders (**New order…** copies the one shown; **Edit order…** drags or moves entries, adds sections as headings, takes entries out). Each person's chosen order is remembered; **Edit collection…** sets the name, description, default order and how it will show in library grids (that and playing in order are phase 2). An entry is a TMDb ID, so any copy in any library owns it, and one removed from every library becomes a placeholder again. People see only entries they may see; a collection with none answers 404; placeholders are hidden from accounts with an age limit. `GET/POST /api/collections`, `GET/PATCH/DELETE /api/collections/{id}`, `/entries`, `/orders`, `PUT /api/collections/{id}/choice`, `GET/PUT /api/settings/collections`
- **Space used per library** (migration 0034). Each library's line in Settings → Libraries says how many titles and files it has and their size, as of its last scan (files gone missing aren't counted), and the list ends with the total for all libraries. A file reached by two paths (a hard link, a symlinked or bind-mounted folder, a share mounted twice) counts once in the total: scans record each file's inode (`versions.inode`), and files with the same inode and fingerprint are one file; the library line says how much of it another library has too. Separate copies of a file count each time, since each takes space. Libraries set up before overlapping folders were refused are flagged, since their scans move shared files between them. `GET /api/libraries/usage` (admins). Inodes and scan times fill in at each library's next scan
- **Library settings in a popup, and several folders per library.** Settings → Libraries lists each library with Open, Scan now and **Settings…** (or click its name). The popup holds its name, its **folders** (add with the folder picker, take away), prefer what the files say, look up titles not found again, titles with no rating, its analysis choices, poster overlays, Match again and Delete; nothing changes until **Save**, and changing folders scans the library. Titles only in a folder taken away show as missing after that scan, keeping their details and progress. **Add a library** has the same fields, with what's in it chosen from a list first: folders are added by browsing or by typing a path, as many as you like, and the settings are saved before the first scan (an empty name takes the kind's, such as TV Shows). A folder can't be in two libraries, or inside or around another library's folder
- **Settings → Analysis** (migration 0033). The work done on files after a scan, each task on or off for the server, and any library can turn a task on or off for itself (Settings → Libraries → a library's **Settings…** → Analysis: Server setting, On or Off). Built now: **Identify songs by their sound** (below), with its counts and why it's waiting. Shown as "Coming later" until they're built: find duplicate videos (perceptual hashes), find intros, recaps and credits, seek-bar previews, chapter pictures, even out loudness, and find commercials (off by default). The server's choice is the `analysis` setting (the old `fingerprints` setting moves into it); a library's is `libraries.analysis`, holding only the tasks it chooses itself
- **Recordings and fingerprints** (migration 0030). Songs and music videos are identified by their sound: Chromaprint's `fpcalc` fingerprints each file (`sudo apt install libchromaprint-tools`) and AcoustID answers with its MusicBrainz recording, the same for a FLAC, an MP3 or an MP4 of the same audio. A background job does it a few files at a time (AcoustID allows 3 requests a second). When AcoustID knows several recordings of the same audio, the one on the title's album wins, else the one named like the song and nearest its length, on the most releases; with none named like the song the file is `ambiguous` and tried again after a week (`not_found` and `failed` after 30 days), on unless turned off in Settings → **Analysis** (for the server, or per library). It needs CineVault's **AcoustID application key** (built into releases; Settings → Metadata or `CINEVAULT_ACOUSTID_APP_KEY` on other builds) and, from 1 January 2027 when AcoustID requires it, the owner's own **AcoustID** user key (`CINEVAULT_ACOUSTID_KEY`). AcoustID is free for non-commercial use. With recordings, explicit and clean marks travel between servers through the CineVault Cache: a server shares its own files' marks per recording, and gets the marks servers agree on (explicit on one server's word, clean on two with none saying explicit) and the ones the cache's research found on album pages (cache decision 22). A file's own mark always wins; a shared mark only fills in for files that say nothing (`versions.explicit_shared`)
- **Age ratings for every library** (migration 0028; accounts spec decision 17). Books, comics, music and music videos get ratings too, most specific first: one **set by hand** (Edit details, or **Rate these…** on a library page for everything its filters show, such as one author's books via `?artist=`); what the **files** say (a song or music video marked explicit by its Explicit edition, an iTunes advisory tag (MP4 `rating`, `ITUNESADVISORY`) or "(Explicit)" in its name counts as **Explicit music counts as**, 18+ unless changed in Settings → General; an album whose every song is marked clean is All ages; a comic's ComicInfo.xml `AgeRating`); the **CineVault Cache**'s age for a subscriber; **Google Books** (mature, Young Adult, Juvenile categories) and **Open Library** (young adult and children's subjects); and each library's **Titles with no rating count as** (Settings → Libraries: Hidden, or an age). Accounts whose limit is below explicit don't see explicit songs on an album or explicit files of a title, and can't play them. Library filters list every rating, "Not rated" too. Existing titles pick up file marks on the next scan (files read before this are read once more though unchanged: `versions.read_version`, migration 0029, `scan.ReadVersions`) and book ages on the next match; a title page's rating says where it came from
- **Require PIN to switch users** (migration 0027): a switch on each child, in Settings → Users → Access…, on by default. On, leaving the child's profile needs a grown-up's PIN; off, the child can go back to Who's watching on their own (choosing someone else's profile still needs that profile's PIN). `PATCH /api/users/{id}` with `"switch_needs_pin"`
- **Accounts, phase 4: each person's own progress and Home** (migration 0026). Resume points, Continue, the progress bars on posters and Spotlight's "in progress" are each person's own; what was saved before accounts belongs to the owner. **Customize Home** arranges your own Home (anyone but a child); **Use the default** goes back to the server's, and admins can tick **Also make this the default**. Every play is recorded (`plays`: who, as household or guest, which title and file, when, about how long), kept when the person or title is removed, for the reports to come. Deleting a library with **Keep progress** keeps everyone's place
- **Accounts, phase 3: children and guests** (migration 0025). **Add someone** in Settings → Users makes an adult, a child or a guest. A **child** has a parent and no email or password (it never signs a device in); it's a profile on Who's watching, its PIN optional; it has no Settings, can't sign the device out or change its PIN, and leaving its profile needs any household adult's PIN. A **guest** signs in on their own devices with their own email and password (PIN optional), never shows on the household's Who's watching, sees no library until one is set to View in Access…, and can have a last day, after which it's signed out and can't sign in. Children and guests never get Edit.
- **Accounts, phase 2: what each person sees** (migration 0024). Settings → Users → **Access…** sets, per person (not admins): each library Hidden, View or Edit (Edit lets them fix matches and change titles' details there; scanning stays with admins); an age limit in their rating region (US: G, PG, PG-13, R…; GB: U, PG, 12A, 15…; other countries by the number in the rating); and **Allow unrated items**, off by default, so titles with no rating stay hidden from anyone with a limit. What a person may not see is left out everywhere (libraries, Home, Continue, filters and their counts) and answers 404 by its address, its files and playback included. **Edit details** has an **Age rating** field for the server's region, kept as set and winning over TMDb and the cache, so home videos can be rated and shared with a limited account
- **Age ratings, sorting and filters** (migration 0022). Movies and shows keep TMDb's age rating for every country (a film's theatrical certificate first, a show's TV rating); Settings → General → **Rating region** picks the country shown (default US). A subscriber's cache ratings win. The rating shows on title pages, as a poster overlay (on by default for movie and TV libraries without a saved layout) and as a library filter. Every library sorts by title, date added, release date, year, rating or running time, either way, and filters by genre, age rating and years; the choice stays in the page's address. Titles matched earlier get ratings at the next scan or match (checked on .60 on 29 Nov: *Aliens* shows R)
- **Cast** with photos and "Directed by" (a show's "Created by") on title pages, from TMDb credits. Migration 0010 adds them; titles matched earlier get them at the next scan or match

**The CineVault Cache client** (`internal/cachesync`, migration 0009) runs on .60 against the cache on .59: lookups after matching, the scheduled update check, the daily share of titles, greyed "Not in library" editions, "What's different in this cut", "Report a mistake", a "Medium confidence" label, and a Settings page. Not yet tried in full: Report a mistake, and the daily share.

**Next, in order** (the full picture is the CineVault columns of [docs/research/feature-master-list.md](docs/research/feature-master-list.md)):
1. Try on .60 (deployed): collections, space used per library (scan each library once), the new Add a library, the library settings popup with several folders, Settings → Analysis
2. Collections phase 2: one card or members in library grids, Part of on title pages, Play and Up Next in collection order; then phase 3 (seasons and episodes as entries, pinned editions, placeholders from a TMDb search)
3. Keep a title's progress and edits when its files move or are renamed within a library (MET-31)
4. Remote access over HTTPS, then linked servers and play reports ([docs/specs/accounts-and-sharing.md](docs/specs/accounts-and-sharing.md) §5–§7)
5. Subtitles (external `.srt` files next to the video first)
6. Search, then watched marks and favourites
7. The analysis tasks shown as "Coming later": duplicate videos (pHash), intros and credits, seek-bar previews, chapter pictures, loudness, commercials
8. A Settings section for transcoding (device, throttle values), QSV and VA-API, running as a systemd service

## Development quick start

Requires Go 1.25 or newer, Node.js 20.19+ with npm (for the web app), FFmpeg, and the development PostgreSQL container described in [`docs/environment/test-server.md`](docs/environment/test-server.md). That container's credentials live in `~/.config/cinevault/db.env`.

```bash
make test     # unit tests, Go and web (no database needed)
make test-db  # all tests, including database tests on temporary databases
make run      # build the web app and server, then start it against the dev database
```

Open `http://<server>:8456/` in a browser for the web interface.

On startup the server connects to PostgreSQL and applies any pending schema migrations (`internal/db/migrations`), then starts the API and web app. Check the API from another terminal:

```bash
curl -s http://localhost:8456/api/health
curl -s 'http://localhost:8456/api/edition-types?media_type=movie'
```

### Working on the web app

The web app lives in `web/` (React + TypeScript + Vite). For live reloading while editing it, keep the Go server running (`make run`) and in another terminal:

```bash
cd web
npm run dev    # serves on port 5173 and forwards /api to the Go server on 8456
```

### API

| Endpoint | Purpose |
|---|---|
| `GET /api/health` | Server, database and transcoding status (needs no sign-in) |
| `GET /api/auth/state` | What the web app shows first: `{"setup_needed", "signed_in", "profile"}`. With accounts on, every other call except setup, sign-in and sign-out needs the `cv_device` cookie and a chosen profile (`cv_profile`); without them it answers 401 with `"code": "signin_required"` or `"profile_required"`. Writes from another site's pages are refused (403). |
| `POST /api/auth/setup` | First run only: `{"code", "name", "email", "password", "pin"}` makes the owner, with the code from the server's log, and signs the device in with the owner chosen. |
| `POST /api/auth/login`, `POST /api/auth/logout` | Sign this device in with `{"email", "password"}` (it then needs a profile), or out. 10 failed sign-ins lock that email for 15 minutes. |
| `GET /api/auth/profiles`, `POST /api/auth/profile`, `POST /api/auth/switch` | Who's watching: the household's profiles (`{"id", "name", "kind", "has_pin"}`; a guest's device lists only the guest), choosing one with `{"user_id", "pin"}` (children and guests without a PIN need none), and going back to the list (from a child's profile with `{"pin"}`: an adult's PIN). |
| `GET /api/users`, `POST /api/users` (with `"kind": "member"`, `"child"` (`"parent_id"`, no email or password) or `"guest"` (`"expires": "YYYY-MM-DD"`)), `PATCH /api/users/{id}` (a guest's `"expires"` too), `DELETE /api/users/{id}`, `PUT /api/users/{id}/password`, `PUT /api/users/{id}/pin` | Accounts (admins): list, add a member `{"name", "email", "password", "pin", "is_admin"}`, change `{"name", "email", "is_admin", "disabled"}`, remove, reset a password (signs their devices out) or PIN. Only the owner makes admins or changes another admin; the owner can't be turned off or removed. |
| `GET /api/users/{id}/access`, `PUT /api/users/{id}/access` | What an account may see (admins; not your own): `{"libraries": {"3": "none", "4": "edit"}, "age_limit": "PG-13", "rating_region": "", "allow_unrated": false}`, a library left out being "view" and an empty region the server's. Reading adds `server_region`, `scale` (the region's ratings, mildest first; `?region=GB` for another) and `applies` (false for the owner and admins). |
| `GET /api/me/access` | What the current profile may see: `{"all", "libraries", "age_limit", "rating_region"}`. |
| `GET /api/me`, `PUT /api/me/password`, `PUT /api/me/pin` | Your own account; changing the password or PIN needs `{"current", ...}`. Changing the password signs your other devices out. |
| `GET /api/edition-types` | The Edition List. Optional `media_type` (`movie`, `tv`, `music`, `audiobook`, `book`) and `include_hidden=true`. |
| `GET /api/libraries` | All libraries |
| `POST /api/libraries` | Add a library: `{"name": "Movies", "media_type": "movie", "paths": ["/media/movies", "/mnt/more/movies"]}`, optionally with `prefer_local_metadata`, `retry_not_found_days`, `unrated_min_age` and `analysis` as PATCH takes them. Each folder must be on the server and not the same as, inside or around another library's folder. |
| `POST /api/libraries/{id}/scan` | Queue a scan of the library, then matching of new titles (TMDb, MusicBrainz, Open Library or Comic Vine). Answers `202` with the job; asking again while it waits or runs returns the same job. |
| `GET /api/jobs` | Scans and matches waiting, running, or finished in the last 10 minutes, oldest first. They run one at a time in the background. Each has `library_id`, `kind` (`scan`, `match`, `rematch`), `state` (`queued`, `running`, `done`, `failed`, `stopped`), `step` (for example "Reading files", "Matching on MusicBrainz"), `done` of `total` (0 while not known), and when finished its `result` (the scan or match summary) or `error`. Pages ask every 1.5 s while one runs. |
| `DELETE /api/jobs/{id}` | Stop a running job or drop a waiting one. What it already did is kept; scanning again carries on. |
| `POST /api/libraries/{id}/match` (also music video libraries, against MusicBrainz) | Queue matching of unmatched titles without scanning (a job, as for scan). Titles that failed with an error are retried; ones TMDb didn't find are not. |
| `POST /api/libraries/{id}/rematch` | Music, music video, book, audiobook and comic libraries (Settings → Libraries → **Match again**), as a job: look every title up again, matched or not; locked titles are left alone. A title whose match changes starts over with the cache. |
| `PATCH /api/libraries/{id}` | `{"name": "…"}` renames it (409 if another library has that name); `{"paths": [...]}` sets all its folders (new ones checked as when adding; a scan afterwards marks files in folders taken away as missing); `{"retry_not_found_days": 0-365}` sets how often titles not found are looked up again (7 by default, 0 never); or, as before,  `{"prefer_local_metadata": true}`: what the files say (tags, embedded details, file names) wins over lookups, which then only fill empty fields. Off by default.; or `{"unrated_min_age": null|0-21}`, what its titles with no rating count as for accounts with an age limit (null: hidden); or `{"analysis": {"fingerprint": true|false|null}}`, analysis tasks it turns on or off itself (null follows the server; only built tasks that apply to its kind). |
| `GET /api/titles/{id}` | One title, as library pages list it |
| `GET /api/titles/{id}/match` | Fix Match: search the title's source (TMDb, MusicBrainz, Open Library or Comic Vine). `?name=&artist=&year=` sets the search; without them it searches by the title's own name, artist and year. Returns `{"source", "name", "artist", "year", "locked", "candidates": [{"id", "title", "subtitle", "year", "overview", "poster_url", "current"}]}` |
| `POST /api/titles/{id}/match` | Match the title to a result: `{"id": "679", "name": "Aliens", "artist": "", "year": 1986}` with the search it came from. Fields edited by hand keep their values; a locked title answers 409. A movie or show moved to another TMDb ID starts its cache state over and loses the cache's placeholder editions. |
| `POST /api/titles/{id}/refresh` | Match one title again automatically (the card menu's Match again). When nothing matches it keeps the match it has. |
| `PATCH /api/titles/{id}` | Edit a title's details (`name`, `sort_name`, `original_title`, `tagline`, `year`, `artist`, `overview`, `genres`, `directors`, `series`, `series_index`, `narrator`, `publisher`). Every field sent is locked: lookups and the cache no longer change it. A `sort_name` of `""` sorts by the name again. |
| `GET /api/images/{token}?w=` | Every picture pages show (posters, covers, backgrounds, cast photos, season and episode art, Fix match and Edit choices). Titles carry these local URLs instead of the sources' addresses; the image is downloaded once into `CINEVAULT_CACHE_DIR/images` and served from there, with copies 185, 342, 500, 780 or 1280 px wide for `?w=` (`pkg/imagecache`). A token is the source's address with a signature, so the server only fetches what it handed out. Art is also downloaded in the background 30 s after start and after every match, so it shows without the internet. |
| `GET /api/titles/{id}/art?kind=poster\|background` | The poster or background shown now, whether a person chose it (`custom`), and the source's images to choose from (`options`: TMDb posters and backdrops, Cover Art Archive images for albums, Open Library covers for books) |
| `PUT /api/titles/{id}/art` | `{"kind": "poster", "url": "https://…"}`: show this image. It wins over lookups and the cache, and is locked. |
| `DELETE /api/titles/{id}/art?kind=` | Back to the automatic poster or background |
| `POST /api/titles/{id}/art/upload?kind=` | Upload an image (the request body: JPEG, PNG or WebP, up to 20 MB). It's kept in the database (migration 0013) and served at `GET /api/art/{id}`. |
| `PUT /api/titles/{id}/locks` | `{"locked": true, "fields": [...]}`: lock the whole title (nothing changes it automatically) and set which edited fields stay locked. |
| `POST /api/titles/{id}/files/move` | File a title's files by hand (films and music videos): `{"version_ids": [12], "into": 34, "edition": "directors_cut"}`. `version_ids` left out moves all of them (a merge); `into` left out keeps them in this title (only the edition changes), `0` splits them off into a new title with this one's match; `edition` `""` keeps each file's. The files are locked so scans leave them there. A title left with no files is removed: progress and plays go with the files and its file name leads to the other title. Returns `{"batch_id", "title_id", "removed"}`; 409 with the reason when it can't be done. |
| `POST /api/titles/{id}/moves/{batch}/undo` | Undo a change (from either title it touched), if its files haven't moved again since. A removed title comes back with its ID. Returns `{"title_id"}`: where the files went back to. |
| `GET /api/titles/{id}/merge-offers` | Other titles in the library matched to the same film (TMDb ID) with files, not kept apart: `[{"keep": {"title_id", "name", "year", "files": [{"version_id", "edition_type_id", "edition", "label", "duration_seconds"}]}, "lose": {…}}]`. `lose` is the one with fewer files (else the newer). |
| `POST /api/titles/{id}/keep-apart` | `{"other": 34}`: different films; not offered for merging again |
| `GET /api/titles/{id}/move-targets?q=` | Titles in the same library whose name has `q`, with the editions each has files for, for **Belongs to** |
| `GET /api/libraries/{id}/pictures?sort=taken\|place\|type\|folder\|name&order=desc&offset=0&limit=200` | A Pictures library's pictures the person may see: `{"total", "items": [{"title_id", "version_id", "name", "folder", "format", "width", "height", "size_bytes", "taken_at", "taken_from_file", "camera", "orientation", "latitude", "longitude", "place", "group"}]}`; `group` is the heading for that sort |
| `GET /api/versions/{id}/picture?size=400` | A picture as an upright JPEG at most `size` pixels on its long side; without `size`, the file itself (a JPEG copy for HEIC, TIFF and BMP). 415 when it can't be read (most RAW). |
| `GET /api/libraries/{id}/titles` | Titles with their editions and versions. Shows list their season and episode counts instead of files. |
| `DELETE /api/libraries/{id}` | Delete a library (Settings → Libraries → **Delete…**) with its titles and everything CineVault knows about them; files on disk aren't touched. Refused while that library's scan or match runs; its waiting ones are dropped. Optional body `{"keep": {"details": true, "art": true, "progress": true, "overlays": true}}`, nothing kept by default: each title's match, details, edits and locks; posters and backgrounds chosen or uploaded; where playback stopped; the overlay layout. Kept titles get it back when a scan finds a file with the same fingerprint, in any folder and under any name, so a library can be rebuilt on a new drive or share. A kept layout goes to the next new library of that kind, one with the same name first (migration 0015). Returns `{"titles", "kept", "kept_overlays"}`. |
| `GET /api/folders?path=/mnt` | The folders inside a folder on the server, for **Browse…** when adding a library: `{"path", "parent", "folders": [names], "places": ["/mnt", …]}`. Folder names only, never files; hidden folders are left out. Without a path it starts at `/mnt` (or `/`). |
| `GET /api/home` | Home's rows that are on, in order, each filled with only what it shows: `{"rows": [{"id": "spotlight", "titles": […]}, {"id": "continue", …}, {"id": "recent", …}, {"id": "library:3", "library_id": 3, "total": 412, "titles": […]}, {"id": "libraries"}], "counts": {"3": {"titles": 412, "multi_edition": 9}}}`. The spotlight holds up to 5 titles, other rows 7 (music videos 4). |
| `GET /api/settings/home`, `PUT /api/settings/home` | Home's layout (Customize Home…): `{"rows": [{"id": "continue", "on": true}, …]}`, every row in order with `label` when read. Rows left out of a saved layout (a new library, say) come back on; rows of deleted libraries go. The server's default, for everyone who hasn't arranged their own (admins). |
| `GET /api/me/home`, `PUT /api/me/home`, `DELETE /api/me/home` | Your own Home layout, as above plus `"own"` (false: you're on the default, over the libraries you can see); DELETE goes back to the default. Not for a child. |
| `GET /api/settings/analysis`, `PUT /api/settings/analysis` | Settings → Analysis. GET lists every task (`id`, `media_types`, `default`, `built`, `gather`, `needs` (the gather task a feature uses), `options` such as `phash_deep`, and `on` for the server), `fingerprints` (how identifying songs is going) and `phash` (`files`: files, hashed, deep, failed, waiting; `worker`: current file, whether deep, why paused, last problem). PUT `{"phash": true, "phash_deep": false}` changes the tasks and options named; tasks not built yet are refused. `GET/PUT /api/settings/fingerprints {"enabled": …}` still work for the fingerprint task. |
| `POST /api/settings/analysis/run` | Run now, whether the task is on automatically or not: `{"task": "phash", "library_id": 0, "title_id": 0, "deep": true}` (0: every library). Files already done are skipped. Returns `{"queued": files}`. |
| `GET /api/settings/display`, `PUT /api/settings/display` | How titles are shown: `{"rating_region": "US"}`, the two-letter country whose age ratings (G, PG-13, R; 12, 15, 18) titles carry as `content_rating`, on their pages and poster overlays and in library filters (Settings → General → **Rating region**). `"explicit_age": 13-21` (18 by default) is what songs and music videos marked explicit count as. |
| `GET /api/settings/sources`, `PUT /api/settings/sources` | Metadata source choices: `{"audible": false}`. Audible looks audiobooks up by the ASIN their files carry; off by default (see docs/decisions/0002). |
| `GET /api/titles/{id}/episode-orders` | A show's episode order now and the ones it can have: `{"current": "tmdb", "orders": [{"id", "name", "source", "note"}]}`. TMDb's aired order (`tmdb`), TMDb episode groups (`tmdb-group:<id>`), and TheTVDB's orders (`tvdb:dvd`…) when `CINEVAULT_TVDB_KEY` is set (docs/decisions/0003). |
| `PUT /api/titles/{id}/episode-order` | `{"order": "tvdb:dvd"}`: the show's episode details are cleared and fetched in that order. Returns `{"order", "episodes"}`. Refused while a scan or match runs. |
| `GET /api/settings/metadata-keys` | Each metadata source's key: `[{"id", "name", "what", "env", "get_url", "from": "yours" \| "env" \| "builtin" \| "", "hint", "has_builtin"}]`. Never the key itself (docs/decisions/0004). |
| `PUT /api/settings/metadata-keys/{id}`, `DELETE …/{id}` | `{"value": "…"}` sets your own key for `tmdb`, `tvdb`, `tvdb_pin`, `comicvine`, `googlebooks` or `fanart`, used from the next call; `DELETE` goes back to the environment's or the built-in key. |
| `GET /api/kept`, `DELETE /api/kept` | What deleted libraries left waiting (`{"titles": 12, "overlays": [{"library_name", "media_type"}]}`), and forgetting all of it. |
| `PUT /api/libraries/{id}/overlays` | What the library's posters show: `{"bottom_left": [{"type": "quality", "options": {"resolution": true, "hdr": true}}], "right": [{"type": "ratings", "options": {"tmdb": true}}]}`. Spots: `top_left`, `top`, `top_right`, `left`, `right`, `bottom_left`, `bottom`, `bottom_right`. Overlays: `ratings`, `content_rating` (the age rating for the rating region; on movie and TV posters by default, top left), `quality`, `audio`, `edition`, `year`, `runtime`, `new`, `cache`, `series`, `tracks`. `null` goes back to the default for the library's kind (migration 0014). |
| `GET /api/libraries/{id}/browse` | A library a page at a time, as its page shows it. `?sort=` is `title` (default), `added`, `released`, `year`, `rating` or `runtime`, with `?order=asc` or `desc`; titles with no value sort last either way. Filters: repeated `?genre=` (any of them), repeated `?rating=` (age ratings in the rating region, any of them), `?year_from=` and `?year_to=`. Sorted by title, `?from=B` starts at a letter (`#` or empty for the start). `?offset=` and `?limit=` (default 60, at most 200) page on. Returns `{"titles": […], "more": true}`; the first page adds `total` (titles passing the filters), `facets` (`{"genres": [{"value", "count"}], "ratings": […], "year_min", "year_max"}`, for the whole library) and, sorted by title, `letters` (titles per first letter, `#` for anything not A–Z). Libraries listed by artist or author (music, music videos, books, audiobooks) sort and letter by the artist in title order. The library page keeps the sort and filters in its address. `?artist=` and `?series=` show one artist's or author's, or one series', titles; `?rating=none` the titles with no rating. |
| `POST /api/libraries/{id}/rate?<browse filters>` | `{"rating": "18+"}` rates, by hand, every title the browse filters find (all pages) in the server's rating region; `""` takes the hand ratings away. Answers `{"rated": n}`. Admins. |
| `GET /api/titles/{id}/tracks` | An album's songs (or an audiobook's parts) and their files per edition, with chapter marks |
| `GET /api/titles/{id}/progress`, `PUT …` | Where playback of a title stopped (movies, episodes and audiobooks resume from it): `{"version_id": 5, "position_seconds": 812.4}`. Library titles also carry it as `progress`, with the file's length, for Home's Continue row. Each person's own; saving also records the play |
| `GET /api/titles/{id}/episodes` | A show's seasons and episodes with their files, including episodes TMDb lists that the library doesn't have |
| `POST /api/playback` | Start playing a file: `{"version_id": 2, "caps": {...}}`. Returns a direct file URL, or an HLS playlist URL when the file needs converting. |
| `GET /api/playback/{session}/index.m3u8`, `…/segN.ts` | HLS playlist and segments for a session |
| `DELETE /api/playback/{session}` | Stop a session |
| `GET /api/versions/{id}/thumb` | A still from a video file (a third of the way in), made on first request and cached |
| `GET /api/versions/{id}/cover` | Album cover for a music file: `cover.jpg`/`folder.jpg` next to it, or the art embedded in the file |
| `GET /api/versions/{id}/pages/{n}` | Page n (from 0) of a comic, as an image |
| `GET /api/versions/{id}/file` | The original file, with range requests for seeking |
| `GET /api/cache` | CineVault Cache status for Settings: subscription, settings, where the token comes from (`token_source`: `environment` or `saved`) and its last 4 characters (`token_hint`; never the token), last check and share, titles per cache state |
| `PUT /api/cache/settings` | `{"enabled": true, "check_interval": "24h", "share": true}`; fields left out keep their value. `enabled` is the master switch. Intervals are `1h`, `6h`, `24h`, `168h` or `manual` |
| `PUT /api/cache/token`, `DELETE …` | Save a subscriber token, `{"token": "cvc_…"}`: checked with the cache first (422 if refused; saved with a `note` if the cache can't be reached), then a check starts. 409 when `CINEVAULT_CACHE_TOKEN` is set |
| `POST /api/cache/check` | "Check now": starts a check in the background (202); `GET /api/cache` shows `checking` until it ends |
| `POST /api/titles/{id}/report` | Report a mistake in the cache's information: `{"edition": "directors_cut", "field": "runtime", "message": "…"}` |

The health check reports:
- `status`: `ok`, or `degraded` with HTTP 503 when the database can't be reached or FFmpeg is missing
- whether the database is reachable, and its schema version
- the FFmpeg version and hardware acceleration methods
- each NVIDIA encoder, and whether it worked in a real test encode
- the GPUs found

### Settings

Settings come from environment variables:

| Variable | Default | Purpose |
|---|---|---|
| `CINEVAULT_DATABASE_URL` | none, required | PostgreSQL URL, for example `postgres://user:pass@127.0.0.1:5432/cinevault` |
| `CINEVAULT_LISTEN` | `:8456` | HTTP listen address |
| `CINEVAULT_FFMPEG` | `ffmpeg` | Path to the FFmpeg binary |
| `CINEVAULT_FFPROBE` | `ffprobe` | Path to ffprobe, used to read media files |
| `CINEVAULT_TRANSCODE` | `auto` | Video conversion device: `auto` (best working, falling back to CPU), `nvenc` or `cpu` |
| `CINEVAULT_TRANSCODE_GPU` | any | NVIDIA GPU number to use, e.g. `0` |
| `CINEVAULT_TRANSCODE_DIR` | system temp folder | Where stream segments are written while videos play; cleaned up automatically |
| `CINEVAULT_CACHE_DIR` | `~/.cache/cinevault` | Thumbnails and other things CineVault can recreate |
| `CINEVAULT_TRANSCODE_PAUSE_AHEAD` | `3m` | Pause a conversion once it is this far ahead of the player |
| `CINEVAULT_TRANSCODE_RESUME_AHEAD` | `90s` | Resume it when the lead drops to this; must be less than the pause setting |
| `CINEVAULT_TRANSCODE_KEEP_BEHIND` | `3m` | Keep this much already-watched video for quick rewinds; older segments are deleted |
| `CINEVAULT_CACHE_URL` | `https://cache.cine-vault.tv` | The CineVault Cache service |
| `CINEVAULT_CACHE_TOKEN` | none | A CineVault Cache subscription token. Optional: the token can instead be saved in Settings → CineVault Cache, which checks it with the cache first. When this variable is set it wins, and Settings shows it read-only. Without any token the server only shares titles with the cache (if sharing is on). `make run` reads both from `~/.config/cinevault/cache.env`. |
| `CINEVAULT_TMDB_TOKEN` | none | TMDb API read access token. Without it, titles aren't matched to TMDb. `make run` reads it from `~/.config/cinevault/tmdb.env`. |
| `CINEVAULT_COMICVINE_KEY` | none | Comic Vine API key (free at comicvine.gamespot.com/api). Without it, comic series aren't looked up. `make run` reads it from `~/.config/cinevault/comicvine.env`. |
| `CINEVAULT_GOOGLE_BOOKS_KEY` | none | Optional Google Books API key. Google Books is the fallback for books and audiobooks Open Library doesn't have; without a key it uses a small anonymous quota, often used up. `make run` reads it from `~/.config/cinevault/googlebooks.env`. |
| `CINEVAULT_TVDB_KEY`, `CINEVAULT_TVDB_PIN` | none | TheTVDB API key (thetvdb.com/api-information), and the PIN for user-supported keys. Turns on TheTVDB's episode orders for shows. `make run` reads them from `~/.config/cinevault/tvdb.env`. |

### TV file names

A TV library holds one folder per show. The show name comes from that folder (a year in brackets and a `{tmdb-123}` tag are optional), and the season and episode from the file name:

```
3 Body Problem/Season 1/3 Body Problem - S01E01 - Countdown.mkv
Doctor Who (2005) {tmdb-57243}/Season 01/Doctor Who (2005) - S01E01 - Rose.mkv
Lost/Season 1/Lost - S01E01-E02 - Pilot.mkv          (one file, two episodes)
Sherlock/Specials/Sherlock - S00E01 - The Abominable Bride.mkv
```

`S01E01`, `s1e1`, `S01.E01` and `1x01` all work. Files with no season and episode number are listed as scan errors. Subtitle files next to the video (`.srt`) are ignored for now.

### Music and music video file names

Music is read from the files' tags first (album, album artist, track, disc, date, genre). The folders fill any gaps, and an album folder's year and edition win over tags, so one oddly tagged song can't split an album:

```
3 Doors Down/Away From the Sun (2002)/3 Doors Down - 01 - When I'm Gone.flac
Adele/25 (Deluxe Edition) (2015)/01 Hello.flac       (a Deluxe edition of 25)
Pink Floyd/The Wall (1979)/CD2/01 - Hey You.mp3      (disc 2)
```

Music videos are named `Artist - Song (Edition).mp4`, for example `Alice In Chains - No Excuses (MTV Unplugged).mp4`, or kept in an `Artist/` folder. Brackets that name an edition (Live, Unplugged, Lyric Video, U.S. Version...) make an edition of the same song.

### Audiobook file names

An `.m4b` (or any file with chapters) is a whole book; a folder of MP3s is one book whose files are its parts. Tags come first (album or title, author, narrator in `composer` or `narrator`, description). Folders fill the gaps: the top folder is the author and the one nearest the book a series, and a single folder counts as a series only when it's named like one:

```
The John Matherson Series/One Second After.m4b           (series; author from the tags)
Brandon Sanderson/Mistborn/The Final Empire/01 - ….mp3   (author / series / book of parts)
J.R.R. Tolkien - [The Lord of the Rings 02] - The Fellowship of the Ring.m4b   (series and number)
```

### Ebooks

EPUB, AZW3, MOBI and FB2 read in the browser (with [foliate-js](https://github.com/johnfactotum/foliate-js)); PDFs open in the browser's own viewer. Title, author, series and cover come from the book file itself (the EPUB package, the AZW3 header), then from names like `Author/Author - [Series 05] - Title.epub`. Copies of one book in several formats are listed together, and the reading position is saved per book.

### Comics

A comic library holds one folder per series, with one file per issue: `Aliens - Book One/Aliens - Book One - 1.cbr`. The issue number comes from the end of the name (`- 2`, `#002`, `Issue 12`), and a `ComicInfo.xml` inside the archive wins when there is one. CBZ works out of the box; CBR, CB7 and CBT need `bsdtar` (`sudo apt install libarchive-tools`), and are unpacked into the cache on first read so pages turn quickly (the 12 most recent are kept).

### Versions

The version is `v<VERSION file>.<build>`, for example `v0.0.1.238`. The build number is the count of commits on the branch you built, so it goes up by one with every push; it needs a full clone (not `--depth`). Change `VERSION` by hand to start a new release line. The build also records the commit, with `-dirty` when there were uncommitted changes.

The web app shows the version above Settings, with the commit on hover, and `GET /api/health` reports both.

## Project layout

| Path | Contents |
|---|---|
| `cmd/cinevault` | Server entry point |
| `web/` | Web app (React + TypeScript), built into `internal/webui/static` |
| `internal/catalog` | Library data types shared by the database and the API |
| `internal/config` | Settings from environment variables |
| `internal/db` | PostgreSQL connection, migrations and queries |
| `internal/match` | Matches titles to TMDb (title and year rules) |
| `internal/mediainfo` | Reads codecs, resolution, HDR and audio with ffprobe |
| `internal/probe` | FFmpeg, GPU and hardware-encoder detection |
| `internal/scan` | Library scanner and file-name parser (title, year, edition) |
| `internal/server` | HTTP API |
| `internal/tmdb` | TMDb API client |
| `internal/transcode` | Direct-play decision, FFmpeg commands, HLS streaming sessions |
| `internal/webui` | Serves the built web app from the server binary |
| `internal/cachesync` | The CineVault Cache client: lookups after matching, the scheduled update check, and the daily share of titles |
| `internal/comic`, `internal/ebook`, `internal/thumb` | Comic archives (pages), ebook metadata and covers, video stills and cover images |
| `pkg/editionlist` | The built-in Edition List as Go data, shared with the CineVault Cache service; a database test keeps it in step with the migrations |
| `pkg/theme` | The design system "CineVault" (look D · Widescreen): tokens, the shared stylesheet and the bundled fonts, used by the web app and by the CineVault Cache's review UI |
| `pkg/cacheapi` | The CineVault Cache API contract (v1): JSON types, validation rules, a client, and golden files in `testdata/` that pin the wire format |

## Design docs

- Decisions: [`docs/decisions`](docs/decisions/)
- Feature specs: [`docs/specs`](docs/specs/README.md)
- Feature research (Plex, Emby, Jellyfin and user requests): [`docs/research/feature-master-list.md`](docs/research/feature-master-list.md)
- Test server setup (Hyper-V VM with NVIDIA A2): [`docs/environment/test-server.md`](docs/environment/test-server.md)

## Data sources

Movie metadata and images come from [TMDb](https://www.themoviedb.org). This product uses the TMDB API but is not endorsed or certified by TMDB.
