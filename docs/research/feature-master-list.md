# Media Server Feature Master List

Every feature found in Plex, Emby and Jellyfin (docs, pricing pages, source code), merged with what users vote for on each project's request board. Researched 30 Sep 2026. One row per feature, each with an ID for planning. The 20 rows marked "Added" (29 or 30 Nov 2026) come from CineVault's own notes: they weren't part of that research, so their Plex, Emby and Jellyfin columns are blank and they're never marked as gaps.

- **Interactive version** (search, filters, sort by votes): open [`feature-master-list.html`](feature-master-list.html) in a browser after downloading.
- **Spreadsheet version:** [`feature-master-list.csv`](feature-master-list.csv).
- **Earlier version notes:** [`earlier-version-notes.md`](earlier-version-notes.md), the source of the rows marked "Added 29 Nov 2026" and of the "Earlier notes" lines.

**Totals:** 164 features + 22 added · 40 offered by all three · 50 gaps (none of the three fully offers them, marked **Gap**).

**CineVault (8 Dec 2026):** 37 done · 6 built, not yet tested on the server · 34 partial · 101 not started · 8 not planned. The 20 done with nothing left to finish are in **Completed** at the bottom. The last three columns track CineVault: what it has and what's left. "Earlier notes" in To finish is what the previous version's notes asked for; "asked for less" means CineVault already goes further. To change any of it, edit `cinevault_status.py` and run `python3 docs/research/cinevault_status.py`, which updates this file, the CSV and the HTML.

**CineVault status key:** Done · Untested (built, not yet tried on the server) · Partial · Not started · Not planned.

**Status key:** Yes · Paid (needs a subscription) · Partial · Plugin · In progress · Planned · Requested (open user request) · No · — (no evidence found either way, not necessarily missing).

Vote counts come from different boards and aren't comparable across them: Plex's forum totals accumulate since 2012, Jellyfin's board was read live on 30 Sep 2026, and Emby figures are forum likes.

## Library & media types

| ID | Feature | Plex | Emby | Jellyfin | Top votes | Notes | CineVault | What CineVault has | To finish |
|---|---|---|---|---|---|---|---|---|---|
| LIB-03 | Photo library | Yes | Yes | Yes | — |  | **Done** | Pictures (4 Dec, tried on .60): read from the files alone (EXIF date, camera, GPS with the nearest town from a built-in GeoNames copy), sorted and grouped by date, place, type, folder or name, a full-screen viewer, collections as albums, pHash, duplicates. Phase 2 (8 Dec, on .60 and tried 8 Dec): editing date, place and rotation by hand (one or many, kept through rescans), slideshows with playlist music, a map (off until turned on; OpenStreetMap or your own tiles), RAW previews, RAW+JPEG and Live Photo pairs as one picture, phone videos. Spec: docs/specs/pictures.md. | Try RAW files and phone videos on .60 when there are some. Faces and camera upload are scaffolded (APP-14, later). |
| LIB-07 | Audiobooks as a full library type | Requested | Yes | In progress | 2,264 (Plex) | Jellyfin: 857 votes, in progress. | **Untested** | Audiobooks with chapters, resume and speed; Open Library, Google Books, Audible. Series pages (books in order, Continue the series, missing numbers), a Series tab (per-library switch), author pages, Up next in the series when an audiobook ends (starts by itself after a 10-second countdown), Continue the series and More by authors you read rows, editions on cards and title pages (9 Dec, tried on .60; spec docs/specs/book-series.md). | Check the redrawn missing-book card and the Up next countdown on .60. Later: books in a series you don't have, from Audible or Open Library. Earlier notes: Open Library only; author, series and number, content rating, awards, year, origin country, edition. Earlier notes asked for less: CineVault also uses Google Books and Audible. |
| LIB-08 | Podcasts | — | Paid | Requested | 563 (Jellyfin) |  | **Not started** | — | Podcast feeds: subscribe by RSS, download new episodes. |
| LIB-09 | Internet radio stations **Gap** | Requested | Plugin | — | 284 (Plex) | Emby via the TuneIn plugin. | **Not started** | — | Internet radio stations by stream URL. |
| LIB-11 | Multiple versions or cuts of one movie | Yes | Yes | Partial | 1,459 (Plex) | Implemented in Plex. Jellyfin: better handling across folders requested (265). | **Done** | Editions and versions per movie, from the Edition List (version 5, 2 Dec); the cache knows cuts. The title page shows a non-plain edition as a chip, Play Extended and the chosen edition's running time, and each edition fact's status from the cache (settled, confirmed, one source) in the Cache panel (1 Dec). Files filed by hand (3 Dec, tried on .60 4 Dec): Edit → Files sets each file's edition and the title it belongs to (another title, or one of its own), kept through scans; a "Same film?" offer merges two titles matched to the same film; every change can be undone. | Pick the version per device (transcoding-devices spec). Merge and split for TV episodes and albums; a library-wide list of titles to merge. Earlier notes: Eight editions (Theatrical, TV, Special, Extended, Remastered, Director's Cut, Unrated, Anniversary), each with what's added, runtime and content rating, and a parent movie. Earlier notes asked for less: the Edition List has 45 entries across every kind of title. |
| LIB-12 | Missing and upcoming episodes shown in a series | — | Yes | In progress | 343 (Jellyfin) | Jellyfin's main branch adds a TMDb task that creates placeholder episodes. | **Done** | Missing and upcoming episodes listed with each show. | A switch to hide missing episodes. |
| LIB-13 | Trailers and extras (behind the scenes, deleted scenes) | Yes | Yes | Yes | 585 (Jellyfin) | Jellyfin: online trailers plugin requested. Plex: TV series DVD extras requested (516). | **Not started** | — | Local extras folders (Trailers, Behind The Scenes, Deleted Scenes) and online trailers. |
| LIB-14 | CUE sheet support for albums **Gap** | — | — | Requested | 170 (Jellyfin) |  | **Not started** | — | Split one-file albums by their CUE sheet. |
| LIB-15 | Adult movie libraries matched to ThePornDB (TPDB, TMDb and OMDb IDs kept) | — | — | — | — | Added 29 Nov 2026 from CineVault's own notes; not part of the 30 Sep research. | **Partial** | Adult movies, a library kind (4 Dec, tried on .60 with access for a member and a child): matched on TMDb with its adult titles (Fix match too); always 18+, hidden from everyone but admins until given access, never shown to a child; never looked up on or shared with the CineVault Cache. | ThePornDB matching, keeping TPDB, TMDb and OMDb IDs, for films TMDb doesn't have. |
| LIB-16 | Adult clip libraries: no lookups; genres, tags and collections by hand | — | — | — | — | Added 29 Nov 2026 from CineVault's own notes; not part of the 30 Sep research. | **Partial** | Adult clips, a library kind (4 Dec, tried on .60): named from the files, never looked up online or sent to the cache, a still from the video as the card; always 18+, hidden until given access, never shown to a child. Collections work for grouping. | Genres and tags set by hand (tags aren't built yet, MET-06). |

## Metadata & organization

| ID | Feature | Plex | Emby | Jellyfin | Top votes | Notes | CineVault | What CineVault has | To finish |
|---|---|---|---|---|---|---|---|---|---|
| MET-01 | Automatic metadata and artwork (TMDb, TVDB, OMDb, MusicBrainz, AudioDB, Fanart.tv) | Yes | Yes | Yes | — |  | **Untested** | TMDb, TheTVDB, MusicBrainz, Open Library, Google Books, Audible, Comic Vine; the cache's combined record for subscribers. | Test on .60; Fanart.tv artwork for free servers; settle licences for a paid product. Earlier notes: Movies: TMDb and OMDb (IMDb, Rotten Tomatoes, Metacritic). TV: TheTVDB and TMDb. Music and music videos: MusicBrainz. Books: Open Library. Comics: Comic Vine. Users can add their own API keys. Earlier notes asked for less on sources; OMDb for free servers is still to do. |
| MET-02 | Local NFO metadata (Kodi style) | No | Plugin | Yes | — |  | **Partial** | IDs read from Kodi .nfo files for matching. | Read titles, plots, artwork and other fields from .nfo as well. Earlier notes: Import NFO and Export NFO switches per library. |
| MET-03 | Custom metadata provider framework | Yes | Plugin | Plugin | 705 (Plex) | Plex providers are standalone web services in any language. External provider IDs request implemented. | **Partial** | The CineVault Cache acts as one combined provider for subscribers. | A way to add other providers (plugins). |
| MET-04 | Anime metadata sources **Gap** | — | Plugin | Plugin | — |  | **Not started** | — | AniDB or AniList for anime, with absolute episode numbers. |
| MET-05 | Collections (automatic and manual) | Yes | Yes | Yes | — |  | **Partial** | Collections, phase 1 (30 Nov): server-wide collections across libraries, made by hand or from TMDb's (with the films you don't have as Not in library), release, name and date-added orders plus custom orders with sections, each person's chosen order, the Collections page and each collection's page; Add to collection on a title's menu; Remove from collection on each item, and the automatic TMDb collections switch in Settings (1 Dec). | Phase 2: one card or members in library grids, Part of with previous and next on title pages, Play and Up Next in collection order. Phase 3: seasons and episodes as entries, pinned editions, placeholders from a TMDb search. Earlier notes: Collections and series membership with an order in the series. |
| MET-06 | Edit metadata, tags and artwork | Yes | Yes | Yes | — |  | **Done** | Edit details, lock fields or titles, choose, upload or link art, Fix Match; an age rating set by hand (29 Nov), or for everything a library page shows (30 Nov). Age ratings for books, comics and music from files, Google Books, Open Library, the cache and a library fallback (30 Nov). | Tags (none yet). |
| MET-07 | Bulk-edit metadata for many items | Yes | Requested | Requested | 186 (Jellyfin) | Emby: 93 likes. | **Not started** | — | Select many titles (the new filters help) and edit or lock them together. |
| MET-09 | Keep original title option **Gap** | — | — | Requested | 315 (Jellyfin) |  | **Not started** | — | A setting to show original-language titles. |
| MET-10 | Metadata in multiple languages **Gap** | — | — | Requested | 212 (Jellyfin) |  | **Not started** | — | A metadata language per library; ask TMDb in that language. |
| MET-11 | Alternate episode orders (DVD, absolute) | Yes | Yes | Yes | — |  | **Untested** | TMDb episode groups and TheTVDB orders per show. | Test on .60. |
| MET-12 | Flatten single-season shows | Yes | — | Requested | 170 (Jellyfin) | A second similar request has 160 votes. | **Partial** | A one-season show lists its episodes without a season picker. | Check it reads as flat everywhere (home rows, Continue). |
| MET-14 | Ignore rules for files and folders | Yes | Yes | Yes | — | Jellyfin 10.11 uses .gitignore-style rules; Plex uses .plexignore. | **Not started** | — | Ignore files and folders (.cvignore or .plexignore, plus patterns per library). |
| MET-15 | Folder view for libraries | Yes | Yes | Requested | 438 (Jellyfin) |  | **Partial** | Pictures libraries group by Folder (4 Dec). | Browse other kinds of library by their folders. |
| MET-16 | Robust music tag organization (ID3 and similar) | Requested | Yes | Yes | 866 (Plex) |  | **Partial** | Picard's MusicBrainz IDs, original-year tags, disc folders, album joining. Songs and music videos identified by their sound with fpcalc and AcoustID, tagged or not (30 Nov; on .60, 1,043 of 1,054 files matched). | Artist and album-artist handling; using a song's recording to fix an album's match. |
| MET-17 | Auto-organize downloaded files into the library **Gap** | No | Plugin | No | — |  | **Not started** | — | Move and rename new downloads into the library (or leave this to Sonarr and Radarr). |
| MET-18 | Search across all libraries | Yes | Yes | Yes | — |  | **Not started** | — | A search box across all libraries, with an Include in search switch per library (as Show on Home; personal and adult libraries off by default). Earlier notes: An "Include in Search" switch per library. |
| MET-19 | Search within one library **Gap** | — | Requested | — | 30 (Emby likes) | Emby's most-replied open request (130 replies). | **Not started** | — | Search inside a library, alongside the new filters. |
| MET-20 | Search and filter by tag or genre **Gap** | — | — | Requested | 256 (Jellyfin) |  | **Partial** | Filter a library by genre, age rating ("Not rated" too), years, artist or author, and series (30 Nov). | Tags, and search by genre across libraries. |
| MET-21 | Filter by audio language **Gap** | — | — | Requested | 172 (Jellyfin) |  | **Not started** | — | Filter by audio language (track languages are read already). |
| MET-23 | Duplicate detection by perceptual hash (pHash) for video, acoustic fingerprint for audio | — | — | — | — | Added 29 Nov 2026 from CineVault's own notes; not part of the 30 Sep research. | **Partial** | Songs and music videos are identified by their sound (Chromaprint and AcoustID, migration 0030). Gather pHash (4 Dec; 350 files hashed on .60): nine frames of every video, with an optional Deep scan (a frame a second); pictures one hash. The Duplicates page (6 Dec, not yet on .60): same video at another quality, trimmed copies and different cuts (Deep scan), duplicate pictures, per library or all; Ignore, Merge or Delete, a failed delete merged and kept listed. | Duplicate songs by recording; running Find duplicates automatically. |
| MET-24 | More title fields: studio, release country, tags, trailer URL, show status, OMDb ID | — | — | — | — | Added 29 Nov 2026 from CineVault's own notes; not part of the 30 Sep research. | **Partial** | IMDb ID kept. Subscribers get studios, countries, languages, network and show status from the cache. | Store studio, country and status for free servers too (TMDb sends them); trailer URL and OMDb ID; tags you add yourself (MET-06). |
| MET-25 | Awards for every kind of title (songs, albums, books), not just films | — | — | — | — | Added 29 Nov 2026 from CineVault's own notes; not part of the 30 Sep research. | **Partial** | Film awards from the cache for subscribers. | Song, album and book awards (Wikidata is a free source). |
| MET-26 | Comic key notes (first appearances, deaths) | — | — | — | — | Added 29 Nov 2026 from CineVault's own notes; not part of the 30 Sep research. | **Not started** | — | Key notes per issue from Comic Vine's character and story-arc data. |
| MET-27 | Export NFO files | — | — | — | — | Added 29 Nov 2026 from CineVault's own notes; not part of the 30 Sep research. | **Not started** | — | Write a Kodi .nfo beside each title, per library. |
| MET-28 | Per-library switch to turn metadata lookups off | — | — | — | — | Added 29 Nov 2026 from CineVault's own notes; not part of the 30 Sep research. | **Partial** | "Prefer what the files say" per library. Personal videos, Adult clips and Pictures libraries are never looked up (4 Dec). | A switch that stops lookups for any other library. |
| MET-29 | Matching thresholds in Settings (automatic %, manual %, candidates shown) | — | — | — | — | Added 29 Nov 2026 from CineVault's own notes; not part of the 30 Sep research. | **Partial** | Fixed: 80% for a close match held for review. | Settings for the automatic and manual minimums and how many candidates Fix Match lists. |
| MET-30 | Book printings and editions (1st, 2nd, illustrated) | — | — | — | — | Added 29 Nov 2026 from CineVault's own notes; not part of the 30 Sep research. | **Partial** | The Edition List has book editions (Anniversary, Illustrated, Deluxe). | Printings (1st, 2nd) as versions, not editions (decision 0003). |
| MET-31 | Keep a title's progress, edits and edition when its files are moved or renamed | — | — | — | — | Added 30 Nov 2026 from CineVault's own work; not part of the 30 Sep research. | **Partial** | Each file's fingerprint (its size plus a hash of its first and last 64 KiB) is stored; files of a deleted library kept for later get their details back by it, in any folder and under any name. | Within a library: when a scan finds a new file whose fingerprint matches a missing one, move that file to its new path instead of adding it, keeping progress, edits, edition and analysis results. Matters now that a library can have several folders (30 Nov). |

## Playback & streaming

| ID | Feature | Plex | Emby | Jellyfin | Top votes | Notes | CineVault | What CineVault has | To finish |
|---|---|---|---|---|---|---|---|---|---|
| PLY-02 | Hardware-accelerated transcoding | Paid | Paid | Yes | — | Jellyfin supports NVENC, QSV, VAAPI, AMF, VideoToolbox, V4L2 and RKMPP. Emby is free on Shield and WD NAS. | **Partial** | NVIDIA (NVENC). | Intel QSV and VA-API; a transcoding section in Settings. Earlier notes: Transcoder type (Intel QSV, NVIDIA, CPU) and a maximum number of simultaneous conversions. |
| PLY-03 | AMD hardware encoding | Requested | — | Yes | 848 (Plex) |  | **Not started** | — | AMD through VA-API (Linux) and AMF. |
| PLY-04 | HDR tone mapping | Paid | Paid | Yes | — |  | **Not started** | — | Tone-map HDR to SDR when converting for SDR screens. |
| PLY-05 | AV1 support | Yes | — | Yes | 534 (Plex) | Implemented in Plex. | **Partial** | AV1 plays directly where the browser supports it. | Convert AV1 for browsers that can't play it; test. |
| PLY-06 | HEVC (H.265) transcoding output | Requested | Yes | Yes | 247 (Plex) |  | **Not started** | — | Convert to HEVC where the device plays it (transcoding-devices spec). |
| PLY-07 | Pre-transcoded or optimized versions | Yes | Paid | Requested | 979 (Jellyfin) |  | **Not started** | — | Make smaller copies ahead of time. |
| PLY-08 | Automatic hardware transcoding self-test **Gap** | — | — | Planned | 423 (Jellyfin) |  | **Not started** | — | Test each GPU encoder at startup and show the result in Settings → Playback. |
| PLY-09 | Default remote streaming to maximum quality **Gap** | Requested | — | — | 1,289 (Plex) |  | **Not started** | — | Comes with remote access (REM-01). Earlier notes: A server default quality: Original (direct play) and the usual steps below it; a per-user default too. |
| PLY-10 | Faster remote streaming over parallel connections **Gap** | Requested | — | Planned | 231 (Jellyfin) | Plex: 208 votes. | **Not started** | — | Comes with remote access (REM-01). |
| PLY-11 | Buffer the main movie during pre-roll **Gap** | Requested | — | — | 589 (Plex) |  | **Not started** | — | Comes with cinema mode (PLY-18). |
| PLY-12 | Pre-buffer the next episode **Gap** | — | — | Requested | 222 (Jellyfin) |  | **Not started** | — | Start the next episode's stream before this one ends. |
| PLY-14 | Playback stats overlay (stats for nerds) **Gap** | — | — | Planned | 219 (Jellyfin) | Requested for the Android TV app. | **Not started** | — | A stats overlay in the player: direct or converted, bitrate, codecs, buffer. |
| PLY-16 | Skip intro, credits, recap, previews and commercials | Paid | Paid | Yes | 271 (Plex) | Jellyfin segment types: Intro, Outro, Recap, Preview, Commercial. Plex: always-on auto-skip requested. | **Not started** | A Find intros, recaps and credits switch (and Find commercials) in Settings → Analysis, per server and per library, not built yet. | Detect intros and credits (audio fingerprints or chapters) and offer Skip. Earlier notes: Intro, credits and recap detection switches per library; auto-skip for each in Settings. |
| PLY-17 | Seek-bar preview thumbnails | Yes | Yes | Yes | — |  | **Not started** | Seek-bar previews and Chapter pictures switches in Settings → Analysis, per server and per library, not built yet. | Seek-bar preview images (trickplay). Earlier notes: A timeline images switch per library. |
| PLY-18 | Cinema mode (trailers and pre-rolls before a movie) | Yes | Paid | Plugin | — |  | **Not started** | — | Trailers and pre-roll before a movie. |
| PLY-19 | “Are you still watching?” prompt | Yes | — | Yes | — |  | **Not started** | — | Ask after several episodes in a row. |
| PLY-20 | Autoplay next episode | Yes | Yes | Yes | — |  | **Done** | The next episode plays when one ends. | A countdown with Cancel. Earlier notes: Auto-play per user for music, videos, music videos and audiobooks. |
| PLY-21 | Casting to Chromecast | Yes | Yes | Yes | — |  | **Not started** | — | Chromecast from the web app. |
| PLY-22 | DLNA | Yes | Yes | Plugin | — |  | **Not started** | — | A DLNA server. |
| PLY-23 | Watch together (synced remote viewing) | Partial | Requested | Yes | 2,875 (Plex) | Plex removed it from native apps in 2025 (web only now). Jellyfin SyncPlay: invite link (266) and cross-account viewing (164) requested. | **Not started** | — | Watch together, synced (needs accounts first). |
| PLY-24 | Audio normalization (volume leveling) | Yes | — | Yes | — |  | **Not started** | An Even out loudness switch in Settings → Analysis, per server and per library, not built yet. | ReplayGain or loudness levelling for music. Earlier notes: A Normalize audio switch per library with sound. |
| PLY-25 | Preview clips (short previews of a video) | — | — | — | — | Added 29 Nov 2026 from CineVault's own notes; not part of the 30 Sep research. | **Not started** | — | Short preview clips, per library. |

## Subtitles & tracks

| ID | Feature | Plex | Emby | Jellyfin | Top votes | Notes | CineVault | What CineVault has | To finish |
|---|---|---|---|---|---|---|---|---|---|
| SUB-01 | Embedded and external subtitles with styling | Yes | Yes | Yes | — |  | **Done** | Subtitles in the player (4 Dec): tracks inside the file and in files beside it (.srt, .ass, .ssa, .vtt, named after the video or in a Subs folder), text ones shown as WebVTT for direct play and converted streams, picture ones (PGS, DVD) burned into a converted stream from where you were. The browser remembers the language. Text tracks are also listed under the video's ⋮ → Captions. Tried on .60 (6 Dec). | Try a Blu-ray PGS track on .60 (drawn in, GPU encode); .sup and .idx/.sub files beside a video; ASS styling. |
| SUB-02 | Download subtitles from online sources | Yes | Paid | Plugin | — |  | **Untested** | Subtitle downloads for CineVault Cache subscribers (6 Dec): OpenSubtitles through the cache, Settings → Subtitles, languages per library, a background job for missing languages with retries, Find subtitles… in the player with scores and reasons, Remove. | Test on .60 with a real OpenSubtitles account; a title-page Find subtitles…; upgrading a weak match when an exact one turns up. |
| SUB-03 | Automatic subtitle sync **Gap** | Requested | — | — | 687 (Plex) |  | **Untested** | Downloaded subtitles are synced to the audio in the background (6 Dec): speech found with FFmpeg, offsets up to 90 s and 23.976/24/25 fps mix-ups tried, left alone unless clearly better. | Test on .60 with real films; a Sync button for subtitles beside the video that weren't downloaded. |
| SUB-04 | Subtitle timing offset | Yes | Yes | Partial | 179 (Jellyfin) | Missing on Android TV. | **Done** | Timing in the Subtitles panel, half a second at a time (4 Dec). | Remember it per file. |
| SUB-05 | Per-series subtitle and audio preferences | Yes | — | — | 701 (Plex) | Implemented in Plex. | **Not started** | — | Remember subtitle and audio choices per show (needs accounts). |
| SUB-06 | Better subtitle appearance options **Gap** | — | — | Requested | 188 (Jellyfin) |  | **Done** | Size, colour (white, yellow) and background (outline, see-through box, black box), remembered by the browser (4 Dec). | Per person, on the server, once SUB-05 stores choices. |
| SUB-07 | Readable names for audio and subtitle tracks **Gap** | Requested | — | — | 421 (Plex) |  | **Done** | Tracks named from their language, flags and title: "English · SDH", "French · Forced", "English · Commentary with …" (4 Dec). | The same for audio tracks, when audio can be chosen. |
| SUB-08 | Profanity filter **Gap** | — | — | Requested | — | Open request on Jellyfin's board. | **Not started** | — | Mute words using the subtitles. |

## Music

| ID | Feature | Plex | Emby | Jellyfin | Top votes | Notes | CineVault | What CineVault has | To finish |
|---|---|---|---|---|---|---|---|---|---|
| MUS-01 | Instant mix and artist radio | Yes | Yes | Yes | — |  | **Not started** | — | Instant mix and artist radio from genres and MusicBrainz tags. |
| MUS-02 | Smart (rule-based) playlists | Yes | Requested | Planned | 588 (Jellyfin) | Also on Emby's tracked list. | **Not started** | — | Rule-based playlists. |
| MUS-04 | Import playlists (M3U) **Gap** | — | Requested | — | — | On Emby's tracked list. | **Done** | Import M3U and M3U8 (8 Dec; on .60 and tried): matched by file path, then file name, then #EXTINF artist and title; what didn't match is listed. | Export a playlist as M3U. |
| MUS-05 | Gapless playback | Yes | Requested | Requested | 647 (Jellyfin) |  | **Partial** | Near-gapless (8 Dec; on .60 and tried): the next song loads 30 seconds ahead in a second player and starts the moment this one ends; optional crossfade, 1–12 s. | True sample-exact gapless (decoding or re-packaging on the server), if near-gapless isn't enough. |
| MUS-06 | Lyrics (synced display and editor) | Paid | Paid | Yes | 189 (Plex) | Plex: always-visible lyrics requested. | **Not started** | — | Lyrics from .lrc files and tags, shown in sync. |
| MUS-07 | Sound-alike recommendations (sonic analysis) | Paid | — | Partial | — | Jellyfin uses ListenBrainz similar artists. | **Not started** | — | Sound-alike recommendations (audio analysis). |
| MUS-08 | Music visualizer **Gap** | — | Requested | — | — |  | **Not started** | — | A visualizer in the music player. |
| MUS-09 | Lossless (FLAC) playback on Android **Gap** | — | — | Requested | 210 (Jellyfin) |  | **Not planned** | — | Comes with mobile apps (APP-03). |
| MUS-10 | Dedicated music app | Yes | — | — | — | Plexamp. Third-party music clients exist for Jellyfin. | **Not started** | — | A music-only app or view. |
| MUS-11 | Artist pages with artist art; Various Artists compilations | — | — | — | — | Added 29 Nov 2026 from CineVault's own notes; not part of the 30 Sep research. | **Partial** | Artist pages (8 Dec; on .60 and tried): photo (artist.jpg/folder.jpg in the artist's folder, else Wikidata's image from Wikimedia Commons, else album covers), a Wikipedia bio, albums by kind (Albums, EPs & singles, Live, Compilations, Soundtracks & other) from MusicBrainz's release types, Appears on, Your most played, Play all and Shuffle. Various Artists releases skipped when choosing a music video's album. | Fanart.tv artist art through the cache (needs the cache to carry artwork); an Artists view. |

## Accounts & security

| ID | Feature | Plex | Emby | Jellyfin | Top votes | Notes | CineVault | What CineVault has | To finish |
|---|---|---|---|---|---|---|---|---|---|
| USR-01 | Multiple users with per-user libraries and parental controls | Yes | Yes | Yes | — |  | **Done** | Phase 1 (29 Nov, tested on .60): owner with a setup code, household members, admins, email and password sign-in per device, every API call checked; Settings → Users and My account. Phase 2 (29 Nov): libraries Hidden/View/Edit per person, age limits per region, Allow unrated items, ratings set by hand. Phase 3 (29 Nov): children (no sign-in, a grown-up's PIN to leave) and guests (own devices, hidden from the household, only what's shared, an optional last day). Phase 4 (29 Nov): each person's own progress, Continue and Home layout; plays recorded per person. All four phases tested on .60 (30 Nov), with Require PIN to switch users per child. | Remote access, linked servers and play reports are their own rows (REM-01, spec §5, §7). Spec: docs/specs/accounts-and-sharing.md. Earlier notes: A registered owner account, shared accounts and sub-accounts with child safeguards. Library permissions per user, local and remote: None (hidden), View or Edit. |
| USR-02 | Quick profile switching | Yes | Yes | In progress | 154 (Jellyfin) |  | **Done** | Who's watching? on every device, a PIN for each profile, Switch profile in the side bar (29 Nov). Back to Who's watching after a chosen idle time, and optionally in every new tab (1 Dec). | Avatars (USR-14). Earlier notes: Fast user switching with a PIN (4 digits by default). |
| USR-03 | User groups **Gap** | — | Requested | Requested | 202 (Jellyfin) |  | **Not started** | — | User groups. |
| USR-04 | Single sign-on (OIDC / OAuth) **Gap** | Partial | Requested | Planned | 1,191 (Jellyfin) | Centralized login is Emby's top tracked server request. | **Not started** | — | OIDC sign-in. |
| USR-05 | LDAP | No | Paid | Plugin | — |  | **Not started** | — | LDAP. |
| USR-06 | Two-factor authentication | Yes | Requested | Planned | 1,653 (Plex) | Implemented in Plex. Jellyfin 1,103 votes; Emby's most active thread (459 replies). | **Not started** | — | Two-factor sign-in, at least from outside the home network (remote access spec, later). |
| USR-07 | Sign in on a TV with a code or QR | Yes | — | Yes | 225 (Jellyfin) | Jellyfin Quick Connect exists; QR code is planned. | **Not started** | — | Sign in on a TV with a code or QR. |
| USR-08 | Self-service sign-up or invite page | Yes | — | Requested | 227 (Jellyfin) |  | **Partial** | Guest accounts made in Settings → Users, with an optional last day (29 Nov). | Invitation links people use to make their own account; invitations for linked servers (accounts-and-sharing spec §5). |
| USR-09 | Per-user interface language **Gap** | — | — | Requested | 219 (Jellyfin) |  | **Not started** | — | Interface languages (the app is English only). |
| USR-12 | Password rules (length, complexity) and PIN length | — | — | — | — | Added 29 Nov 2026 from CineVault's own notes; not part of the 30 Sep research. | **Partial** | Passwords of 12 characters or more; PINs of 4 to 8 digits; wrong PINs and sign-ins lock for a while; from outside the home, 20 failed sign-ins per address wait 30 minutes (6 Dec). | Rules set in Settings (length, complexity), per the earlier notes. |
| USR-13 | Register the server to an owner account (for subscriptions) | — | — | — | — | Added 29 Nov 2026 from CineVault's own notes; not part of the 30 Sep research. | **Partial** | The owner's account is made with a one-time setup code from the server's log. | Register the server with the owner's account; subscriptions later go through it. |
| USR-14 | Avatars: built-in ones or your own upload | — | — | — | — | Added 29 Nov 2026 from CineVault's own notes; not part of the 30 Sep research. | **Partial** | Each person has a coloured tile with their initial. | Built-in avatars to pick from, or your own upload. |
| USR-15 | Per-user poster overlay layout that overrides the library's | — | — | — | — | Added 29 Nov 2026 from CineVault's own notes; not part of the 30 Sep research. | **Partial** | Overlay layouts per library. | A per-user layout that overrides the library's. |

## Home screen & personal tracking

| ID | Feature | Plex | Emby | Jellyfin | Top votes | Notes | CineVault | What CineVault has | To finish |
|---|---|---|---|---|---|---|---|---|---|
| HOM-01 | Continue Watching and Next Up rows | Yes | Yes | Yes | — |  | **Done** | Spotlight, Continue across every kind of title, Recently added, a row per library; the server picks each row, so Home reads only what it shows (29 Nov). | A Next Up row (HOM-03). |
| HOM-03 | Merge Next Up and Continue Watching **Gap** | — | — | Requested | 202 (Jellyfin) |  | **Not started** | — | Continue already includes the next episode; decide when Next Up is built. |
| HOM-04 | Include playlists and collections in Next Up **Gap** | — | Requested | — | 44 (Emby likes) |  | **Not started** | — | Comes with collections and playlists. |
| HOM-08 | Personal ratings | Yes | — | Planned | 453 (Jellyfin) |  | **Not started** | — | Your own star ratings. |
| HOM-09 | IMDb and Rotten Tomatoes ratings on posters | Yes | — | Requested | 196 (Jellyfin) |  | **Done** | Poster overlays: TMDb rating, IMDb, Rotten Tomatoes and more for subscribers, age ratings, quality, audio, edition (the usual cut is never shown, so "Hide Theatrical" is built in), year, running time, New. A designer per library with eight spots; spots sit in a grid so pills can't overlap, share the width fairly and never split words (4 Dec). | A source-type overlay (Blu-ray, WEB, remux), from the earlier notes. Per-user layouts are USR-15. Earlier notes: Overlays per user (resolution and audio, edition, ratings, content rating, source type), spots in use greyed out, and "Hide Theatrical". |
| HOM-10 | Hide a title from your own view **Gap** | — | — | Requested | — | Open request on Jellyfin's board. | **Not started** | — | Hide a title just for you. |
| HOM-11 | Favorites and played/unplayed marks | Yes | Yes | Yes | — |  | **Partial** | Mark as watched or unwatched (titles and episodes), at 95% by itself, with a check on posters (6 Dec). | Favourites; an Unwatched filter in libraries. |
| HOM-12 | Per-user library order in the side menu | — | — | — | — | Added 29 Nov 2026 from CineVault's own notes; not part of the 30 Sep research. | **Not started** | — | Each person orders the side menu's libraries (accounts are built, so this can be done). |
| HOM-13 | A Recommended tab in each library: rows like Continue, Recently released, Because you watched, Top in a genre | Yes | Yes | — | — | Added 8 Dec 2026 at the owner's request; not part of the 30 Sep research. | **Done** | Each library opens on Recommended (8 Dec, on .60 and tried 8 Dec, all of it), with tabs Recommended \| Library (Albums, Songs and Playlists for music) \| Collections \| Genres, remembered per library. Rows by kind: films get Continue watching, Recently released, Recently added, Top unwatched, Recently watched, Because you watched…, Starring…, Directed by… and three Top in a genre; TV, music, music videos (Recently/Most played, Artists you play), books, audiobooks, comics and pictures have their own. Recently released (TV: Recently aired) shows only full release dates inside the library's window, 30 days by default, on every library with dates. Music videos get genres from MusicBrainz in a background pass (also albums' release dates; hourly, retries after errors). Rows scroll sideways. An admin sets each library's default rows; anyone can keep their own. Spec: docs/specs/library-recommendations.md. | Later: rows from collections, Because you listened. |

## Social & discovery

| ID | Feature | Plex | Emby | Jellyfin | Top votes | Notes | CineVault | What CineVault has | To finish |
|---|---|---|---|---|---|---|---|---|---|
| SOC-01 | Shareable, importable lists | Yes | — | — | — | Plex, 2026. | **Not started** | — | Shareable lists. |
| SOC-02 | Public discussions on titles with spoiler tags | Yes | — | — | — | Plex, June 2026. | **Not planned** | — | Not planned. |
| SOC-03 | Predicted enjoyment score | Yes | — | — | — | Plex Match Score, 2026. | **Not started** | — | Predicted enjoyment from your ratings. |
| SOC-04 | Recommend a title to another user | Yes | Requested | — | — |  | **Not started** | — | Recommend a title to another user (needs accounts). |
| SOC-05 | Discover content across streaming services | Yes | No | No | 1,000 (Plex) | The votes were for a way to turn it off (now implemented). | **Not planned** | — | Not planned. |
| SOC-06 | Trakt sync **Gap** | Requested | Plugin | Plugin | 327 (Plex) |  | **Not started** | — | Trakt sync (the cache already holds a Trakt key for ratings). |
| SOC-07 | Last.fm and ListenBrainz scrobbling | Yes | Plugin | Plugin | — |  | **Not started** | — | Last.fm and ListenBrainz scrobbling. |

## Remote access & sharing

| ID | Feature | Plex | Emby | Jellyfin | Top votes | Notes | CineVault | What CineVault has | To finish |
|---|---|---|---|---|---|---|---|---|---|
| REM-01 | Remote streaming | Paid | Yes | Yes | — | Plex needs Plex Pass or Remote Watch Pass. Jellyfin needs manual setup since 10.11 removed auto port forwarding. | **Partial** | Remote access (6–7 Dec, not yet on .60): "Set it up for me" with a free name (deSEC or Duck DNS) or your own domain; Let's Encrypt by DNS (no port 80; an own domain hands the check over with a CNAME); dynamic DNS; router port by UPnP or NAT-PMP; CGNAT and second routers explained; no relay or CineVault middleman. Advanced: upload, reverse proxy, self-signed, port 80. HTTPS only from outside; failed sign-ins slowed per address; Settings only from home; home subnets; signed-in devices. Spec: docs/specs/remote-access.md. | Try it on .60 with home.cine-vault.tv; a remote quality limit (PLY-09, REM-08); linked servers checking each other (phase 3). |
| REM-02 | Remote access without port forwarding (relay) | Yes | — | No | — |  | **Not planned** | — | The owner's decision (6–7 Dec): no relay or CineVault-run server in the path. UPnP/NAT-PMP, dynamic DNS through deSEC or Duck DNS, a reverse proxy or a VPN such as Tailscale cover most homes; CGNAT is detected and explained. |
| REM-03 | Automatic server discovery on the home network | Yes | Yes | Partial | — |  | **Not started** | — | Find the server on the home network. |
| REM-04 | Share libraries with friends and family | Yes | Yes | Yes | — |  | **Not started** | — | Share libraries with other users (needs accounts). Earlier notes: Remote users get the same None/View/Edit permissions per library. |
| REM-05 | Temporary share links for a file **Gap** | Requested | — | Requested | 579 (Jellyfin) | Plex: share link for people without accounts (331). | **Not started** | — | Expiring share links for one file. |
| REM-06 | Several servers in one app | Yes | Yes | Requested | 177 (Jellyfin) |  | **Not started** | — | Comes with the apps. |
| REM-07 | Merge or federate libraries from several servers **Gap** | — | Requested | Requested | — | Open requests on Jellyfin's and Emby's boards. | **Not started** | — | Merge libraries from several servers. |
| REM-08 | Bandwidth limits per user | Yes | Yes | Yes | — |  | **Not started** | — | Bandwidth limits per user. |
| REM-09 | IPv6 remote access **Gap** | Requested | — | — | 549 (Plex) |  | **Partial** | The HTTPS port listens on IPv6 as well as IPv4, and IPv6 home ranges (::1, fc00::/7, fe80::/10) count as home (6 Dec). | Tried over IPv6 from outside; AAAA records and IPv6 pinholes (remote access phase 3). |
| REM-10 | Link servers: share with another server's owner, who passes it to their household under both servers' limits | — | — | — | — | Added 29 Nov 2026 from CineVault's own notes; not part of the 30 Sep research. | **Not started** | — | Spec: docs/specs/accounts-and-sharing.md §5. The sharing owner sets libraries, a ceiling rating, whether unrated titles show (hidden by default), downloads and stream limits; the friend's server adds its household limits and the stricter wins, checked on the sharing server. A separate section, searched with the friend's own titles (theirs first); video streams straight from the sharing server; no re-sharing. |

## Offline & downloads

| ID | Feature | Plex | Emby | Jellyfin | Top votes | Notes | CineVault | What CineVault has | To finish |
|---|---|---|---|---|---|---|---|---|---|
| OFF-01 | Download to phones and tablets | Paid | Paid | In progress | 1,820 (Jellyfin) | Jellyfin's #1 request (Android offline mode). | **Partial** | The original file can be downloaded in the browser. | Downloads in the apps. |
| OFF-02 | Offline sync that keeps downloads up to date | Paid | Paid | Planned | 816 (Jellyfin) |  | **Not started** | — | Keep downloads up to date. |
| OFF-03 | Download smaller transcoded copies | Paid | Paid | Planned | 517 (Jellyfin) |  | **Not started** | — | Download smaller converted copies. |
| OFF-04 | Batch downloads (whole season or album) | Yes | Paid | In progress | 219 (Jellyfin) |  | **Not started** | — | Download a whole season or album. |
| OFF-05 | Downloads on desktop apps | Yes | Paid | — | — |  | **Not started** | — | Downloads in desktop apps. |

## Live TV & DVR

| ID | Feature | Plex | Emby | Jellyfin | Top votes | Notes | CineVault | What CineVault has | To finish |
|---|---|---|---|---|---|---|---|---|---|
| LTV-01 | HDHomeRun tuners | Paid | Paid | Yes | — |  | **Not started** | — | Live TV and DVR aren't on the plan yet. |
| LTV-02 | M3U IPTV playlists | No | Paid | Yes | — |  | **Not started** | — | Live TV and DVR aren't on the plan yet. |
| LTV-03 | Program guide (XMLTV, Schedules Direct, built-in) | Paid | Paid | Yes | — | Emby includes free guide data for the US, Canada and UK. | **Not started** | — | Live TV and DVR aren't on the plan yet. |
| LTV-04 | DVR recording and series rules | Paid | Paid | Yes | — |  | **Not started** | — | Live TV and DVR aren't on the plan yet. |
| LTV-05 | Multiple guide sources for multiple tuners | Requested | — | Yes | 611 (Plex) |  | **Not started** | — | Live TV and DVR aren't on the plan yet. |
| LTV-06 | Channel groups, renaming and reordering **Gap** | Requested | — | Planned | 437 (Plex) | Jellyfin: IPTV channel groups planned (376). | **Partial** | Channel numbers on one server list; each person pins channels to the side menu (Channels, 6 Dec). | Each person reordering their own Guide; channel groups. |
| LTV-07 | Virtual channels from your own library (PseudoTV) **Gap** | Requested | — | — | 622 (Plex) |  | **Done** | Channels (6 Dec; subscribers; tried on .60): rules over any libraries mixed, live (a 48-hour timetable, the same for everyone) or on demand, numbered on one server list, the Guide, MTV-style credits on music videos; personal, shared and server-wide; pinned to the side menu. | Sharing channels between servers (with linked servers); other apps (M3U, XMLTV); logos; filters by collection, show, artist and unwatched. |
| LTV-08 | Skip commercials in recordings | Paid | — | Partial | — |  | **Not started** | — | Live TV and DVR aren't on the plan yet. |
| LTV-09 | Tvheadend and Vu+ backends **Gap** | No | Plugin | Plugin | — |  | **Not started** | — | Live TV and DVR aren't on the plan yet. |

## Apps & devices

| ID | Feature | Plex | Emby | Jellyfin | Top votes | Notes | CineVault | What CineVault has | To finish |
|---|---|---|---|---|---|---|---|---|---|
| APP-02 | Windows, macOS and Linux apps | Yes | Paid | Yes | — | Emby's free desktop playback stops after one minute. | **Not started** | — | Desktop apps. |
| APP-03 | iOS and Android apps | Yes | Paid | Yes | — | Emby needs an app unlock or Premiere for full playback. | **Not started** | — | iOS and Android apps. |
| APP-04 | Android TV and Fire TV | Yes | Yes | Yes | — |  | **Not started** | — | Android TV and Fire TV. |
| APP-05 | Apple TV | Yes | Yes | In progress | 462 (Jellyfin) | Third-party options (Swiftfin, Infuse) exist today. | **Not started** | — | Apple TV. |
| APP-06 | Roku | Yes | Yes | Yes | — |  | **Not started** | — | Roku. |
| APP-07 | Samsung and LG smart TVs | Yes | Yes | In progress | 253 (Jellyfin) |  | **Not started** | — | Samsung and LG TVs. |
| APP-08 | Hisense VIDAA TVs **Gap** | — | — | Requested | 453 (Jellyfin) |  | **Not started** | — | Hisense VIDAA. |
| APP-09 | Xbox and PlayStation | Yes | Paid | — | — |  | **Not started** | — | Xbox and PlayStation. |
| APP-10 | CarPlay and Android Auto | Partial | Paid | — | — |  | **Not started** | — | CarPlay and Android Auto. |
| APP-11 | Apple Watch | — | Paid | — | 182 (Plex) |  | **Not planned** | — | Not planned. |
| APP-12 | VR headsets and 360° video **Gap** | — | — | Requested | 167 (Jellyfin) |  | **Not planned** | — | Not planned. |
| APP-13 | Kodi add-on **Gap** | Plugin | Plugin | Plugin | — |  | **Not started** | — | A Kodi add-on. |
| APP-14 | Camera upload from phones | Paid | Paid | No | — |  | **Not started** | Scaffold (8 Dec): a Pictures library can name its Uploads folder (writable, inside the library). | Comes with the mobile apps. |
| APP-15 | Voice assistants (Google, Alexa) | Partial | Paid | Requested | 2,461 (Plex) | Google Home is Plex's #3 request; Jellyfin 243. | **Not started** | — | Voice assistants. |
| APP-16 | Remote-friendly TV navigation with a pinned-library sidebar **Gap** | Partial | — | — | — | Plex users demanded the sidebar back after the 2025–26 redesign. | **Not started** | — | Remote-friendly navigation for a TV app. |

## Server & admin

| ID | Feature | Plex | Emby | Jellyfin | Top votes | Notes | CineVault | What CineVault has | To finish |
|---|---|---|---|---|---|---|---|---|---|
| ADM-01 | Admin dashboard: sessions, activity, logs, devices, API keys | Yes | Yes | Yes | — |  | **Partial** | Settings, background jobs with progress and Stop, version and database status. Signed-in devices for everyone with Sign out, in Settings → Remote access (6 Dec). | Sessions, activity and logs pages; API keys for other apps. Earlier notes: A Dashboard at the top of the side menu. |
| ADM-02 | Stop another user's stream | Yes | Yes | Requested | 402 (Jellyfin) |  | **Not started** | — | Stop another user's stream (needs accounts). |
| ADM-03 | Send messages to users' screens | Requested | Yes | Yes | 1,205 (Plex) |  | **Not started** | — | Send messages to screens. |
| ADM-04 | Limit concurrent streams | — | Paid | Yes | — |  | **Not started** | — | Limit streams per user. |
| ADM-05 | Server-wide default settings for users **Gap** | — | — | Requested | 258 (Jellyfin) |  | **Not started** | — | Default settings for new users. |
| ADM-06 | Let non-admins refresh metadata **Gap** | — | Requested | — | — |  | **Not started** | — | Let non-admins refresh metadata (needs accounts). |
| ADM-07 | Scheduled maintenance tasks | Yes | Yes | Yes | — |  | **Partial** | Not-found titles retried hourly per library; the cache update check runs on a schedule, and every 15 minutes while titles wait on research or the cache has published something new (2 Dec). | A Scheduled tasks page: see, run and time each task. |
| ADM-08 | Backup and restore | Partial | Paid | Yes | — | Jellyfin 10.11 lets you pick database, metadata, trickplay and subtitles. | **Not started** | — | Backup and restore of the database and settings. |
| ADM-09 | Choice of database (MySQL, PostgreSQL) **Gap** | No | Requested | In progress | 663 (Jellyfin) |  | **Not planned** | PostgreSQL only (decision 0001). | Not planned. |
| ADM-10 | Usage statistics and reports **Gap** | Partial | Plugin | Plugin | — | Plex users rely on Tautulli. | **Not started** | — | Plays recorded by source (household member, guest, linked server) with reports such as "not watched by anyone since…" (accounts-and-sharing spec §7). |
| ADM-11 | Custom branding and splash screen | — | — | Yes | — |  | **Not started** | — | Custom branding. |
| ADM-12 | Storage checks and startup status screen | — | — | Yes | — |  | **Partial** | Settings → General shows database status; a first-run setup page. Settings → Libraries shows each library's titles, files and space used as of its last scan, with a total that counts a file reached by two paths once (30 Nov). Libraries can have several folders, edited in a popup; a folder can't be in two libraries (30 Nov). | Free space on each drive; a startup status screen. |
| ADM-13 | Keep the computer awake while streaming or recording **Gap** | — | — | Requested | 222 (Plex) | Plex: sleep/wake around DVR recordings. Jellyfin: inhibit idle while streaming. | **Not planned** | — | Not planned: CineVault runs on a server. |
| ADM-14 | Plugin system with a catalog | Partial | Yes | Yes | — | Plex removed plugins in 2018 and now allows only metadata providers. | **Not started** | — | A plugin system. |
| ADM-15 | HTTPS with your own certificate and key (PEM) | — | — | — | — | Added 29 Nov 2026 from CineVault's own notes; not part of the 30 Sep research. | **Untested** | Settings → Remote access (6–7 Dec, sandbox-tested, not yet on .60): Let's Encrypt by DNS through deSEC or Duck DNS (default; an own domain hands the check over with a CNAME) or on port 80, renewed 30 days ahead; an uploaded certificate and key (PEM, checked to match); a reverse proxy; or self-signed (for an IP); HTTPS on 8443. | Try it on .60 with home.cine-vault.tv; Cloudflare as a DNS service (phase 3). |
| ADM-16 | Tells you when a newer version is available | Yes | Yes | — | — | Added 8 Dec 2026 at the owner's request; not part of the 30 Sep research. | **Done** | Settings → General compares this build's commit with GitHub's main (8 Dec, on .60 and tried, Update available seen after a push): at most every 10 minutes with an ETag, on each page load, and Check now; what's new, the update command, a switch to stop checking. Admins see Update available under the version in the side menu. Never updates by itself. | Later, tagged releases instead of every commit. |

## Integrations

| ID | Feature | Plex | Emby | Jellyfin | Top votes | Notes | CineVault | What CineVault has | To finish |
|---|---|---|---|---|---|---|---|---|---|
| INT-01 | Webhooks | Paid | Paid | Plugin | — |  | **Not started** | — | Webhooks for play, scan and new titles. |
| INT-02 | Notifications (email, push) | Yes | Plugin | Plugin | — |  | **Not started** | — | Email and push notifications. |
| INT-03 | Smart home triggers (lights and scenes) | Partial | Paid | Plugin | 265 (Plex) | Philips Hue integration requested. | **Not started** | — | Smart home triggers (from webhooks). |
| INT-04 | Public API with documentation | Yes | Yes | Yes | — |  | **Partial** | A JSON API, listed in the README. | API keys and an OpenAPI description. |

## Completed

Done, with nothing left to finish. A row moves here from its section's table when `cinevault_status.py` marks it Done with nothing in To finish, and moves back if something is added. Earlier notes stay with the row as a record.

| ID | Feature | Plex | Emby | Jellyfin | Top votes | Notes | CineVault | What CineVault has | To finish |
|---|---|---|---|---|---|---|---|---|---|
| LIB-01 | Movie and TV libraries with automatic season and episode grouping | Yes | Yes | Yes | — |  | **Done** | Movies and TV with seasons and episodes, matched to TMDb. | — |
| LIB-02 | Music library | Yes | Yes | Yes | — |  | **Done** | Albums matched to MusicBrainz, covers, album joining; artist pages, a Songs view (sort, search, Play, Shuffle all), playlists, Play next / Add to queue and a queue panel, shuffle and repeat, near-gapless playback and crossfade, song plays counted (8 Dec; on .60 and tried 8 Dec). Spec: docs/specs/music.md. | Earlier notes: Songs with length, artist, album, cover and record label; a Various Artists flag; bitrate and codec. |
| LIB-04 | Home videos and other video libraries | Yes | Yes | Yes | — |  | **Done** | Personal videos (4 Dec, tried on .60): a library kind named from its files, never looked up online, kept off Home's spotlight and Recently added and out of the cache. Adult clips (never looked up) and Adult movies (TMDb with adult titles) too, always 18+, hidden until given access and never shown to children. Home videos (8 Dec, on .60 and tried 8 Dec): recorded-on dates from the video's own tags or its file name, sort by Date recorded, camera file names named by their date, a description and the nearest town from the file, Edit date and place… (one or many, kept through rescans), folders as events (an Events tab, event pages with Play all), On this day, Recently recorded and Events rows; per-library switches for events and dates. Spec: docs/specs/home-videos.md. | Earlier notes: Home videos: title, description, file details; no lookups. |
| LIB-05 | Music videos | Yes | Yes | Yes | — |  | **Done** | Matched to MusicBrainz recordings, MTV-style credits for subscribers; albums and years checked on .60 (4 Dec). | — |
| LIB-06 | Books, comics and PDF reader | Requested | — | Yes | 3,182 (Plex) | Plex's #1 request since 2013. Jellyfin's web app includes book, comic and PDF readers. | **Done** | EPUB, MOBI, AZW3 and FB2 reader, PDFs in the browser; comics as CBZ, and CBR, CB7 and CBT with libarchive-tools (CBZ and CBR reading tried on .60, 8 Dec; CB7 and CBT not tried). Comics: publisher, cover and description from Comic Vine and ComicInfo.xml, issue numbers, and each issue's release date (tried on .60, 9 Dec): its file's ComicInfo.xml date, else Comic Vine's on-sale day or cover month. | Earlier notes: eBooks as audiobooks, with the file type instead of the audio codec. Comics: publisher, issue number, cover, release date, format. |
| LIB-10 | HEIC/HEIF photos **Gap** | Requested | — | — | 637 (Plex) |  | **Done** | Pictures libraries show HEIC/HEIF, TIFF and BMP in the browser: ffmpeg makes a full-size copy, turned upright, kept in the cache folder (4 Dec; HEIC checked on .60). | — |
| MET-08 | Add artwork by URL **Gap** | — | — | Requested | 252 (Jellyfin) |  | **Done** | Art by URL, upload or choice from the sources. | — |
| MET-13 | Hide shows or folders with no video files **Gap** | — | Requested | Planned | 190 (Jellyfin) |  | **Done** | Shows only exist when a scan finds their files. | — |
| MET-22 | Continuous scrolling in library views (no pages) **Gap** | — | — | In progress | 1,178 (Jellyfin) |  | **Done** | Library pages load more as you scroll, with an A–Z bar. | — |
| PLY-01 | Direct play and on-the-fly transcoding | Yes | Yes | Yes | — |  | **Done** | Direct play, or conversion to HLS throttled 3 minutes ahead. | — |
| PLY-13 | Identify Dolby Atmos, DTS:X and DTS-HD MA correctly **Gap** | Requested | — | — | 701 (Plex) |  | **Done** | Files label Atmos, DTS:X, DTS-HD MA and TrueHD correctly. | — |
| PLY-15 | Playback speed control | Yes | Yes | Yes | 1,298 (Plex) | Implemented in Plex. | **Done** | Speed for audiobooks, and in the video player for every browser (0.5× to 2×, < and >), remembered per profile in each browser (6 Dec). | — |
| MUS-03 | Better and shareable playlists **Gap** | Requested | — | — | 1,425 (Plex) |  | **Done** | Playlists (8 Dec; on .60 and tried): a person's own, shared with everyone or picked people (others Add or Make a copy), or server-wide by an admin (others may Hide); add from a song, album, artist or the queue; drag to reorder; only songs the person may play are shown. | — |
| USR-10 | Works without a cloud account | No | Partial | Yes | — |  | **Done** | No account needed; the cache is optional and can be turned off. | — |
| USR-11 | No tracking or telemetry | No | — | Yes | — |  | **Done** | No telemetry; the cache never logs who asked for what (spec §9). | — |
| HOM-02 | Remove an item from Continue Watching | Yes | Yes | Planned | 1,724 (Jellyfin) |  | **Done** | Remove from Continue on a title's menu; the place is kept and playing again brings it back (6 Dec). | — |
| HOM-05 | Customizable home screen sections | Yes | Yes | Planned | 169 (Jellyfin) |  | **Done** | Customize Home: each row on or off, in any order (29 Nov); each person has their own layout, the server's is the default (30 Nov, accounts phase 4). Show on Home per library: whether its titles appear in Spotlight and Recently added (4 Dec). | Earlier notes: An "Include in homepage" switch per library. Customize Home's switch for each library's row does this. |
| HOM-06 | Watchlist | Yes | Requested | Planned | 1,293 (Jellyfin) |  | **Done** | Each person's watchlist: the menu, a Home row and a Watchlist page; a watched film leaves it, a show stays (6 Dec). | — |
| HOM-07 | Watch history | Yes | — | Planned | 830 (Jellyfin) |  | **Done** | A History page and each title's View play history: your own, or everyone's for admins (6 Dec). | — |
| APP-01 | Web app | Yes | Yes | Yes | — |  | **Done** | The web app, with players for video, music, audiobooks, books and comics. | — |

## Lessons, not features

- Plex's 2025–26 TV redesign drew heavy backlash: tasks went from about two clicks to six, the top menu suited a mouse more than a remote, and nobody could opt out.
- Removing a loved feature (Watch Together) produced Plex's second-highest request within months. Users asked for polls before features are cut.
- Reliability complaints (resume position, scrubbing, 30-second playback starts) came up as often as new-feature requests.
- Price is a feature: Plex's lifetime pass rose to $749.99 in July 2026, and paywalled basics (remote streaming, hardware transcoding, downloads) are the main reason users switch.

## Sources

- [Jellyfin Feature Requests (most wanted)](https://features.jellyfin.org/?view=most-wanted)
- [Plex Forum: Feature Suggestions by votes](https://forums.plex.tv/c/feature-suggestions/l/votes)
- [Emby: Feature Request Tracking Thread](https://emby.media/community/topic/85654-feature-request-tracking-thread/)
- [Emby Premiere Feature Matrix](https://emby.media/support/articles/Premiere-Feature-Matrix.html)
- [Plex Pass Feature Overview](https://support.plex.tv/articles/201751006-plex-pass-feature-overview/)
- [jellyfin/jellyfin](https://github.com/jellyfin/jellyfin) and [jellyfin/jellyfin-web](https://github.com/jellyfin/jellyfin-web) source code
- [plexinc/tmdb-example-provider](https://github.com/plexinc/tmdb-example-provider)
