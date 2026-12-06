# Feature spec: Subtitle downloads (CineVault Cache)

Draft 1, 6 Dec 2026. Decisions complete. All four stages built (6 Dec; CineVault `pkg/cacheapi` at `0b1d273`, cache `ba7e1e1`); not yet tried with a real OpenSubtitles account.

Finds and downloads subtitles a title is missing, like Bazarr inside CineVault, for servers with a CineVault Cache subscription. The cache does the searching and downloading, so one download serves every subscriber who needs the same file.

## Decisions log

| # | Decision | Date |
|---|---|---|
| 1 | **Through the cache.** The cache holds the OpenSubtitles account and key and downloads for subscribers; each downloaded subtitle is kept and served again without using quota. Servers never talk to OpenSubtitles. | 6 Dec 2026 |
| 2 | **Subscribers only.** Free servers see Settings → Subtitles with a note that it's part of the subscription; nothing can be turned on. | 6 Dec 2026 |
| 3 | **Automatic and by hand.** A background job looks for missing languages in new titles; **Find subtitles…** in the player and on the title page lists results to pick from. | 6 Dec 2026 |
| 4 | **Languages per server, and per library.** Settings → Subtitles sets the server's list; a library's Settings… can use its own. | 6 Dec 2026 |
| 5 | **Sync built in.** Downloaded subtitles are lined up with the audio by CineVault itself (no extra program to install), as ffsubsync does. | 6 Dec 2026 |
| 6 | **Where files go.** Next to the video when that folder can be written (`Alien (1979).en.srt`), else in CineVault's own data folder; either way the player lists them. Test server .60 mounts its media read-only, so it keeps them in the data folder. | 6 Dec 2026 |
| 7 | **The file's name stays on the server.** The cache gets IDs, season and episode, wanted languages and the file's OpenSubtitles fingerprint (hash and size); the server scores results against its own file name. | 6 Dec 2026 |

## 1. Goal

A film or episode with no subtitles in the languages the household reads gets them without anyone going looking, and when the automatic pick is wrong, choosing another takes two clicks.

## 2. Settings → Subtitles

- **Languages:** an ordered list (English, Spanish…). Per library: "Use the server's languages" or its own list (an anime library: English and Japanese).
- **Look for missing subtitles automatically:** on or off.
- **Also want SDH (for the deaf and hard of hearing):** prefer, avoid, or either.
- **Forced subtitles (foreign dialogue only):** also download them when the film has them, yes or no.
- **Sync downloaded subtitles to the audio:** on or off.
- **Status:** the cache's provider (OpenSubtitles), and how many were downloaded today.
- Free servers see the section greyed out with "Subtitle downloads come with a CineVault Cache subscription."

## 3. What counts as missing

A file is missing a language when none of its subtitles is in it: not inside the file, not in a file beside it, not downloaded. Forced-only tracks don't count unless forced subtitles are wanted. Personal videos, adult clips, adult movies and pictures are never searched (they never go to the cache).

## 4. Automatic search

- A background job, after ingestion and after matching (like Gather pHash), at low priority.
- Each file is searched once for its missing languages. A language not found is tried again after 1 day, 3 days, 7 days, then weekly for 8 weeks, then stops ("Not found; search by hand").
- The best result is downloaded if it scores at least the threshold (§5). A better one found later (an exact file match after a same-film one) replaces it.
- Never more than the cache allows; a quota reply pauses the job until the time the cache gives.

## 5. Scoring (on the server)

| Points | When |
|---|---|
| 100 | The file's fingerprint matches (made for this exact file) |
| 40 | Same release group as the file name |
| 20 | Same source (Blu-ray, WEB-DL, HDTV…) |
| 10 | Same resolution |
| 15 | Frame rate matches |
| 10 | From a trusted uploader |
| −30 | Machine or AI translated |
| ±15 | SDH as preferred / not |
| tie | More downloads first |

Automatic downloads need 60 or more; Find subtitles… shows every result with its score and why ("Made for this exact file", "Same film, different release").

## 6. Find subtitles… (by hand)

In the player's Subtitles panel (built); the title page's ⋯ menu later. Lists results for the chosen language: name, score and reasons, SDH, downloads, uploaded date. Picking one downloads it, syncs it if sync is on, and it's chosen in the player at once. Downloaded subtitles can be removed from the same place.

## 7. Sync

Lines a subtitle up with the audio: FFmpeg reads the audio, CineVault finds where speech is (10 ms steps), and slides the subtitle's timing to where it best fits speech, trying the usual frame-rate mix-ups (23.976 ↔ 25 ↔ 24) too. If the best fit isn't clearly better (4 points of coverage), it's left alone. Syncing reads the whole film's audio, so it runs in the background after the download; the subtitle can be used meanwhile. Subtitles made for the exact file (fingerprint match) aren't synced. The result says by how much it moved ("Moved 1.2 s later"). Subtitles inside the file are never changed.

## 8. The cache

- `POST /v1/subtitles/search` (token): `key` (movie, or the show for an episode), `season`, `episode`, `imdb_id` when known, `languages` (ISO 639-2, up to 10), and the file's `hash` and `size`. Returns results: `id`, `language`, `release`, `hash_match`, `fps`, `sdh`, `forced`, `machine_translated`, `ai_translated`, `trusted`, `downloads`, `uploaded`, `format`.
- `POST /v1/subtitles/download` (token): `id`. Returns the subtitle as UTF-8 text with its `format`. Served from the cache's store when it has it (no quota used).
- **Quota:** 429 `quota_exceeded` with `Retry-After` when the cache's OpenSubtitles allowance is used up; `subtitles_unavailable` (503) when the cache has no provider set up.
- **Keys:** the OpenSubtitles API key and login are entered in the cache's review UI only, stored like the other provider keys.
- **Search results** are kept for a day per title, season, episode and language; downloaded files indefinitely (removed if the provider withdraws them).

## 9. Privacy

- Search requests carry IDs, season/episode, languages, and the file's fingerprint and size. **Never file names, paths or anything else about the library.** The fingerprint identifies a release, not a person.
- Like lookups, the cache doesn't log which subscriber asked for what, and keeps nothing about the asker with stored subtitles.
- OpenSubtitles sees only the cache.

## 10. Stages

1. This spec, the contract in `pkg/cacheapi` (types, golden files, client), the cache moved to it.
2. Cache: OpenSubtitles client, store, the two endpoints, keys in the review UI.
3. Server: Settings → Subtitles, per-library languages, the background job, Find subtitles…, storage.
4. Sync.

## 11. Licensing (before launch)

OpenSubtitles' API is free for personal use and sells **pro packages** for media platforms; free accounts allow a handful of downloads a day and VIP about 1,000. A paid service downloading for subscribers needs a pro package, and keeping and serving downloaded subtitles again must be cleared with OpenSubtitles (their help pages don't cover it). Subtitles themselves may be copyrighted translations; the cache serves only what its provider agreement allows.
