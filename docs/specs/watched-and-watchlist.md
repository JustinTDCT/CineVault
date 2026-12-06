# Watched marks and the watchlist

**Status:** Draft 1, decisions complete, built 6 Dec 2026 (migration 0045), tried on .60 by the owner 6 Dec.
**Feature list:** HOM-02 (Remove from Continue), HOM-06 (watchlist), HOM-07 (watch history), HOM-11 (watched marks; favourites still to come), PLY-15 (speed in the video player).

The title menu's "Soon" items that belong to one person: what they've watched, what they mean to watch, what they've played, and how fast. Built together because they share the per-person tables that accounts phase 4 (playback progress and plays per person) started.

## 1. Decisions (the owner, 6 Dec)

| # | Question | Decision |
|---|---|---|
| 1 | How do watched marks work for a show? | **Per episode.** Each episode has its own mark; marking the show marks every episode; the show counts as watched when every episode with a file is. |
| 2 | Does finishing mark it watched by itself? | **Yes, at 95%**: the point where it already leaves Continue. |
| 3 | What happens to a watchlist item once watched? | **Films leave, shows stay**: a show stays until taken off, since new episodes come. |
| 4 | Who sees play history? | **Admins and the owner see everyone's; everyone else sees their own.** |

## 2. Watched

- A mark is a row in `watched`: the person, the title, and for a show the episode (none for a whole title). With accounts off (tests) the person is empty, as with progress.
- **By hand:** Mark as watched / Mark as unwatched on a title's menu ("finished" for books, comics and audiobooks); albums and pictures have none. A show part way through offers both. On a show's page each episode has a **Watched** button and each season **Mark Season N watched/unwatched**.
- **By playing:** a progress save at 95% or more (a book's fraction; a comic's last page) marks it: a film or music video; a show's episode, and every episode a multi-episode file holds; an audiobook or comic only when the file finished is its last, since one file of several doesn't finish the book.
- **The place:** marking a film either way clears its progress, so it starts from the beginning (as Plex does). Marking a show's episode watched while the place is in it moves the place to that episode's end, so Resume goes on to the next; unmarking it clears the place. Marking or unmarking a whole show clears it.
- **A show is watched** when every episode with a file of its own (what `episode_count` counts) is marked. The title carries `watched`, and for shows `watched_episodes`; episodes carry `watched`.
- **Moved files** (Edit → Files, Same film?): a film's mark and watchlist place are copied to the title its files move to. A show's episode marks stay with their episodes.
- **Upgrading:** migration 0045 marks what was already played to 95% or more (films, music videos, books, show episodes). Audiobooks and comics in several files aren't backfilled.

## 3. The watchlist

- `watchlist`: the person and the title, newest first. **Add to watchlist** / **Remove from watchlist** on a title's menu.
- Home has a **Watchlist** row (`watchlist` in the layout), after Continue by default; a layout saved before 6 Dec gets it after Continue. The side menu's **Watchlist** page shows all of it (up to 500), with "3 of 8 watched" under a show part way through.
- A film leaves when it's marked watched, by hand or by playing (decision 3).

## 4. Remove from Continue

On a title's menu while it's part way through. The place is kept (`playback_progress.off_continue`); the next progress save, from playing it again, clears the flag and it's back in Continue.

## 5. Play history

- From `plays` (accounts spec §7, phase 4): one row per sitting, kept when the person or title goes.
- **View play history** on a title's menu: when, who (when it's everyone's), what (a show's episode, or a film's edition when it has more than one) and for how long.
- The side menu's **History** page: the person's plays across titles, 50 at a time with **More**; admins and the owner have **Mine / Everyone**. Titles the person can't see now are left out; plays of deleted titles stay, by name.

## 6. Speed

The video player has a **Speed** list (0.5×, 0.75×, 1×, 1.25×, 1.5×, 1.75×, 2×), and **<** / **>** step it, in every browser. It's remembered per profile in that browser (`localStorage`, `cv-speed-<profile id>`) and used for every film and episode after; a change in the browser's own menu (Chrome's ⋮ → Playback speed) is taken up too. Audiobooks keep their own speed button. Not stored on the server: a person's speed doesn't follow them to another device yet.

## 7. API

| Call | What |
|---|---|
| `PUT /api/titles/{id}/watched` `{"watched": true, "episode_ids": [..]}` | Mark a title, or some of a show's episodes (none: all). Answers the title. |
| `PUT /api/titles/{id}/watchlist` `{"on": true}` | Add or take off. Answers the title. |
| `DELETE /api/titles/{id}/continue` | Remove from Continue. Answers the title. |
| `GET /api/titles/{id}/plays?before=` | A title's history (everyone's for admins). |
| `GET /api/me/plays?everyone=1&before=&limit=` | The History page. |
| `GET /api/me/watchlist` | The Watchlist page. |

Any profile may make these calls on titles it can see (children and guests too); a hidden title answers 404.

## 8. Not yet

- Favourites (the rest of HOM-11) and an **Unwatched** filter in library pages.
- Speed kept on the server, so it follows the person between devices.
- Watched marks across linked servers (accounts spec decision 15: finishing Bob's copy marks mine), with linked servers.
- Moving episode marks with episode files between shows.
