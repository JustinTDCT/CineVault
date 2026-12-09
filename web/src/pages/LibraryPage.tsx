import { linkTo } from "../router";
import { SongsView } from "./SongsView";
import { useCallback, useEffect, useRef, useState } from "react";
import { filtering, sortsFor, viewFromSearch, viewParams, type BrowseView } from "../browse";
import { showsEvents } from "../homevideos";
import { showsSeries } from "../books";
import { SeriesTab } from "./BookSeriesPage";
import { EventTile } from "./EventPage";
import { LibraryToolbar } from "../components/LibraryToolbar";
import { RateTitles } from "../components/RateTitles";
import { useOptionalProfile } from "./AuthGate";
import { api, type BrowsePage, type Facets, type Job, type Library, type ScanResult, type Title, type MatchResult } from "../api";
import { JobProgress, useJobs } from "../components/Jobs";
import { isActive, jobFor } from "../jobs";
import { PosterCard } from "../components/PosterCard";
import { OverlayDesigner } from "../components/OverlayDesigner";
import { groupByArtist, itemNoun, libraryKind, matchSource } from "../format";
import { RecommendedView } from "../components/RecommendedView";
import { CollectionTile } from "./CollectionsPage";
import { PlaylistCard } from "./PlaylistsPage";
import type { CollectionCard, Playlist, VideoEvent } from "../api";

/** The files each kind of library is read from, for a scan that found none. */
export const FILE_TYPES: Record<string, string> = {
  movie: ".mkv, .mp4, .m4v, .avi, .mov and other video",
  tv: ".mkv, .mp4, .m4v, .avi, .mov and other video",
  musicvideo: ".mkv, .mp4, .m4v, .avi, .mov and other video",
  music: ".flac, .mp3, .m4a, .ogg, .opus, .wav and other audio",
  audiobook: ".m4b, .mp3, .m4a, .flac and other audio",
  book: ".epub, .azw3, .mobi, .pdf and .fb2",
  comic: ".cbz, .cbr, .cb7 and .cbt",
};

export function scanSummary(r: ScanResult, mediaType?: string): string {
  if (r.files_seen === 0 && !r.missing) {
    const where = r.library?.paths.length ? ` in ${r.library.paths.join(", ")}` : "";
    const types = mediaType && FILE_TYPES[mediaType] ? ` It reads ${FILE_TYPES[mediaType]} files.` : "";
    return `Found no ${itemNoun(mediaType, 2)}${where}.${types} Check the folder in Settings → Libraries.`;
  }
  const parts: string[] = [];
  if (r.added) parts.push(`${r.added} new`);
  if (r.updated) parts.push(`${r.updated} changed`);
  if (r.missing) parts.push(`${r.missing} missing`);
  const files = `${r.files_seen} ${r.files_seen === 1 ? "file" : "files"}`;
  let text = parts.length ? `Scanned ${files}: ${parts.join(", ")}.` : `Scanned ${files}. Nothing changed.`;
  if (r.match && r.match.matched) text += ` Matched ${r.match.matched} to ${matchSource(mediaType ?? "movie") || "TMDb"}.`;
  if (r.match?.episodes) text += ` Fetched details for ${r.match.episodes} episodes.`;
  if (r.match?.review) text += ` ${r.match.review} close ${r.match.review === 1 ? "match" : "matches"} to check with Fix match.`;
  return text;
}

/** What a music video re-match did, for Settings → Libraries. */
export function rematchSummary(r: MatchResult, mediaType = "musicvideo"): string {
  if (r.error) return `Matching stopped: ${r.error}`;
  const parts = [`Matched ${r.matched} to ${matchSource(mediaType)}`];
  if (r.not_found) parts.push(`${r.not_found} not found`);
  if (r.review) parts.push(`${r.review} close ${r.review === 1 ? "match" : "matches"} to check with Fix match`);
  if (r.errors) parts.push(`${r.errors} failed (try again in a minute)`);
  return parts.join(", ") + ".";
}

/** Titles fetched per batch as the page scrolls. */
export const PAGE_SIZE = 60;

/** The A–Z picker's letters, "#" (anything else) first. */
export const LETTERS = ["#", ..."ABCDEFGHIJKLMNOPQRSTUVWXYZ"];

/** The letter a library page starts from, from its address ("" = the start). */
export function letterFromSearch(search: string): string {
  return viewFromSearch(search).from;
}

/** A library page's tabs (Library recommendations spec): Recommended first,
 *  then the browse view (Albums for music), music's Songs and Playlists,
 *  Collections and Genres. */
export type LibraryTab = "recommended" | "library" | "songs" | "playlists" | "events" | "series" | "collections" | "genres";

/** events: a personal video or adult clip library showing folders as
 *  events (Home videos spec) has an Events tab. */
export function libraryTabs(mediaType: string | undefined, events = false, series = false): { id: LibraryTab; label: string }[] {
  const music = mediaType === "music";
  return [
    { id: "recommended", label: "Recommended" },
    { id: "library", label: music ? "Albums" : "Library" },
    ...(music ? ([{ id: "songs", label: "Songs" }, { id: "playlists", label: "Playlists" }] as const) : []),
    ...(events ? ([{ id: "events", label: "Events" }] as const) : []),
    ...(series ? ([{ id: "series", label: "Series" }] as const) : []),
    { id: "collections", label: "Collections" },
    { id: "genres", label: "Genres" },
  ];
}

/** The tab a library opens on: the address's, else the last one used
 *  there, else Recommended. Old addresses with ?tab=albums mean Library. */
export function startTab(search: string, mediaType: string | undefined, stored: string | null, events = false, series = false): LibraryTab {
  const ok = new Set(libraryTabs(mediaType, events, series).map((t) => t.id));
  let t = new URLSearchParams(search).get("tab") ?? "";
  if (t === "albums") t = "library";
  if (ok.has(t as LibraryTab)) return t as LibraryTab;
  // A browse address (filters, a letter) is the library itself.
  const q = new URLSearchParams(search);
  q.delete("tab");
  if (q.toString()) return "library";
  if (stored && ok.has(stored as LibraryTab)) return stored as LibraryTab;
  return "recommended";
}

function storedTab(libraryId: number): string | null {
  try {
    return localStorage.getItem(`cv.libtab.${libraryId}`);
  } catch {
    return null;
  }
}

export function LibraryPage({ library, libraryId, onLibraryChanged }: { library?: Library; libraryId: number; onLibraryChanged?: () => void }) {
  const [designing, setDesigning] = useState(false);
  const [rating, setRating] = useState(false);
  // Scanning and poster overlays are for admins.
  const who = useOptionalProfile();
  const admin = !who || who.profile.is_admin;
  // The page holds the titles loaded so far, from the chosen letter on, and
  // fetches the next batch when the end comes into view (as Jellyfin does),
  // so a library of thousands never loads at once.
  const [view, setView] = useState<BrowseView>(() => viewFromSearch(location.search));
  // Which tab (Recommended, Library, …); music's Albums is Library.
  const events = showsEvents(library);
  const series = showsSeries(library);
  const [tab, setTab] = useState<LibraryTab>(() => startTab(location.search, library?.media_type, storedTab(libraryId), events, series));
  // The library's kind and switches arrive after a direct load: choose
  // again then, so ?tab=series or ?tab=events isn't lost.
  useEffect(() => {
    setTab(startTab(location.search, library?.media_type, storedTab(libraryId), events, series));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [library?.media_type, events, series]);
  const switchTab = (t: LibraryTab) => {
    setTab(t);
    try {
      localStorage.setItem(`cv.libtab.${libraryId}`, t);
    } catch {
      // Private windows: the tab just isn't remembered.
    }
    const q = new URLSearchParams(location.search);
    if (t === "library") q.delete("tab");
    else q.set("tab", t);
    history.replaceState(null, "", `${location.pathname}${q.toString() ? `?${q}` : ""}`);
  };
  const music = library?.media_type === "music";
  const from = view.from;
  const [facets, setFacets] = useState<Facets | undefined>(undefined);
  const [titles, setTitles] = useState<Title[] | null>(null);
  const [more, setMore] = useState(false);
  const [loading, setLoading] = useState(false);
  const [letters, setLetters] = useState<BrowsePage["letters"]>(undefined);
  const [total, setTotal] = useState<number | null>(null);
  const [error, setError] = useState("");
  const { jobs, start } = useJobs();
  const job = jobFor(jobs, libraryId);
  const busy = !!job && isActive(job);
  // The finished job to report: one this page saw waiting or running.
  const watched = useRef(0);
  const [finished, setFinished] = useState<Job | null>(null);
  // Answers to an older letter or library are dropped.
  const generation = useRef(0);
  const loaded = useRef<{ titles: Title[]; more: boolean; loading: boolean }>({ titles: [], more: false, loading: false });
  const top = useRef<HTMLDivElement>(null);
  const end = useRef<HTMLDivElement>(null);

  const fetchPage = useCallback(
    async (v: BrowseView, reset: boolean) => {
      const state = loaded.current;
      if (!reset && (state.loading || !state.more)) return;
      const gen = reset ? ++generation.current : generation.current;
      const offset = reset ? 0 : state.titles.length;
      state.loading = true;
      setLoading(true);
      try {
        const page = await api.browse(libraryId, v, offset, PAGE_SIZE);
        if (gen !== generation.current) return;
        const next = reset ? page.titles : [...state.titles, ...page.titles];
        loaded.current = { titles: next, more: page.more, loading: false };
        setTitles(next);
        setMore(page.more);
        if (offset === 0) {
          setLetters(page.letters);
          setTotal(page.total);
          if (page.facets) setFacets(page.facets);
        }
        setError("");
      } catch (e) {
        if (gen !== generation.current) return;
        loaded.current.loading = false;
        setError((e as Error).message);
      } finally {
        if (gen === generation.current) setLoading(false);
      }
    },
    [libraryId],
  );

  const load = useCallback(() => fetchPage(view, true), [fetchPage, view]);

  const scan = useCallback(async () => {
    setFinished(null);
    try {
      watched.current = (await start(() => api.scan(libraryId))).id;
    } catch (e) {
      setError((e as Error).message);
    }
  }, [libraryId, start]);

  // While a job runs, titles appear as they're found: the first batch is
  // fetched again every few seconds (not once you've scrolled past it). When
  // it ends the page loads again and says what it did.
  useEffect(() => {
    if (!job) return;
    if (isActive(job)) {
      watched.current = job.id;
      return;
    }
    if (job.id === watched.current) {
      watched.current = 0;
      setFinished(job);
      load();
    }
  }, [job, load]);
  useEffect(() => {
    if (!busy) return;
    const t = window.setInterval(() => {
      if (loaded.current.titles.length <= PAGE_SIZE && !loaded.current.loading) load();
    }, 4000);
    return () => window.clearInterval(t);
  }, [busy, load]);

  useEffect(() => {
    load();
  }, [load]);

  useEffect(() => {
    // A library that was just added scans straight away.
    if (new URLSearchParams(location.search).get("scan") === "1") {
      history.replaceState(null, "", location.pathname);
      scan();
    }
    // Only when the page opens.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // The next batch, when the end of the list comes within a screen or so.
  useEffect(() => {
    const el = end.current;
    if (!el || !more || typeof IntersectionObserver === "undefined") return;
    const io = new IntersectionObserver((entries) => {
      if (entries.some((e) => e.isIntersecting)) fetchPage(view, false);
    }, { rootMargin: "1200px 0px" });
    io.observe(el);
    return () => io.disconnect();
  }, [more, view, fetchPage, titles]);

  // A change from a card's menu replaces that title where it is.
  const changed = (t: Title) => {
    const next = loaded.current.titles.map((x) => (x.id === t.id ? t : x));
    loaded.current.titles = next;
    setTitles(next);
  };

  // The view lives in the address, so a reload or a shared link keeps it.
  const show = (next: BrowseView) => {
    if (tab !== "library") switchTab("library");
    const q = viewParams(next).toString();
    history.replaceState(null, "", q ? `${location.pathname}?${q}` : location.pathname);
    setView(next);
    top.current?.scrollIntoView?.({ block: "start" });
  };
  const pick = (letter: string) => show({ ...view, from: letter === "#" || letter === from ? "" : letter });

  const scanResult = finished?.kind === "scan" && finished.state === "done" ? (finished.result as ScanResult) : null;
  const matchResult = finished && finished.kind !== "scan" && finished.state === "done" ? (finished.result as MatchResult) : null;
  const problems = scanResult
    ? [...(scanResult.errors ?? []).map((e) => `${e.path}: ${e.error}`), ...(scanResult.match?.error ? [`${matchSource(library?.media_type ?? "movie")}: ${scanResult.match.error}`] : [])]
    : [];
  // Grouped by artist or author only in title order; any other sort is a
  // plain grid in that order.
  const grouped =
    view.sort === "title" &&
    (library?.media_type === "musicvideo" ||
    library?.media_type === "music" ||
    library?.media_type === "audiobook" ||
    library?.media_type === "book");
  const counts = new Map((letters ?? []).map((l) => [l.letter, l.count]));

  return (
    <section className="library">
      <div className="cv-page-head" ref={top}>
        <div>
          <h1 className="cv-page-title">{library?.name ?? "Library"}</h1>
          {total !== null ? (
            <p className="cv-sub">
              {total} {itemNoun(library ? libraryKind(library) : undefined, total)}
              {filtering(view) ? " matching the filters" : library && admin ? <> in {library.paths.join(", ")}</> : null}
              {from ? (
                <>
                  {" · "}from {from}{" "}
                  <button type="button" className="cv-linkish" onClick={() => pick("#")}>
                    Show all
                  </button>
                </>
              ) : null}
            </p>
          ) : null}
        </div>
        {admin ? (
          <div className="cv-actions">
            {library ? (
              <button className="cv-btn" onClick={() => setDesigning(true)}>
                Poster overlays…
              </button>
            ) : null}
            <button className="cv-btn cv-btn--primary" onClick={scan} disabled={busy}>
              {busy ? (job?.kind === "scan" ? "Scanning…" : "Matching…") : "Scan library"}
            </button>
          </div>
        ) : null}
      </div>
      {designing && library ? <OverlayDesigner library={library} onClose={() => setDesigning(false)} onSaved={() => onLibraryChanged?.()} /> : null}

      {job && busy ? <JobProgress job={job} /> : null}
      {finished && (finished.state === "failed" || finished.state === "stopped") ? (
        <div className={`cv-notice ${finished.state === "failed" ? "cv-notice--warn" : ""}`} role="status">
          <p>{finished.state === "failed" ? finished.error : "Stopped. What was done is kept; scan again to carry on."}</p>
        </div>
      ) : null}
      {matchResult ? (
        <div className={`cv-notice ${matchResult.error ? "cv-notice--warn" : ""}`} role="status">
          <p>{rematchSummary(matchResult, library?.media_type)}</p>
        </div>
      ) : null}
      {scanResult ? (
        <div className={`cv-notice ${problems.length ? "cv-notice--warn" : ""}`} role="status">
          <p>{scanSummary(scanResult, library?.media_type)}</p>
          {problems.length ? (
            <ul className="problems">
              {problems.map((p) => (
                <li key={p}>{p}</li>
              ))}
            </ul>
          ) : null}
        </div>
      ) : null}

      <div className="library-tabs library-tabs--page" role="tablist" aria-label="Show">
        {libraryTabs(library?.media_type, events, series).map((t) => (
          <button key={t.id} type="button" role="tab" aria-selected={tab === t.id} className={`library-tab${tab === t.id ? " is-on" : ""}`} onClick={() => switchTab(t.id)}>
            {t.label}
          </button>
        ))}
      </div>
      {tab === "recommended" && library ? (
        <RecommendedView library={library} admin={admin} accounts={!!who} onGenre={(g) => show({ ...view, genres: [g], from: "", sort: "rating", desc: true })}
          onArtist={(a) => show({ ...view, artist: a, from: "" })}
        />
      ) : null}
      {music && tab === "songs" ? <SongsView libraryId={libraryId} /> : null}
      {tab === "playlists" ? <PlaylistsTab /> : null}
      {tab === "events" && events ? <EventsTab libraryId={libraryId} /> : null}
      {tab === "series" && series ? <SeriesTab libraryId={libraryId} /> : null}
      {tab === "collections" ? <CollectionsTab libraryId={libraryId} /> : null}
      {tab === "genres" ? (
        <GenresTab genres={facets?.genres ?? []} onPick={(g) => show({ ...view, genres: [g], from: "" })} />
      ) : null}

      {(total !== null || facets) && tab === "library" ? (
        <LibraryToolbar view={view} facets={facets} sorts={sortsFor(library?.kind, library?.video_dates !== false)} onChange={show} onRate={admin && library ? () => setRating(true) : undefined} />
      ) : null}
      {rating && library ? (
        <RateTitles
          library={library}
          view={view}
          total={total}
          onClose={() => setRating(false)}
          onRated={() => {
            setRating(false);
            load();
          }}
        />
      ) : null}

      <div className="library__body" hidden={tab !== "library"}>
        <div className="library__list">
          {error && titles === null ? (
            <div className="cv-notice cv-notice--error" role="alert">
              <p>{error}</p>
            </div>
          ) : titles === null ? (
            <p className="cv-sub">Loading…</p>
          ) : total === 0 && filtering(view) ? (
            <div className="empty">
              <p>
                No {itemNoun(library ? libraryKind(library) : undefined, 2)} match these filters.{" "}
                <button type="button" className="cv-linkish" onClick={() => show({ ...view, genres: [], ratings: [], yearFrom: 0, yearTo: 0 })}>
                  Clear filters
                </button>
              </p>
            </div>
          ) : total === 0 ? (
            <div className="empty">
              <p>
                {busy
                  ? `No ${itemNoun(library ? libraryKind(library) : undefined, 2)} found yet. They show up here as the scan finds them.`
                  : admin
                    ? `No ${itemNoun(library ? libraryKind(library) : undefined, 2)} here yet. Scan the library to find the files in its folders.`
                    : `No ${itemNoun(library ? libraryKind(library) : undefined, 2)} here for you yet.`}
              </p>
            </div>
          ) : grouped ? (
            groupByArtist(titles).map((g, i) => (
              <section key={`${i}-${g.artist}`} className="artist-group" aria-label={g.artist}>
                <h2 className="artist-name cv-section-title">
                  {music && g.artist ? <a {...linkTo(`/libraries/${libraryId}/artists/${encodeURIComponent(g.artist)}`)}>{g.artist}</a> : g.artist}
                </h2>
                <div className={library?.media_type === "musicvideo" ? "cv-grid cv-grid--wide" : "cv-grid"}>
                  {g.titles.map((t) => (
                    <PosterCard key={t.id} title={t} onChanged={changed} />
                  ))}
                </div>
              </section>
            ))
          ) : (
            <div className="cv-grid">
              {titles.map((t) => (
                <PosterCard key={t.id} title={t} onChanged={changed} />
              ))}
            </div>
          )}
          {error && titles !== null ? (
            <div className="cv-notice cv-notice--error" role="alert">
              <p>{error}</p>
              <button className="cv-btn" onClick={() => fetchPage(view, false)}>
                Try again
              </button>
            </div>
          ) : null}
          <div ref={end} className="library__end" aria-hidden="true" />
          {loading && titles !== null ? <p className="cv-sub library__loading">Loading more…</p> : null}
          {more && !loading && !error ? (
            // For browsers without IntersectionObserver, and keyboards.
            <button type="button" className="cv-btn library__more" onClick={() => fetchPage(view, false)}>
              Show more
            </button>
          ) : null}
        </div>

        {total && view.sort === "title" ? (
          <nav className="letter-rail" aria-label={grouped ? "Jump to artists or authors starting with" : "Jump to titles starting with"}>
            {LETTERS.map((l) => {
              const n = counts.get(l) ?? 0;
              const current = l === "#" ? from === "" : l === from;
              return (
                <button
                  key={l}
                  type="button"
                  className={`letter-rail__letter${current ? " is-current" : ""}`}
                  aria-pressed={current}
                  disabled={l !== "#" && n === 0}
                  title={l === "#" ? "From the start" : n ? `${n} from ${l}` : `None under ${l}`}
                  onClick={() => pick(l)}
                >
                  {l}
                </button>
              );
            })}
          </nav>
        ) : null}
      </div>
    </section>
  );
}

/** Music's Playlists tab: the person's playlists. */
function PlaylistsTab() {
  const [list, setList] = useState<Playlist[] | null>(null);
  useEffect(() => {
    api.playlists().then(
      (p) => setList(p.playlists),
      () => setList([]),
    );
  }, []);
  if (list === null) return <p className="cv-sub">Loading…</p>;
  if (!list.length)
    return (
      <p className="cv-caption">
        No playlists yet. Make one from a song's ⋯ menu or on the <a {...linkTo("/playlists")}>Playlists</a> page.
      </p>
    );
  return (
    <div className="playlist-grid">
      {list.map((p) => (
        <PlaylistCard key={p.id} p={p} />
      ))}
    </div>
  );
}

/** A home video library's events: its folders, newest first. */
function EventsTab({ libraryId }: { libraryId: number }) {
  const [list, setList] = useState<VideoEvent[] | null>(null);
  const [problem, setProblem] = useState("");
  useEffect(() => {
    api.events(libraryId).then(setList, (e: Error) => {
      setProblem(e.message);
      setList([]);
    });
  }, [libraryId]);
  if (list === null) return <p className="cv-sub">Loading…</p>;
  if (problem) return <p className="cv-caption">{problem}</p>;
  if (!list.length)
    return <p className="cv-caption">No events yet. Each folder of videos in the library shows here as an event, named after the folder.</p>;
  return (
    <div className="cv-grid cv-grid--wide event-grid">
      {list.map((e) => (
        <EventTile key={e.folder} libraryId={libraryId} event={e} />
      ))}
    </div>
  );
}

/** Collections with something from this library. */
function CollectionsTab({ libraryId }: { libraryId: number }) {
  const [list, setList] = useState<CollectionCard[] | null>(null);
  useEffect(() => {
    api.libraryCollections(libraryId).then(setList, () => setList([]));
  }, [libraryId]);
  if (list === null) return <p className="cv-sub">Loading…</p>;
  if (!list.length)
    return (
      <p className="cv-caption">
        No collections with anything from this library yet. Add titles to one from their menu (Add to collection…), or see all on the{" "}
        <a {...linkTo("/collections")}>Collections</a> page.
      </p>
    );
  return (
    <div className="cv-grid">
      {list.map((c) => (
        <CollectionTile key={c.id} c={c} />
      ))}
    </div>
  );
}

/** The library's genres, most titles first; one opens the library
 *  filtered by it. */
function GenresTab({ genres, onPick }: { genres: { value: string; count: number }[]; onPick: (g: string) => void }) {
  if (!genres.length) return <p className="cv-caption">No genres here yet: they come with the titles' details.</p>;
  const sorted = [...genres].sort((a, b) => b.count - a.count || a.value.localeCompare(b.value));
  return (
    <div className="genre-grid">
      {sorted.map((g) => (
        <button key={g.value} type="button" className="genre-tile" onClick={() => onPick(g.value)}>
          <span className="genre-tile__name">{g.value}</span>
          <span className="cv-caption">{g.count}</span>
        </button>
      ))}
    </div>
  );
}
