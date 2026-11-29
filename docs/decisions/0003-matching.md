# 0003: How titles are matched

Date: 29 Nov 2026. Status: accepted.

## Context

Compared with Jellyfin, Emby, Plex, Audiobookshelf, beets and Kavita/Komga,
CineVault matched only by searching, needed an exact title (after tidying),
read one ID form from names (`{tmdb-123}`), and never looked a "not found"
title up again unless asked. Those servers all let IDs in names or hint
files win, read IDs taggers write into files, and score candidates.

## Decision

1. **IDs in names and hint files win.** Movies and shows read, nearest
   first: tags in the file name, then each folder name up to the library
   root (`{tmdb-272}`, `[tmdbid-272]`, `[tmdbid=272]`, `{imdb-tt0372784}`,
   `[imdbid-tt…]`, `(imdb:tt…)`, `{tvdb-79168}`, `[tvdbid-79168]`), then a
   `.plexmatch` file (`tmdbid`, `imdbid`, `tvdbid`, `guid: tmdb://…`,
   `title`, `year`), then a Kodi `.nfo` (`<file>.nfo` or `movie.nfo`;
   `tvshow.nfo` for shows; `<uniqueid>`, `<tmdbid>`, `<imdbid>`, a site
   link; an episode's own .nfo is ignored). IMDb and TVDB IDs become TMDb's
   through TMDb's `/find`. A new ID on a title found again sends an
   unlocked title back to be matched, so adding `{tmdb-…}` to a folder fixes
   a wrong match on the next scan.
2. **IDs inside files.** Albums: Picard's `MUSICBRAINZ_RELEASEGROUPID`, or
   `MUSICBRAINZ_ALBUMID` (a release, turned into its group). Comics: the
   Comic Vine link in ComicInfo.xml's `<Web>` (`4050-` series, `4000-`
   issue) or ComicTagger's `[Issue ID …]` / `[CVDB…]` in `<Notes>`.
   Audiobooks: ASIN and ISBN from `metadata.opf` beside the files (decision
   0002 covers names and tags). These are looked up before any search and
   need no artist; a title not found (or held for review) is looked up again
   when its files bring a new ID.
3. **Close matches are held for review.** The exact rules stay. When no
   candidate passes them, the nearest (title similarity: one minus edit
   distance over length, after Normalize; less 0.03 for a year off by one,
   0.15 for more) is offered if it scores at least 0.80: the title gets
   status `review` with "close match: X (85% alike)", the library summary
   counts it, and the title page points to Fix Match. With several book
   sources, a close match from one waits while later ones are asked.
4. **"Not found" is retried on a schedule.** Each library has
   `retry_not_found_days` (default 7, 0 never; Settings → Libraries → "Look
   up titles not found again"). Hourly, from 10 minutes after start,
   libraries due get their not-found titles (not looked up in that many
   days, not locked) sent back as a match job.
5. **Episode order per show.** "Episode order…" in a show's menu lists
   TMDb's aired order (default), TMDb's episode groups (DVD, absolute,
   story arc…) and, with `CINEVAULT_TVDB_KEY`, TheTVDB's orders (aired,
   DVD, absolute, alternate, regional). Choosing one clears the show's
   episode details (episodes without files go; seasons with files stay
   listed) and fetches them in that order; new episodes later come in the
   same order. Matching another show forgets the order. The show's TVDB ID
   comes from names or hint files, else from TMDb.

## Shared with the cache

`pkg/titlematch` holds Normalize, Similarity, YearPenalty, the 0.80 close
match and Mentions (whether a page names a title as words), so the
CineVault Cache scores names the same way. The cache uses it to keep only
web pages about the title it researches, to suggest the closest Edition
List entry for editions it couldn't name, and it retries not-found titles
weekly too (cache decision 14).

## Terms

TheTVDB asks to be credited and limits commercial use without a licence:
its episode details stay on the server (episodes aren't sent to the
CineVault Cache), title pages say "Episode details from TheTVDB", and
Settings → About lists it. TMDb's episode groups are TMDb data, as before.

## Not done

Audio fingerprints (AcoustID) for untagged music; scoring by runtime or
track count; per-show language for TheTVDB (English, else the original).
