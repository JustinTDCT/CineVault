# The Duplicates page (Settings → Duplicates)

**Status:** Draft 1, decisions complete, built 6 Dec 2026 (migration 0046), on .60 but not tried yet.
**Feature list:** MET-23 (duplicate detection by pHash). Uses the hashes from Gather pHash (Settings → Analysis; migration 0040).

## 1. Decisions (the owner, 6 Dec)

| # | Question | Decision |
|---|---|---|
| 1 | What can be done with a group? | Each group gets **Ignore**, **Merge** or **Delete**. If a delete fails, the copy is **merged instead**, and the group **stays listed** so it can be deleted by hand. |
| 2 | Where does it live? | **Its own page**, where you pick **libraries, or all**. Moved the same evening into **Settings → Duplicates** (after Analysis), out of the side menu; `/duplicates` leads there. Admins only. |
| 3 | (From the task list, 4 Dec) | Same video at another quality; trimmed copies from Deep scans; **different cuts flagged as editions, never deleted or moved**; duplicate pictures. Lessons from the owner's `duplicate_chcker`: it missed a trimmed re-encode, grouped an Extended cut with the theatrical, and moved every copy. |

## 2. Finding them (`internal/dupes`)

Find duplicates compares the hashes already gathered; it reads no files, and takes a moment even for thousands of files. Only files of the same kind are compared (films with films, episodes with episodes, music videos, pictures).

- **Same video** (another size, quality or format): the same length (within 2 s or 1%) and at least 80% of the nine quick frames within 12 bits of 64; or, with Deep scans, lined up at one offset all the way.
- **Trimmed copy:** both files have a Deep scan (a frame a second). The shorter file is cut into 30-second chunks and each chunk is looked for in the longer one (frames within 8 bits suggest where; 70% of the chunk's frames within 12 bits there confirms it). At least half the chunks found, **all at the same offset**, means a copy; a shorter copy is trimmed. A re-encode that spoils busy stretches loses some chunks but not the offset, so it's still found (the owner's tool missed this).
- **Different cuts:** chunks found at **more than one offset**: scenes were added or taken out, so it's a cut, never a copy (the owner's tool grouped an Extended cut with the theatrical). A cut group lists every copy of each cut.
- **Same picture:** the one hash within 6 bits.
- Copies of copies are one group. Files without a pHash, or whose file changed since it was hashed, are left out and counted ("12 files have no pHash yet"). Trimmed copies and cuts need Deep scan on both files.
- Candidates are found by bucketing frames by 16-bit bands, so not every pair of files is compared in full. Pictures and frames that nearly everything shares (a flat colour, black with a logo) are skipped as evidence.
- Known limit: a PAL speed-up (25 fps against 23.976) drifts the offset, so such a copy shows as a different cut.

## 3. The page

- **Look in:** All libraries, or tick libraries (film, TV, music video and picture libraries). **Find duplicates** runs in the background; the page shows when the last run was, over which libraries, how many files it compared, how many had a Deep scan, and how many have no pHash yet. Only the latest run's groups are kept.
- Three tabs: **To review**, **Delete by hand** and **Done**.
- Each group: its kind, what that means, and how much the files share (from Deep scans), then each file with a still, its title (linked), library, edition, resolution, HDR, codec, bitrate, size, length and path. A radio picks the file to **keep**: suggested is the best (most pixels, then HDR, bitrate, size), or for a trimmed group the longest.
- **Ignore:** not asked again (Done → **Show again** undoes it).
- **Merge:** every file is filed under the kept file's title, each keeping its edition (Edit → Files, so progress, plays, watched marks and the watchlist go along, and Undo is in Edit → Files). Only films and music videos in one library for now; pictures never (each is its own item). For cuts the button says **Merge as editions**; if the cuts are all the same edition the page says to set each one's in Edit → Files.
- **Delete** (not for cuts): asks first, listing the files, which can't be undone. The others are merged into the kept title first where they can be, then each file is removed from disk, only if it's inside its library's folders. A file removed leaves the library at once (a place saved on it moves to the kept file; an edition or title left empty goes). A file that can't be removed (a read-only share, as on .60) stays merged and the group moves to **Delete by hand** with each file's path and the reason; once it's deleted by hand and the library scanned, the group moves to Done. Sidecar files (subtitles beside the video) aren't deleted.
- What was decided is kept by the group's key (its kind and files), so the next run doesn't ask again; a group with a new copy in it is a new group.

## 4. API (admins)

| Call | What |
|---|---|
| `GET /api/duplicates` | The latest run, whether one is running, and every group (open and decided). |
| `POST /api/duplicates/run` `{"library_ids": []}` | Find duplicates (empty: all). 409 while one runs. |
| `POST /api/duplicates/decide` `{"key", "action": "ignore" \| "merge" \| "delete", "keep_version_id"}` | Answers the group as it is after. |
| `POST /api/duplicates/forget` `{"key"}` | Show again. |

## 5. Not yet

- Duplicate songs by recording (AcoustID already identifies them).
- Merging TV episodes, albums and books (Edit → Files doesn't cover them yet), and across libraries.
- Running Find duplicates automatically after Gather pHash finishes.
