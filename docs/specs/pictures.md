# Pictures, phase 2

Draft 1, 8 Dec 2026. Decisions complete; built 8 Dec (migration 0051), on .60 and tried 8 Dec except RAW files and phone videos (none there yet).

Finishes LIB-03 (the Pictures library). Phase 1 (4 Dec, tried on .60) read pictures from the files alone: EXIF date, camera, GPS with the nearest town from CineVault's built-in GeoNames copy, sorting and grouping by date, place, type, folder or name, a full-screen viewer, HEIC/TIFF/BMP shown in the browser, collections as albums, a pHash per picture. Duplicate pictures are in Settings → Duplicates (6 Dec).

## Decisions (owner, 8 Dec)

1. **RAW previews.** Camera RAW files (DNG, CR2, CR3, NEF, ARW, RAF, ORF, RW2, PEF, SRW) show the full-size JPEG preview the camera put inside them, pulled out with Go (nothing to install), turned the way the RAW's EXIF says.
2. **RAW + JPEG pairs are one picture.** Files with the same name in the same folder (`IMG_1234.CR2` and `IMG_1234.JPG`, or an iPhone Live Photo's `.HEIC` and `.MOV`) are one picture: the JPEG (or HEIC) is shown and the others are listed with it ("Also: CR2").
3. **Edit dates and places by hand**, on one picture or many selected:
   - Date: a full date and time, a day, a month or just a year ("about 1985"); or back to what the file says.
   - Place: typed and picked from the built-in town list (the position is the town's); or none; or back to what the file says.
   - **Rotate** left or right.
   - Kept in CineVault only, never written into the files, and kept through rescans.
4. **Slideshows** from the library, any group (a month, a place, a folder), an album and a selection: 3, 5, 10 or 20 seconds a picture, in order or shuffled, fade or cut, loop; space pauses, arrows move, Escape stops; optional **music from one of your playlists**. Videos play through in a slideshow, then it moves on.
5. **Videos in Pictures libraries** (phone clips): scanned with the pictures (MP4, MOV, M4V, 3GP, MKV, AVI, WebM), shown with ▶ and their length, played in the viewer (converted when the browser can't play them). Their date is the file's creation time (phone videos carry it), else the file's; their place from the ISO 6709 location phones write.
6. **Map** of geotagged pictures: built now, **off until an admin turns it on** (Settings → General → Maps), because the map's tiles come from outside: OpenStreetMap's, or a tile server you run yourself (any `{z}/{x}/{y}` address). The viewer's browser loads the tiles; the server sends nothing.
7. **Faces** and **camera upload** are scaffolded now, built later (below).

## Faces (scaffold)

- Tables: `people` (a name), `faces` (a box in a picture, as fractions of its size; the person when known; an embedding for matching; the confidence).
- **Find faces** in Settings → Analysis for Pictures libraries, off by default, marked "Coming later".
- Recognition will run **on the server only**, with a model shipped with CineVault (to choose: a small ONNX face detector and embedder). No picture leaves the server.
- Later: a People grouping, naming a face, merging people, "who's in this picture".

## Camera upload (scaffold; comes with the phone apps, APP-14)

- Each Pictures library may name an **Uploads folder** (Library settings → Uploads go to): a folder inside the library, which the server must be able to write to (checked when saved). .60's share is read-only, so it would need a writable folder there.
- API (designed, not built): `POST /api/uploads` starts an upload for a device (each phone has its own token from pairing; content hash and size first, so a file the server has is skipped); `PATCH /api/uploads/{id}` sends chunks (resumable after a dropped connection); the finished file lands in `Uploads/<device name>/<YYYY>/<MM>/` and is scanned straight away.

## Data (migration 0051)

- `picture_info.video` (the file is a clip), `picture_info.raw`.
- `picture_edits`: per picture (title): date and its precision, place (position and names, or cleared), rotation; when changed.
- `people`, `faces` (scaffold).
- `libraries.upload_folder` (scaffold).
- The "maps" setting: `{"tiles": "off" | "osm" | "custom", "url", "attribution"}`.

## API

| Call | |
|---|---|
| `GET /api/libraries/{id}/pictures` | As before; each picture also has `files` (the other files of a pair), `video`, `duration_seconds`, `rotate`, `edited`, `taken_precision` |
| `PUT /api/pictures/edit` | `{"title_ids": [], "taken": "1985" \| "1985-07" \| "1985-07-04" \| "1985-07-04T14:30", "taken_reset": true, "place": {"city", "region", "country", "country_code", "lat", "lon"}, "place_clear": true, "place_reset": true, "rotate": 90 \| -90}`: editors of the library |
| `GET /api/places?q=` | Towns from the built-in list whose name starts with q |
| `GET /api/libraries/{id}/pictures/map` | Every geotagged picture: title, file, position |
| `GET /api/maps` | The map tiles setting (anyone); `PUT /api/settings/maps` (admins) |

## Built (8 Dec)

- Server: `internal/picture/raw.go` (largest embedded JPEG in a RAW, cached), videos probed with ffprobe (`internal/scan/picture.go`), `picture_edits` laid over the files' own data (`internal/db/pg_pictures.go`), migration 0051 (`picture_info.video`/`raw`, `picture_edits`, `people`, `faces`, `libraries.upload_folder`).
- API: `PUT /api/pictures/edit`, `GET /api/libraries/{id}/pictures/map`, `GET /api/places?q=`, `GET /api/maps`, `PUT /api/settings/maps`; `upload_folder` in PATCH `/api/libraries/{id}`; `&r=` on `/api/versions/{id}/picture`.
- Web: Select (Edit date and place…, Rotate, Slideshow), ▷ Slideshow on each group and the library, Pictures | Map, ▶ and the length on clips, a "+RAW" or "+LIVE" chip on pairs, ↺ ↻ and Edit… in the viewer, Settings → General → Maps, Library settings → Uploads go to, Analysis → Find faces (Coming later).
- Fixed after testing (8 Dec, `4c7f1ef`): Edit… and Add to collection… opened behind the full-screen viewer; dialogs and messages now go above it, and the viewer stays on the same picture when an edit re-sorts the list.
- Known limit: the town list has no population, so typing part of a name lists towns alphabetically (the full name puts exact matches first, each with its region and country).
