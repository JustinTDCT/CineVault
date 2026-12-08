# Home videos: recorded dates, events and better names (LIB-04)

Draft 1, 8 Dec 2026. Decisions complete (owner, 8 Dec); built 8 Dec (migration 0055), not on .60 yet. Tried in the sandbox with ffmpeg-made files carrying phone-style tags, not real phone or camera videos. A `creation_time` written in UTC (most cameras, and phones other than Apple's own date tag) shows in UTC, as in Pictures.

Personal videos (4 Dec) are a film library underneath, named from their files and never looked up online. This adds what a home video library needs: when each video was recorded, folders as events, readable names for camera files, a description and a place. Adult clips get the dates and events too, not places.

## Decisions (owner, 8 Dec)

1. **Recorded-on date.** From the file's own tags (the phone's or camera's date: `com.apple.quicktime.creationdate`, else `creation_time` or `date`), else a date in the file name (`VID_20190704_143200`, `PXL_20190704_…`, `2019-07-04 Beach.mp4`, `20190704.mov`), else none. The file's modified time is never used (copying to the share changes it). Shown on cards and the title page; the library can sort by **Date recorded**.
2. **Fix the date by hand**, and the place, one video or many at once (a title's Edit date and place…, or Select on an event's page). Kept in CineVault, never written into files, kept through rescans; Reset goes back to the file's.
3. **Folders as events.** Each folder holding videos is an event ("2019 Beach Trip"), named after the folder with its parent folder as a caption. The **Events** tab lists them, newest first, with how many videos and their dates; an event's page has Play all (one after another) and Select. Nothing is grouped by date on its own. Videos loose in the library's top folder aren't an event. **A per-library switch** turns events off (Settings… → "Show folders as events").
4. **Camera-named files** (`IMG_1234`, `VID_…`, `PXL_…`, `MVI_…`, `GOPR…`, `GX01…`, `DJI_…`, `DSC…`, `MOV_…`, `Screen Recording…` and bare dates) are named by when they were recorded, "4 Jul 2019, 2:32 pm" (a day, month or year alone when that's all that's known), and follow the date when it's fixed by hand. A title stored inside the file wins (encoder names like "GoPro AVC" or "Lavf…" don't count). A name edited by hand always wins.
5. **Description and place.** A description stored inside the file (`description`, `comment`, `synopsis`) fills the title's description unless one was typed in Edit. Phone videos with GPS get the nearest town from the built-in list Pictures uses (nothing is sent anywhere). No map for now.
6. **Recommended rows:** On this day (recorded on today's date in an earlier year), Recently recorded, Events, alongside Continue watching, Recently added, Recently watched and Not watched yet.
7. **Adult clips** get recorded dates and events (not places or camera names). **Per-library switches** turn each off: "Show folders as events" and "Read recorded-on dates" (both libraries have both; on by default).

## How it's kept

- Migration 0055: `video_info` (one row per file: the date it says and where it came from, the place, the camera, its folder in the library, a title and description inside it, whether its name is a camera name), `video_edits` (one row per title: date and precision, place, set by hand), a view `home_videos` (one row per title in a personal or adult clip library: what the person sees, hand edits over the earliest-recorded file, nothing when the library's dates are off, no place for adult clips), and `libraries.video_events` and `libraries.video_dates`.
- Files are now one title each, found by their path in the library (two `VID_0001.mp4` in different folders stay apart). A file already in the library keeps its title, so watched marks, progress and collections stay; titles that earlier scans joined stay joined (Edit → Files splits them). These libraries are read again once (`ReadVersions` now by kind).
- A title's year follows its recorded date unless the year was edited by hand.

## API

- Titles in these libraries carry `home_video`: `{recorded_at, recorded_precision (time|day|month|year), recorded_from (file|name|hand), place, latitude, longitude, camera, folder, event}`.
- `GET /api/libraries/{id}/browse?sort=recorded` (the library page).
- `GET /api/libraries/{id}/events` → `[{folder, name, parent, count, first, last, title_id, poster_url}]`; 404 when the library's events are off.
- `GET /api/libraries/{id}/events/videos?folder=…` → the event's titles, oldest first.
- `PUT /api/videos/edit` `{"title_ids": [...], "recorded": "2019-07-04T14:30" | "recorded_reset": true, "place": {...} | "place_clear": true | "place_reset": true}` (admins and people with Edit on the library).
- `PATCH /api/libraries/{id}` `{"video_events": bool}`, `{"video_dates": bool}`.
- Recommended rows `on_this_day`, `recorded`, `events` (kind `events`, with `events`).

## Later

A map of where videos were recorded, faces, and grouping by date for loose videos.
