"""CineVault's own status for each row of the feature master list.

Edit STATUS here, then run `python3 docs/research/cinevault_status.py` to
write it into feature-master-list.md, .csv and .html.

Each entry: (status, what CineVault has, what's left to call it done).
Status: D done · T built, not yet tested on the server · P partial ·
N not started · X not planned.

A row that is Done with nothing in "to finish" moves out of its section's
table into the Completed table at the bottom of the .md (and the Completed
group of the .html), so the tables above list only work still to do. Give
it something to finish again and it moves back.
"""

import csv
import io
import json
import re
from pathlib import Path

UPDATED = "8 Dec 2026"

LABEL = {"D": "Done", "T": "Untested", "P": "Partial", "N": "Not started", "X": "Not planned"}

STATUS = {
    # Library & media types
    "LIB-01": ("D", "Movies and TV with seasons and episodes, matched to TMDb.", ""),
    "LIB-02": ("D", "Albums matched to MusicBrainz, covers, album joining; artist pages, a Songs view (sort, search, Play, Shuffle all), playlists, Play next / Add to queue and a queue panel, shuffle and repeat, near-gapless playback and crossfade, song plays counted (8 Dec; on .60 and tried 8 Dec). Spec: docs/specs/music.md.", ""),
    "LIB-03": ("D", "Pictures (4 Dec, tried on .60): read from the files alone (EXIF date, camera, GPS with the nearest town from a built-in GeoNames copy), sorted and grouped by date, place, type, folder or name, a full-screen viewer, collections as albums, pHash, duplicates. Phase 2 (8 Dec, on .60 and tried 8 Dec): editing date, place and rotation by hand (one or many, kept through rescans), slideshows with playlist music, a map (off until turned on; OpenStreetMap or your own tiles), RAW previews, RAW+JPEG and Live Photo pairs as one picture, phone videos. Spec: docs/specs/pictures.md.", "Try RAW files and phone videos on .60 when there are some. Faces and camera upload are scaffolded (APP-14, later)."),
    "LIB-04": ("D", "Personal videos (4 Dec, tried on .60): a library kind named from its files, never looked up online, kept off Home's spotlight and Recently added and out of the cache. Adult clips (never looked up) and Adult movies (TMDb with adult titles) too, always 18+, hidden until given access and never shown to children. Home videos (8 Dec, on .60 and tried 8 Dec): recorded-on dates from the video's own tags or its file name, sort by Date recorded, camera file names named by their date, a description and the nearest town from the file, Edit date and place… (one or many, kept through rescans), folders as events (an Events tab, event pages with Play all), On this day, Recently recorded and Events rows; per-library switches for events and dates. Spec: docs/specs/home-videos.md.", ""),
    "LIB-05": ("D", "Matched to MusicBrainz recordings, MTV-style credits for subscribers; albums and years checked on .60 (4 Dec).", ""),
    "LIB-06": ("D", "EPUB, MOBI, AZW3 and FB2 reader, PDFs in the browser; comics as CBZ, and CBR, CB7 and CBT with libarchive-tools (CBZ and CBR reading tried on .60, 8 Dec; CB7 and CBT not tried). Comics: publisher, cover and description from Comic Vine and ComicInfo.xml, issue numbers, and each issue's release date (tried on .60, 9 Dec): its file's ComicInfo.xml date, else Comic Vine's on-sale day or cover month.", ""),
    "LIB-07": ("T", "Audiobooks with chapters, resume and speed; Open Library, Google Books, Audible. Series pages (books in order, Continue the series, missing numbers), a Series tab (per-library switch), author pages, Up next in the series when an audiobook ends (starts by itself after a 10-second countdown), Continue the series and More by authors you read rows, editions on cards and title pages (9 Dec, tried on .60; spec docs/specs/book-series.md).", "Check the redrawn missing-book card and the Up next countdown on .60. Later: books in a series you don't have, from Audible or Open Library."),
    "LIB-08": ("N", "", "Podcast feeds: subscribe by RSS, download new episodes."),
    "LIB-09": ("N", "", "Internet radio stations by stream URL."),
    "LIB-10": ("D", "Pictures libraries show HEIC/HEIF, TIFF and BMP in the browser: ffmpeg makes a full-size copy, turned upright, kept in the cache folder (4 Dec; HEIC checked on .60).", ""),
    "LIB-11": ("D", "Editions and versions per movie, from the Edition List (version 5, 2 Dec); the cache knows cuts. The title page shows a non-plain edition as a chip, Play Extended and the chosen edition's running time, and each edition fact's status from the cache (settled, confirmed, one source) in the Cache panel (1 Dec). Files filed by hand (3 Dec, tried on .60 4 Dec): Edit → Files sets each file's edition and the title it belongs to (another title, or one of its own), kept through scans; a \"Same film?\" offer merges two titles matched to the same film; every change can be undone.", "Pick the version per device (transcoding-devices spec). Merge and split for TV episodes and albums; a library-wide list of titles to merge."),
    "LIB-12": ("D", "Missing and upcoming episodes listed with each show.", "A switch to hide missing episodes."),
    "LIB-13": ("N", "", "Local extras folders (Trailers, Behind The Scenes, Deleted Scenes) and online trailers."),
    "LIB-14": ("N", "", "Split one-file albums by their CUE sheet."),
    # Metadata & organization
    "MET-01": ("T", "TMDb, TheTVDB, MusicBrainz, Open Library, Google Books, Audible, Comic Vine; the cache's combined record for subscribers.", "Test on .60; Fanart.tv artwork for free servers; settle licences for a paid product."),
    "MET-02": ("P", "IDs read from Kodi .nfo files for matching.", "Read titles, plots, artwork and other fields from .nfo as well."),
    "MET-03": ("P", "The CineVault Cache acts as one combined provider for subscribers.", "A way to add other providers (plugins)."),
    "MET-04": ("N", "", "AniDB or AniList for anime, with absolute episode numbers."),
    "MET-05": ("P", "Collections, phase 1 (30 Nov): server-wide collections across libraries, made by hand or from TMDb's (with the films you don't have as Not in library), release, name and date-added orders plus custom orders with sections, each person's chosen order, the Collections page and each collection's page; Add to collection on a title's menu; Remove from collection on each item, and the automatic TMDb collections switch in Settings (1 Dec).", "Phase 2: one card or members in library grids, Part of with previous and next on title pages, Play and Up Next in collection order. Phase 3: seasons and episodes as entries, pinned editions, placeholders from a TMDb search."),
    "MET-06": ("D", "Edit details, lock fields or titles, choose, upload or link art, Fix Match; an age rating set by hand (29 Nov), or for everything a library page shows (30 Nov). Age ratings for books, comics and music from files, Google Books, Open Library, the cache and a library fallback (30 Nov).", "Tags (none yet)."),
    "MET-07": ("N", "", "Select many titles (the new filters help) and edit or lock them together."),
    "MET-08": ("D", "Art by URL, upload or choice from the sources.", ""),
    "MET-09": ("N", "", "A setting to show original-language titles."),
    "MET-10": ("N", "", "A metadata language per library; ask TMDb in that language."),
    "MET-11": ("T", "TMDb episode groups and TheTVDB orders per show.", "Test on .60."),
    "MET-12": ("P", "A one-season show lists its episodes without a season picker.", "Check it reads as flat everywhere (home rows, Continue)."),
    "MET-13": ("D", "Shows only exist when a scan finds their files.", ""),
    "MET-14": ("N", "", "Ignore files and folders (.cvignore or .plexignore, plus patterns per library)."),
    "MET-15": ("P", "Pictures libraries group by Folder (4 Dec).", "Browse other kinds of library by their folders."),
    "MET-16": ("P", "Picard's MusicBrainz IDs, original-year tags, disc folders, album joining. Songs and music videos identified by their sound with fpcalc and AcoustID, tagged or not (30 Nov; on .60, 1,043 of 1,054 files matched).", "Artist and album-artist handling; using a song's recording to fix an album's match."),
    "MET-17": ("N", "", "Move and rename new downloads into the library (or leave this to Sonarr and Radarr)."),
    "MET-18": ("N", "", "A search box across all libraries, with an Include in search switch per library (as Show on Home; personal and adult libraries off by default)."),
    "MET-19": ("N", "", "Search inside a library, alongside the new filters."),
    "MET-20": ("P", "Filter a library by genre, age rating (\"Not rated\" too), years, artist or author, and series (30 Nov).", "Tags, and search by genre across libraries."),
    "MET-21": ("N", "", "Filter by audio language (track languages are read already)."),
    "MET-22": ("D", "Library pages load more as you scroll, with an A–Z bar.", ""),
    # Playback & streaming
    "PLY-01": ("D", "Direct play, or conversion to HLS throttled 3 minutes ahead.", ""),
    "PLY-02": ("P", "NVIDIA (NVENC).", "Intel QSV and VA-API; a transcoding section in Settings."),
    "PLY-03": ("N", "", "AMD through VA-API (Linux) and AMF."),
    "PLY-04": ("N", "", "Tone-map HDR to SDR when converting for SDR screens."),
    "PLY-05": ("P", "AV1 plays directly where the browser supports it.", "Convert AV1 for browsers that can't play it; test."),
    "PLY-06": ("N", "", "Convert to HEVC where the device plays it (transcoding-devices spec)."),
    "PLY-07": ("N", "", "Make smaller copies ahead of time."),
    "PLY-08": ("N", "", "Test each GPU encoder at startup and show the result in Settings → Playback."),
    "PLY-09": ("N", "", "Comes with remote access (REM-01)."),
    "PLY-10": ("N", "", "Comes with remote access (REM-01)."),
    "PLY-11": ("N", "", "Comes with cinema mode (PLY-18)."),
    "PLY-12": ("N", "", "Start the next episode's stream before this one ends."),
    "PLY-13": ("D", "Files label Atmos, DTS:X, DTS-HD MA and TrueHD correctly.", ""),
    "PLY-14": ("N", "", "A stats overlay in the player: direct or converted, bitrate, codecs, buffer."),
    "PLY-15": ("D", "Speed for audiobooks, and in the video player for every browser (0.5× to 2×, < and >), remembered per profile in each browser (6 Dec).", ""),
    "PLY-16": ("N", "A Find intros, recaps and credits switch (and Find commercials) in Settings → Analysis, per server and per library, not built yet.", "Detect intros and credits (audio fingerprints or chapters) and offer Skip."),
    "PLY-17": ("N", "Seek-bar previews and Chapter pictures switches in Settings → Analysis, per server and per library, not built yet.", "Seek-bar preview images (trickplay)."),
    "PLY-18": ("N", "", "Trailers and pre-roll before a movie."),
    "PLY-19": ("N", "", "Ask after several episodes in a row."),
    "PLY-20": ("D", "The next episode plays when one ends.", "A countdown with Cancel."),
    "PLY-21": ("N", "", "Chromecast from the web app."),
    "PLY-22": ("N", "", "A DLNA server."),
    "PLY-23": ("N", "", "Watch together, synced (needs accounts first)."),
    "PLY-24": ("N", "An Even out loudness switch in Settings → Analysis, per server and per library, not built yet.", "ReplayGain or loudness levelling for music."),
    # Subtitles & tracks
    "SUB-01": ("D", "Subtitles in the player (4 Dec): tracks inside the file and in files beside it (.srt, .ass, .ssa, .vtt, named after the video or in a Subs folder), text ones shown as WebVTT for direct play and converted streams, picture ones (PGS, DVD) burned into a converted stream from where you were. The browser remembers the language. Text tracks are also listed under the video's ⋮ → Captions. Tried on .60 (6 Dec).", "Try a Blu-ray PGS track on .60 (drawn in, GPU encode); .sup and .idx/.sub files beside a video; ASS styling."),
    "SUB-02": ("T", "Subtitle downloads for CineVault Cache subscribers (6 Dec): OpenSubtitles through the cache, Settings → Subtitles, languages per library, a background job for missing languages with retries, Find subtitles… in the player with scores and reasons, Remove.", "Test on .60 with a real OpenSubtitles account; a title-page Find subtitles…; upgrading a weak match when an exact one turns up."),
    "SUB-03": ("T", "Downloaded subtitles are synced to the audio in the background (6 Dec): speech found with FFmpeg, offsets up to 90 s and 23.976/24/25 fps mix-ups tried, left alone unless clearly better.", "Test on .60 with real films; a Sync button for subtitles beside the video that weren't downloaded."),
    "SUB-04": ("D", "Timing in the Subtitles panel, half a second at a time (4 Dec).", "Remember it per file."),
    "SUB-05": ("N", "", "Remember subtitle and audio choices per show (needs accounts)."),
    "SUB-06": ("D", "Size, colour (white, yellow) and background (outline, see-through box, black box), remembered by the browser (4 Dec).", "Per person, on the server, once SUB-05 stores choices."),
    "SUB-07": ("D", "Tracks named from their language, flags and title: \"English · SDH\", \"French · Forced\", \"English · Commentary with …\" (4 Dec).", "The same for audio tracks, when audio can be chosen."),
    "SUB-08": ("N", "", "Mute words using the subtitles."),
    # Music
    "MUS-01": ("N", "", "Instant mix and artist radio from genres and MusicBrainz tags."),
    "MUS-02": ("N", "", "Rule-based playlists."),
    "MUS-03": ("D", "Playlists (8 Dec; on .60 and tried): a person's own, shared with everyone or picked people (others Add or Make a copy), or server-wide by an admin (others may Hide); add from a song, album, artist or the queue; drag to reorder; only songs the person may play are shown.", ""),
    "MUS-04": ("D", "Import M3U and M3U8 (8 Dec; on .60 and tried): matched by file path, then file name, then #EXTINF artist and title; what didn't match is listed.", "Export a playlist as M3U."),
    "MUS-05": ("P", "Near-gapless (8 Dec; on .60 and tried): the next song loads 30 seconds ahead in a second player and starts the moment this one ends; optional crossfade, 1–12 s.", "True sample-exact gapless (decoding or re-packaging on the server), if near-gapless isn't enough."),
    "MUS-06": ("N", "", "Lyrics from .lrc files and tags, shown in sync."),
    "MUS-07": ("N", "", "Sound-alike recommendations (audio analysis)."),
    "MUS-08": ("N", "", "A visualizer in the music player."),
    "MUS-09": ("X", "", "Comes with mobile apps (APP-03)."),
    "MUS-10": ("N", "", "A music-only app or view."),
    # Accounts & security
    "USR-01": ("D", "Phase 1 (29 Nov, tested on .60): owner with a setup code, household members, admins, email and password sign-in per device, every API call checked; Settings → Users and My account. Phase 2 (29 Nov): libraries Hidden/View/Edit per person, age limits per region, Allow unrated items, ratings set by hand. Phase 3 (29 Nov): children (no sign-in, a grown-up's PIN to leave) and guests (own devices, hidden from the household, only what's shared, an optional last day). Phase 4 (29 Nov): each person's own progress, Continue and Home layout; plays recorded per person. All four phases tested on .60 (30 Nov), with Require PIN to switch users per child.", "Remote access, linked servers and play reports are their own rows (REM-01, spec §5, §7). Spec: docs/specs/accounts-and-sharing.md."),
    "USR-02": ("D", "Who's watching? on every device, a PIN for each profile, Switch profile in the side bar (29 Nov). Back to Who's watching after a chosen idle time, and optionally in every new tab (1 Dec).", "Avatars (USR-14)."),
    "USR-03": ("N", "", "User groups."),
    "USR-04": ("N", "", "OIDC sign-in."),
    "USR-05": ("N", "", "LDAP."),
    "USR-06": ("N", "", "Two-factor sign-in, at least from outside the home network (remote access spec, later)."),
    "USR-07": ("N", "", "Sign in on a TV with a code or QR."),
    "USR-08": ("P", "Guest accounts made in Settings → Users, with an optional last day (29 Nov).", "Invitation links people use to make their own account; invitations for linked servers (accounts-and-sharing spec §5)."),
    "USR-09": ("N", "", "Interface languages (the app is English only)."),
    "USR-10": ("D", "No account needed; the cache is optional and can be turned off.", ""),
    "USR-11": ("D", "No telemetry; the cache never logs who asked for what (spec §9).", ""),
    # Home screen & personal tracking
    "HOM-01": ("D", "Spotlight, Continue across every kind of title, Recently added, a row per library; the server picks each row, so Home reads only what it shows (29 Nov).", "A Next Up row (HOM-03)."),
    "HOM-02": ("D", "Remove from Continue on a title's menu; the place is kept and playing again brings it back (6 Dec).", ""),
    "HOM-03": ("N", "", "Continue already includes the next episode; decide when Next Up is built."),
    "HOM-04": ("N", "", "Comes with collections and playlists."),
    "HOM-05": ("D", "Customize Home: each row on or off, in any order (29 Nov); each person has their own layout, the server's is the default (30 Nov, accounts phase 4). Show on Home per library: whether its titles appear in Spotlight and Recently added (4 Dec).", ""),
    "HOM-06": ("D", "Each person's watchlist: the menu, a Home row and a Watchlist page; a watched film leaves it, a show stays (6 Dec).", ""),
    "HOM-07": ("D", "A History page and each title's View play history: your own, or everyone's for admins (6 Dec).", ""),
    "HOM-08": ("N", "", "Your own star ratings."),
    "HOM-09": ("D", "Poster overlays: TMDb rating, IMDb, Rotten Tomatoes and more for subscribers, age ratings, quality, audio, edition (the usual cut is never shown, so \"Hide Theatrical\" is built in), year, running time, New. A designer per library with eight spots; spots sit in a grid so pills can't overlap, share the width fairly and never split words (4 Dec).", "A source-type overlay (Blu-ray, WEB, remux), from the earlier notes. Per-user layouts are USR-15."),
    "HOM-10": ("N", "", "Hide a title just for you."),
    "HOM-11": ("P", "Mark as watched or unwatched (titles and episodes), at 95% by itself, with a check on posters (6 Dec).", "Favourites; an Unwatched filter in libraries."),
    # Social & discovery
    "SOC-01": ("N", "", "Shareable lists."),
    "SOC-02": ("X", "", "Not planned."),
    "SOC-03": ("N", "", "Predicted enjoyment from your ratings."),
    "SOC-04": ("N", "", "Recommend a title to another user (needs accounts)."),
    "SOC-05": ("X", "", "Not planned."),
    "SOC-06": ("N", "", "Trakt sync (the cache already holds a Trakt key for ratings)."),
    "SOC-07": ("N", "", "Last.fm and ListenBrainz scrobbling."),
    # Remote access & sharing
    "REM-01": ("P", "Remote access (6–7 Dec, not yet on .60): \"Set it up for me\" with a free name (deSEC or Duck DNS) or your own domain; Let's Encrypt by DNS (no port 80; an own domain hands the check over with a CNAME); dynamic DNS; router port by UPnP or NAT-PMP; CGNAT and second routers explained; no relay or CineVault middleman. Advanced: upload, reverse proxy, self-signed, port 80. HTTPS only from outside; failed sign-ins slowed per address; Settings only from home; home subnets; signed-in devices. Spec: docs/specs/remote-access.md.", "Try it on .60 with home.cine-vault.tv; a remote quality limit (PLY-09, REM-08); linked servers checking each other (phase 3)."),
    "REM-02": ("X", "", "The owner's decision (6–7 Dec): no relay or CineVault-run server in the path. UPnP/NAT-PMP, dynamic DNS through deSEC or Duck DNS, a reverse proxy or a VPN such as Tailscale cover most homes; CGNAT is detected and explained."),
    "REM-03": ("N", "", "Find the server on the home network."),
    "REM-04": ("N", "", "Share libraries with other users (needs accounts)."),
    "REM-05": ("N", "", "Expiring share links for one file."),
    "REM-06": ("N", "", "Comes with the apps."),
    "REM-07": ("N", "", "Merge libraries from several servers."),
    "REM-08": ("N", "", "Bandwidth limits per user."),
    "REM-09": ("P", "The HTTPS port listens on IPv6 as well as IPv4, and IPv6 home ranges (::1, fc00::/7, fe80::/10) count as home (6 Dec).", "Tried over IPv6 from outside; AAAA records and IPv6 pinholes (remote access phase 3)."),
    # Offline & downloads
    "OFF-01": ("P", "The original file can be downloaded in the browser.", "Downloads in the apps."),
    "OFF-02": ("N", "", "Keep downloads up to date."),
    "OFF-03": ("N", "", "Download smaller converted copies."),
    "OFF-04": ("N", "", "Download a whole season or album."),
    "OFF-05": ("N", "", "Downloads in desktop apps."),
    # Live TV & DVR
    **{f"LTV-0{i}": ("N", "", "Live TV and DVR aren't on the plan yet.") for i in range(1, 10)},
    "LTV-07": ("D", "Channels (6 Dec; subscribers; tried on .60): rules over any libraries mixed, live (a 48-hour timetable, the same for everyone) or on demand, numbered on one server list, the Guide, MTV-style credits on music videos; personal, shared and server-wide; pinned to the side menu.", "Sharing channels between servers (with linked servers); other apps (M3U, XMLTV); logos; filters by collection, show, artist and unwatched."),
    "LTV-06": ("P", "Channel numbers on one server list; each person pins channels to the side menu (Channels, 6 Dec).", "Each person reordering their own Guide; channel groups."),
    # Apps & devices
    "APP-01": ("D", "The web app, with players for video, music, audiobooks, books and comics.", ""),
    "APP-02": ("N", "", "Desktop apps."),
    "APP-03": ("N", "", "iOS and Android apps."),
    "APP-04": ("N", "", "Android TV and Fire TV."),
    "APP-05": ("N", "", "Apple TV."),
    "APP-06": ("N", "", "Roku."),
    "APP-07": ("N", "", "Samsung and LG TVs."),
    "APP-08": ("N", "", "Hisense VIDAA."),
    "APP-09": ("N", "", "Xbox and PlayStation."),
    "APP-10": ("N", "", "CarPlay and Android Auto."),
    "APP-11": ("X", "", "Not planned."),
    "APP-12": ("X", "", "Not planned."),
    "APP-13": ("N", "", "A Kodi add-on."),
    "APP-14": ("N", "Scaffold (8 Dec): a Pictures library can name its Uploads folder (writable, inside the library).", "Comes with the mobile apps."),
    "APP-15": ("N", "", "Voice assistants."),
    "APP-16": ("N", "", "Remote-friendly navigation for a TV app."),
    # Server & admin
    "ADM-01": ("P", "Settings, background jobs with progress and Stop, version and database status. Signed-in devices for everyone with Sign out, in Settings → Remote access (6 Dec).", "Sessions, activity and logs pages; API keys for other apps."),
    "ADM-02": ("N", "", "Stop another user's stream (needs accounts)."),
    "ADM-03": ("N", "", "Send messages to screens."),
    "ADM-04": ("N", "", "Limit streams per user."),
    "ADM-05": ("N", "", "Default settings for new users."),
    "ADM-06": ("N", "", "Let non-admins refresh metadata (needs accounts)."),
    "ADM-07": ("P", "Not-found titles retried hourly per library; the cache update check runs on a schedule, and every 15 minutes while titles wait on research or the cache has published something new (2 Dec).", "A Scheduled tasks page: see, run and time each task."),
    "ADM-08": ("N", "", "Backup and restore of the database and settings."),
    "ADM-09": ("X", "PostgreSQL only (decision 0001).", "Not planned."),
    "ADM-10": ("N", "", "Plays recorded by source (household member, guest, linked server) with reports such as \"not watched by anyone since…\" (accounts-and-sharing spec §7)."),
    "ADM-11": ("N", "", "Custom branding."),
    "ADM-12": ("P", "Settings → General shows database status; a first-run setup page. Settings → Libraries shows each library's titles, files and space used as of its last scan, with a total that counts a file reached by two paths once (30 Nov). Libraries can have several folders, edited in a popup; a folder can't be in two libraries (30 Nov).", "Free space on each drive; a startup status screen."),
    "ADM-13": ("X", "", "Not planned: CineVault runs on a server."),
    "ADM-14": ("N", "", "A plugin system."),
    # Integrations
    "INT-01": ("N", "", "Webhooks for play, scan and new titles."),
    "INT-02": ("N", "", "Email and push notifications."),
    "INT-03": ("N", "", "Smart home triggers (from webhooks)."),
    "INT-04": ("P", "A JSON API, listed in the README.", "API keys and an OpenAPI description."),
}

NEW_NOTE = "Added 29 Nov 2026 from CineVault's own notes; not part of the 30 Sep research."
NEW_NOTE_8DEC = "Added 8 Dec 2026 at the owner's request; not part of the 30 Sep research."
NEW_NOTE_30 = "Added 30 Nov 2026 from CineVault's own work; not part of the 30 Sep research."

# Rows added after the 30 Sep research: (ID, feature, Plex, Emby, Jellyfin,
# votes, board, notes). Status words as in the research; "—" where it wasn't
# researched.
NEW_ROWS = [
    ("LIB-15", "Adult movie libraries matched to ThePornDB (TPDB, TMDb and OMDb IDs kept)", "—", "—", "—", None, "", NEW_NOTE),
    ("LIB-16", "Adult clip libraries: no lookups; genres, tags and collections by hand", "—", "—", "—", None, "", NEW_NOTE),
    ("MET-23", "Duplicate detection by perceptual hash (pHash) for video, acoustic fingerprint for audio", "—", "—", "—", None, "", NEW_NOTE),
    ("MET-24", "More title fields: studio, release country, tags, trailer URL, show status, OMDb ID", "—", "—", "—", None, "", NEW_NOTE),
    ("MET-25", "Awards for every kind of title (songs, albums, books), not just films", "—", "—", "—", None, "", NEW_NOTE),
    ("MET-26", "Comic key notes (first appearances, deaths)", "—", "—", "—", None, "", NEW_NOTE),
    ("MET-27", "Export NFO files", "—", "—", "—", None, "", NEW_NOTE),
    ("MET-28", "Per-library switch to turn metadata lookups off", "—", "—", "—", None, "", NEW_NOTE),
    ("MET-29", "Matching thresholds in Settings (automatic %, manual %, candidates shown)", "—", "—", "—", None, "", NEW_NOTE),
    ("MET-30", "Book printings and editions (1st, 2nd, illustrated)", "—", "—", "—", None, "", NEW_NOTE),
    ("PLY-25", "Preview clips (short previews of a video)", "—", "—", "—", None, "", NEW_NOTE),
    ("MUS-11", "Artist pages with artist art; Various Artists compilations", "—", "—", "—", None, "", NEW_NOTE),
    ("USR-12", "Password rules (length, complexity) and PIN length", "—", "—", "—", None, "", NEW_NOTE),
    ("USR-13", "Register the server to an owner account (for subscriptions)", "—", "—", "—", None, "", NEW_NOTE),
    ("USR-14", "Avatars: built-in ones or your own upload", "—", "—", "—", None, "", NEW_NOTE),
    ("USR-15", "Per-user poster overlay layout that overrides the library's", "—", "—", "—", None, "", NEW_NOTE),
    ("HOM-12", "Per-user library order in the side menu", "—", "—", "—", None, "", NEW_NOTE),
    ("REM-10", "Link servers: share with another server's owner, who passes it to their household under both servers' limits", "—", "—", "—", None, "", NEW_NOTE),
    ("ADM-15", "HTTPS with your own certificate and key (PEM)", "—", "—", "—", None, "", NEW_NOTE),
    ("HOM-13", "A Recommended tab in each library: rows like Continue, Recently released, Because you watched, Top in a genre", "Yes", "Yes", "—", None, "Plex's Recommended, Jellyfin's Suggestions.", NEW_NOTE_8DEC),
    ("ADM-16", "Tells you when a newer version is available", "Yes", "Yes", "—", None, "", NEW_NOTE_8DEC),
    ("MET-31", "Keep a title's progress, edits and edition when its files are moved or renamed", "—", "—", "—", None, "", NEW_NOTE_30),
]

STATUS.update({
    "LIB-15": ("P", "Adult movies, a library kind (4 Dec, tried on .60 with access for a member and a child): matched on TMDb with its adult titles (Fix match too); always 18+, hidden from everyone but admins until given access, never shown to a child; never looked up on or shared with the CineVault Cache.", "ThePornDB matching, keeping TPDB, TMDb and OMDb IDs, for films TMDb doesn't have."),
    "LIB-16": ("P", "Adult clips, a library kind (4 Dec, tried on .60): named from the files, never looked up online or sent to the cache, a still from the video as the card; always 18+, hidden until given access, never shown to a child. Collections work for grouping.", "Genres and tags set by hand (tags aren't built yet, MET-06)."),
    "MET-23": ("P", "Songs and music videos are identified by their sound (Chromaprint and AcoustID, migration 0030). Gather pHash (4 Dec; 350 files hashed on .60): nine frames of every video, with an optional Deep scan (a frame a second); pictures one hash. The Duplicates page (6 Dec, not yet on .60): same video at another quality, trimmed copies and different cuts (Deep scan), duplicate pictures, per library or all; Ignore, Merge or Delete, a failed delete merged and kept listed.", "Duplicate songs by recording; running Find duplicates automatically."),
    "MET-24": ("P", "IMDb ID kept. Subscribers get studios, countries, languages, network and show status from the cache.", "Store studio, country and status for free servers too (TMDb sends them); trailer URL and OMDb ID; tags you add yourself (MET-06)."),
    "MET-25": ("P", "Film awards from the cache for subscribers.", "Song, album and book awards (Wikidata is a free source)."),
    "MET-26": ("N", "", "Key notes per issue from Comic Vine's character and story-arc data."),
    "MET-27": ("N", "", "Write a Kodi .nfo beside each title, per library."),
    "MET-28": ("P", "\"Prefer what the files say\" per library. Personal videos, Adult clips and Pictures libraries are never looked up (4 Dec).", "A switch that stops lookups for any other library."),
    "MET-29": ("P", "Fixed: 80% for a close match held for review.", "Settings for the automatic and manual minimums and how many candidates Fix Match lists."),
    "MET-30": ("P", "The Edition List has book editions (Anniversary, Illustrated, Deluxe).", "Printings (1st, 2nd) as versions, not editions (decision 0003)."),
    "PLY-25": ("N", "", "Short preview clips, per library."),
    "MUS-11": ("P", "Artist pages (8 Dec; on .60 and tried): photo (artist.jpg/folder.jpg in the artist's folder, else Wikidata's image from Wikimedia Commons, else album covers), a Wikipedia bio, albums by kind (Albums, EPs & singles, Live, Compilations, Soundtracks & other) from MusicBrainz's release types, Appears on, Your most played, Play all and Shuffle. Various Artists releases skipped when choosing a music video's album.", "Fanart.tv artist art through the cache (needs the cache to carry artwork); an Artists view."),
    "USR-12": ("P", "Passwords of 12 characters or more; PINs of 4 to 8 digits; wrong PINs and sign-ins lock for a while; from outside the home, 20 failed sign-ins per address wait 30 minutes (6 Dec).", "Rules set in Settings (length, complexity), per the earlier notes."),
    "USR-13": ("P", "The owner's account is made with a one-time setup code from the server's log.", "Register the server with the owner's account; subscriptions later go through it."),
    "USR-14": ("P", "Each person has a coloured tile with their initial.", "Built-in avatars to pick from, or your own upload."),
    "USR-15": ("P", "Overlay layouts per library.", "A per-user layout that overrides the library's."),
    "HOM-12": ("N", "", "Each person orders the side menu's libraries (accounts are built, so this can be done)."),
    "REM-10": ("N", "", "Spec: docs/specs/accounts-and-sharing.md §5. The sharing owner sets libraries, a ceiling rating, whether unrated titles show (hidden by default), downloads and stream limits; the friend's server adds its household limits and the stricter wins, checked on the sharing server. A separate section, searched with the friend's own titles (theirs first); video streams straight from the sharing server; no re-sharing."),
    "ADM-15": ("T", "Settings → Remote access (6–7 Dec, sandbox-tested, not yet on .60): Let's Encrypt by DNS through deSEC or Duck DNS (default; an own domain hands the check over with a CNAME) or on port 80, renewed 30 days ahead; an uploaded certificate and key (PEM, checked to match); a reverse proxy; or self-signed (for an IP); HTTPS on 8443.", "Try it on .60 with home.cine-vault.tv; Cloudflare as a DNS service (phase 3)."),
    "HOM-13": ("D", "Each library opens on Recommended (8 Dec, on .60 and tried 8 Dec, all of it), with tabs Recommended | Library (Albums, Songs and Playlists for music) | Collections | Genres, remembered per library. Rows by kind: films get Continue watching, Recently released, Recently added, Top unwatched, Recently watched, Because you watched…, Starring…, Directed by… and three Top in a genre; TV, music, music videos (Recently/Most played, Artists you play), books, audiobooks, comics and pictures have their own. Recently released (TV: Recently aired) shows only full release dates inside the library's window, 30 days by default, on every library with dates. Music videos get genres from MusicBrainz in a background pass (also albums' release dates; hourly, retries after errors). Rows scroll sideways. An admin sets each library's default rows; anyone can keep their own. Spec: docs/specs/library-recommendations.md.", "Later: rows from collections, Because you listened."),
    "ADM-16": ("D", "Settings → General compares this build's commit with GitHub's main (8 Dec, on .60 and tried, Update available seen after a push): at most every 10 minutes with an ETag, on each page load, and Check now; what's new, the update command, a switch to stop checking. Admins see Update available under the version in the side menu. Never updates by itself.", "Later, tagged releases instead of every commit."),
    "MET-31": ("P", "Each file's fingerprint (its size plus a hash of its first and last 64 KiB) is stored; files of a deleted library kept for later get their details back by it, in any folder and under any name.", "Within a library: when a scan finds a new file whose fingerprint matches a missing one, move that file to its new path instead of adding it, keeping progress, edits, edition and analysis results. Matters now that a library can have several folders (30 Nov)."),
})

# What the earlier version's notes asked for, on the row it belongs to.
# "Earlier notes asked for less" marks where the row already goes further.
EARLIER = {
    "LIB-02": "Songs with length, artist, album, cover and record label; a Various Artists flag; bitrate and codec.",
    "LIB-04": "Home videos: title, description, file details; no lookups.",
    "LIB-06": "eBooks as audiobooks, with the file type instead of the audio codec. Comics: publisher, issue number, cover, release date, format.",
    "LIB-07": "Open Library only; author, series and number, content rating, awards, year, origin country, edition. Earlier notes asked for less: CineVault also uses Google Books and Audible.",
    "LIB-11": "Eight editions (Theatrical, TV, Special, Extended, Remastered, Director's Cut, Unrated, Anniversary), each with what's added, runtime and content rating, and a parent movie. Earlier notes asked for less: the Edition List has 45 entries across every kind of title.",
    "MET-01": "Movies: TMDb and OMDb (IMDb, Rotten Tomatoes, Metacritic). TV: TheTVDB and TMDb. Music and music videos: MusicBrainz. Books: Open Library. Comics: Comic Vine. Users can add their own API keys. Earlier notes asked for less on sources; OMDb for free servers is still to do.",
    "MET-02": "Import NFO and Export NFO switches per library.",
    "MET-05": "Collections and series membership with an order in the series.",
    "MET-18": "An \"Include in Search\" switch per library.",
    "HOM-05": "An \"Include in homepage\" switch per library. Customize Home's switch for each library's row does this.",
    "HOM-09": "Overlays per user (resolution and audio, edition, ratings, content rating, source type), spots in use greyed out, and \"Hide Theatrical\".",
    "PLY-02": "Transcoder type (Intel QSV, NVIDIA, CPU) and a maximum number of simultaneous conversions.",
    "PLY-09": "A server default quality: Original (direct play) and the usual steps below it; a per-user default too.",
    "PLY-16": "Intro, credits and recap detection switches per library; auto-skip for each in Settings.",
    "PLY-17": "A timeline images switch per library.",
    "PLY-20": "Auto-play per user for music, videos, music videos and audiobooks.",
    "PLY-24": "A Normalize audio switch per library with sound.",
    "USR-01": "A registered owner account, shared accounts and sub-accounts with child safeguards. Library permissions per user, local and remote: None (hidden), View or Edit.",
    "USR-02": "Fast user switching with a PIN (4 digits by default).",
    "REM-04": "Remote users get the same None/View/Edit permissions per library.",
    "ADM-01": "A Dashboard at the top of the side menu.",
}

CATS = {"LIB": "lib", "MET": "meta", "PLY": "play", "SUB": "subs", "MUS": "music", "USR": "users", "HOM": "home",
        "SOC": "social", "REM": "remote", "OFF": "offline", "LTV": "tv", "APP": "clients", "ADM": "admin", "INT": "ext"}
CODE = {"Yes": "Y", "Paid": "$", "Partial": "P", "Plugin": "U", "In progress": "W", "Planned": "L", "Requested": "R", "No": "N", "—": "-"}

HERE = Path(__file__).parent

SECTIONS = {"LIB": "Library & media types", "MET": "Metadata & organization", "PLY": "Playback & streaming",
            "SUB": "Subtitles & tracks", "MUS": "Music", "USR": "Accounts & security", "HOM": "Home screen & personal tracking",
            "SOC": "Social & discovery", "REM": "Remote access & sharing", "OFF": "Offline & downloads", "LTV": "Live TV & DVR",
            "APP": "Apps & devices", "ADM": "Server & admin", "INT": "Integrations"}
COMPLETED_HEAD = "## Completed"
COMPLETED_NOTE = ("Done, with nothing left to finish. A row moves here from its section's table when `cinevault_status.py` "
                  "marks it Done with nothing in To finish, and moves back if something is added. Earlier notes stay with "
                  "the row as a record.")
ROW = re.compile(r"\| ([A-Z]{3}-\d\d) \|")


def completed():
    """IDs done with nothing left to finish, in the list's order."""
    order = list(SECTIONS)
    done = [k for k, (st, _, todo) in STATUS.items() if st == "D" and not todo]
    return sorted(done, key=lambda k: (order.index(k[:3]), k))


def put_back(lines, row):
    """Insert a row into its section's table, in ID order."""
    id_ = ROW.match(row).group(1)
    same = [i for i, l in enumerate(lines) if (m := ROW.match(l)) and m.group(1)[:3] == id_[:3]]
    later = [i for i in same if ROW.match(lines[i]).group(1) > id_]
    if later:
        lines.insert(later[0], row)
    elif same:
        lines.insert(same[-1] + 1, row)
    else:  # every row of the section had moved out: start under its header
        h = lines.index(f"## {SECTIONS[id_[:3]]}")
        sep = next(i for i in range(h, len(lines)) if lines[i].startswith("|---"))
        lines.insert(sep + 1, row)


def summary():
    counts = {k: 0 for k in LABEL}
    for s, _, _ in STATUS.values():
        counts[s] += 1
    return counts


def cell(text):
    return text.replace("|", "\\|")


def gap(p, e, j):
    return not any(x in ("Yes", "Paid") for x in (p, e, j))


def todo_text(id_):
    todo = STATUS[id_][2]
    if id_ in EARLIER:
        todo = (todo + " " if todo else "") + "Earlier notes: " + EARLIER[id_]
    return todo


def update_md():
    p = HERE / "feature-master-list.md"
    lines = p.read_text().splitlines()
    # Rows in the Completed table go back to their sections first; the
    # table is rebuilt from STATUS at the end.
    if COMPLETED_HEAD in lines:
        a = lines.index(COMPLETED_HEAD)
        b = next(i for i in range(a + 1, len(lines)) if lines[i].startswith("## "))
        moved = [l for l in lines[a:b] if ROW.match(l)]
        del lines[a:b]
        for row in moved:
            put_back(lines, row)
    have = {m.group(1) for l in lines if (m := re.match(r"\| ([A-Z]{3}-\d\d) \|", l))}
    # New rows go after the last row of their section's table.
    for r in NEW_ROWS:
        if r[0] in have:
            continue
        pre = r[0][:3]
        last = max(i for i, l in enumerate(lines) if l.startswith(f"| {pre}-"))
        id_, feat, pl, em, jf, votes, board, note = r
        v = f"{votes:,} ({board})" if votes else "—"
        lines.insert(last + 1, f"| {id_} | {feat} | {pl} | {em} | {jf} | {v} | {note} |")
    out = []
    for line in lines:
        if line.startswith("| ID |") and "CineVault" not in line:
            line = line.rstrip() + " CineVault | What CineVault has | To finish |"
        if line.startswith("|---") and out and out[-1].startswith("| ID |") and line.count("|") < out[-1].count("|"):
            line = line.rstrip() + "---|---|---|"
        m = re.match(r"\| ([A-Z]{3}-\d\d) \|", line)
        if m and m.group(1) in STATUS:
            cells = [c.strip() for c in re.split(r"(?<!\\)\|", line.strip()[1:-1])][:7]  # ID..Notes
            st, has, _ = STATUS[m.group(1)]
            cells += [f"**{LABEL[st]}**", cell(has) or "—", cell(todo_text(m.group(1))) or "—"]
            line = "| " + " | ".join(cells) + " |"
        out.append(line)
    done = completed()
    head = next(i for i, l in enumerate(out) if l.startswith("| ID |"))
    table_head = out[head:head + 2]
    rows_done = {ROW.match(l).group(1): l for l in out if ROW.match(l) and ROW.match(l).group(1) in done}
    out = [l for l in out if not (ROW.match(l) and ROW.match(l).group(1) in done)]
    if done:
        at = out.index("## Lessons, not features")
        out[at:at] = [COMPLETED_HEAD, "", COMPLETED_NOTE, "", *table_head, *(rows_done[k] for k in done), ""]
    s = "\n".join(out) + "\n"
    new = {r[0] for r in NEW_ROWS}
    rows = [[c.strip() for c in re.split(r"(?<!\\)\|", l.strip()[1:-1])] for l in out if re.match(r"\| [A-Z]{3}-\d\d \|", l)]
    rows = [r for r in rows if r[0] not in new]
    allthree = sum(1 for r in rows if all(x in ("Yes", "Paid") for x in r[2:5]))
    gaps = sum(1 for r in rows if gap(*r[2:5]))
    s = re.sub(r"\*\*Totals:\*\* \d+ features( \+ \d+ added)? · \d+ offered by all three · \d+ gaps",
               f"**Totals:** {len(rows)} features + {len(new)} added · {allthree} offered by all three · {gaps} gaps", s)
    if "come from CineVault's own notes" not in s:
        s = s.replace("One row per feature, each with an ID for planning.",
                      f"One row per feature, each with an ID for planning. The {len(new)} rows marked \"Added 29 Nov 2026\" come from CineVault's own notes: "
                      "they weren't part of that research, so their Plex, Emby and Jellyfin columns are blank and they're never marked as gaps.", 1)
    s = re.sub(r'The \d+ rows marked "Added[^"]*" come from CineVault\'s own notes',
               f'The {len(new)} rows marked "Added" (29 or 30 Nov 2026) come from CineVault\'s own notes', s)
    c = summary()
    block = (
        f"**CineVault ({UPDATED}):** {c['D']} done · {c['T']} built, not yet tested on the server · {c['P']} partial · "
        f"{c['N']} not started · {c['X']} not planned. The {len(completed())} done with nothing left to finish are in **Completed** at the bottom. The last three columns track CineVault: what it has and what's left. "
        "\"Earlier notes\" in To finish is what the previous version's notes asked for; \"asked for less\" means CineVault already goes further. "
        "To change any of it, edit `cinevault_status.py` and run `python3 docs/research/cinevault_status.py`, which updates this file, the CSV and the HTML.\n\n"
        "**CineVault status key:** Done · Untested (built, not yet tried on the server) · Partial · Not started · Not planned."
    )
    s = re.sub(r"\*\*CineVault \(.*?\n\n\*\*CineVault status key:\*\*[^\n]*", lambda _: block, s, flags=re.S)
    p.write_text(s)


def update_csv():
    p = HERE / "feature-master-list.csv"
    rows = list(csv.reader(io.StringIO(p.read_text())))
    head = rows[0]
    keep = head.index("CineVault") if "CineVault" in head else len(head)
    body = [r[:keep] for r in rows[1:]]
    have = {r[0] for r in body}
    cats = {r[0][:3]: r[1] for r in body}
    for id_, feat, pl, em, jf, votes, board, note in NEW_ROWS:
        if id_ in have:
            continue
        last = max(i for i, r in enumerate(body) if r[0].startswith(id_[:3]))
        body.insert(last + 1, [id_, cats[id_[:3]], feat, pl, em, jf, str(votes or ""), board, "", note])
    out = [head[:keep] + ["CineVault", "CineVault has", "To finish", "Earlier notes"]]
    for r in body:
        st, has, todo = STATUS[r[0]]
        out.append(r + [LABEL[st], has, todo, EARLIER.get(r[0], "")])
    buf = io.StringIO()
    csv.writer(buf, lineterminator="\n").writerows(out)
    p.write_text(buf.getvalue())


def update_html():
    p = HERE / "feature-master-list.html"
    s = p.read_text()
    # New rows go after the last of their category, so the page numbers them
    # with the IDs above.
    for id_, feat, pl, em, jf, votes, board, note in NEW_ROWS:
        if json.dumps(feat, ensure_ascii=False) in s:
            continue
        cat = CATS[id_[:3]]
        lines = s.split("\n")
        last = max(i for i, l in enumerate(lines) if l.startswith(f'["{cat}",'))
        item = [cat, feat, CODE[pl], CODE[em], CODE[jf], votes, board, note]
        lines.insert(last + 1, json.dumps(item, ensure_ascii=False) + ",")
        s = "\n".join(lines)
    cv = {k: list(v) + [EARLIER.get(k, "")] for k, v in STATUS.items()}
    data = "const CV=" + json.dumps(cv, ensure_ascii=False) + ";"
    labels = "const CVL=" + json.dumps(LABEL) + ";\nconst CVDONE=" + json.dumps(completed()) + ";"
    if "const CV=" in s:
        s = re.sub(r"const CV=.*?;\nconst CVL=.*?;(?:\nconst CVDONE=\[[^\]]*\];)?", lambda _: data + "\n" + labels, s, flags=re.S)
    else:
        s = s.replace("const HAS=", data + "\n" + labels + "\nconst HAS=", 1)
        s = s.replace("<th>Top vote count</th></tr>", "<th>Top vote count</th><th>CineVault</th></tr>", 1)
        s = s.replace(
            """<td class="dem">${r.v!=null?`<b>${r.v.toLocaleString()}</b><span>${esc(r.b)}</span>`:'<span>—</span>'}</td></tr>`}""",
            """<td class="dem">${r.v!=null?`<b>${r.v.toLocaleString()}</b><span>${esc(r.b)}</span>`:'<span>—</span>'}</td>${cvHTML(r)}</tr>`}
function cvHTML(r){const c=CV[r.id];if(!c)return'<td class="cv">—</td>';const[st,has,todo,old]=c;return`<td class="cv"><span class="pill cv-${st}">${CVL[st]}</span>${has?`<span class="note">${esc(has)}</span>`:""}${todo?`<span class="note"><b>To finish:</b> ${esc(todo)}</span>`:""}${old?`<span class="note"><b>Earlier notes:</b> ${esc(old)}</span>`:""}</td>`}""",
            1,
        )
        s = s.replace('colspan="6"', 'colspan="7"')
        s = s.replace("gap:!HAS(p)&&!HAS(e)&&!HAS(j),", "gap:!HAS(p)&&!HAS(e)&&!HAS(j)&&!/^Added \\d/.test(n||\"\"),", 1)
        s = s.replace(
            "</style>",
            ".cv{min-width:16em;max-width:24em}.cv .note{display:block;margin-top:.3em}"
            ".cv-D{background:#1f6f43;color:#fff}.cv-T{background:#2b5c8a;color:#fff}.cv-P{background:#8a6a1f;color:#fff}"
            ".cv-N{background:#555;color:#fff}.cv-X{background:transparent;border:1px solid #888}\n</style>",
            1,
        )
    # Done rows with nothing to finish are grouped as Completed, after the
    # categories.
    old_group = """let h="";Object.keys(CATS).forEach(k=>{const g=list.filter(r=>r.c===k);"""
    if old_group in s:
        s = s.replace(old_group, """let h="";Object.keys(CATS).forEach(k=>{const g=list.filter(r=>r.c===k&&!CVDONE.includes(r.id));""", 1)
        s = s.replace("""+g.map(rowHTML).join("")});\n  $("rows").innerHTML=h;""",
                      """+g.map(rowHTML).join("")});\n  const d=list.filter(r=>CVDONE.includes(r.id));if(d.length)h+=`<tr class="cat"><td colspan="7">Completed<small>${d.length}</small></td></tr>`+d.map(rowHTML).join("");\n  $("rows").innerHTML=h;""", 1)
    # Pages written before rows were added on 30 Nov only skipped 29 Nov's.
    s = s.replace("&&!/^Added 29 Nov/.test(", "&&!/^Added \\d/.test(", 1)
    p.write_text(s)


if __name__ == "__main__":
    ids = set(re.findall(r"^\| ([A-Z]{3}-\d\d) \|", (HERE / "feature-master-list.md").read_text(), flags=re.M))
    ids |= {r[0] for r in NEW_ROWS}
    missing, extra = ids - STATUS.keys(), STATUS.keys() - ids
    assert not missing and not extra, (sorted(missing), sorted(extra))
    assert not EARLIER.keys() - ids, sorted(EARLIER.keys() - ids)
    update_md()
    update_csv()
    update_html()
    print(summary())
