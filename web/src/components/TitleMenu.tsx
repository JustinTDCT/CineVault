import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent as ReactKeyboardEvent, type MouseEvent as ReactMouseEvent } from "react";
import { createPortal } from "react-dom";
import { EpisodeOrderDialog } from "./EpisodeOrder";
import { api, type Title } from "../api";
import { matchSource, titleKind } from "../format";
import { navigate } from "../router";
import { portalRoot } from "./Dialog";
import { FixMatchDialog } from "./FixMatch";
import { EditTitleDialog } from "./EditTitle";
import { VideoEditDialog } from "./VideoEditDialog";
import { AddToCollectionDialog } from "./CollectionDialogs";
import { toast } from "./Toast";
import { canEditLibrary, useOptionalProfile } from "../pages/AuthGate";
import { isInProgress } from "../home";
import { markable, watchedActions, watchedToast } from "../watching";
import { PlayHistoryDialog } from "./PlayHistory";
import { useAudio } from "./AudioPlayer";
import { AddToPlaylistDialog } from "./PlaylistDialogs";
import { songItem } from "../music";

/** One line of a title's menu. Items marked soon are shown, dimmed, for
 *  features that aren't built yet. */
export type MenuItem =
  | { kind: "item"; id: string; label: string; soon?: boolean; danger?: boolean; run?: () => void }
  | { kind: "divider"; id: string };

const soon = (id: string, label: string): MenuItem => ({ kind: "item", id, label, soon: true });

/**
 * The actions on a title, as Plex lists them on a right-click: playing and
 * queueing first, then fixing its information, then its history and info.
 * Built ones run; the rest are placeholders.
 */
export function titleMenuItems(
  t: Title,
  act: {
    play: () => void;
    open: () => void;
    refresh: () => void;
    fixMatch: () => void;
    edit: () => void;
    lock: () => void;
    report: () => void;
    episodeOrder?: () => void;
    addToCollection?: () => void;
    /** The person's own marks; without them the lines show as Soon. */
    setWatched?: (watched: boolean) => void;
    setWatchlist?: (on: boolean) => void;
    removeFromContinue?: () => void;
    history?: () => void;
    /** Albums: queue them, add them to a playlist, open the artist. */
    playNext?: () => void;
    addToQueue?: () => void;
    addToPlaylist?: () => void;
    artist?: () => void;
    /** Home videos: their recorded date and place. */
    editRecorded?: () => void;
  },
  opts: { onTitlePage?: boolean; canEdit?: boolean; admin?: boolean; extra?: MenuItem[] } = {},
): MenuItem[] {
  // Changing a title is for admins and people with Edit on its library.
  const canEdit = opts.canEdit ?? true;
  const video = ["movie", "tv", "musicvideo"].includes(t.media_type);
  const source = matchSource(titleKind(t));
  const items: MenuItem[] = [];
  const item = (id: string, label: string, run: () => void): MenuItem => ({ kind: "item", id, label, run });

  if (!opts.onTitlePage) items.push(item("play", t.media_type === "movie" ? "Play" : "Open", t.media_type === "movie" ? act.play : act.open));
  if (act.removeFromContinue && isInProgress(t)) items.push(item("continue", "Remove from Continue", act.removeFromContinue));
  if (markable(t)) {
    const setList = act.setWatchlist;
    if (!setList) items.push(soon("watchlist", "Add to watchlist"));
    else if (t.on_watchlist) items.push(item("watchlist", "Remove from watchlist", () => setList(false)));
    else items.push(item("watchlist", "Add to watchlist", () => setList(true)));
  }
  if (t.media_type === "music" && act.playNext && act.addToQueue) {
    items.push(item("play-next", "Play next", act.playNext), item("queue", "Add to queue", act.addToQueue));
    if (act.addToPlaylist) items.push(item("playlist", "Add to playlist…", act.addToPlaylist));
    if (act.artist && t.artist) items.push(item("artist", "Go to artist", act.artist));
  } else items.push(soon("play-next", "Play next"), soon("queue", "Add to queue"));
  if (opts.admin && act.addToCollection && (t.media_type === "movie" || t.media_type === "tv")) {
    items.push(item("collection", "Add to collection…", act.addToCollection));
  }
  if (t.media_type === "movie" || t.media_type === "tv") items.push(soon("trailer", "Play trailer"));
  items.push(soon("share", "Share…"));
  // What the page adds, such as Remove from this collection.
  if (opts.extra?.length) items.push({ kind: "divider", id: "d-extra" }, ...opts.extra);

  items.push({ kind: "divider", id: "d1" });
  const setWatched = act.setWatched;
  if (!setWatched) {
    if (markable(t)) items.push(soon("watched", video ? "Mark as watched" : "Mark as finished"));
  } else {
    const w = watchedActions(t);
    if (w.mark) items.push(item("watched", w.mark, () => setWatched(true)));
    if (w.unmark) items.push(item("unwatched", w.unmark, () => setWatched(false)));
  }
  if (source && canEdit) {
    items.push(item("refresh", t.match_status === "matched" ? "Match again" : "Match", act.refresh));
    items.push(item("fix", "Fix match…", act.fixMatch));
    if (t.media_type === "tv" && t.match_status === "matched" && act.episodeOrder) items.push(item("order", "Episode order…", act.episodeOrder));
    items.push(soon("unmatch", "Unmatch"));
  }
  if (canEdit) {
    items.push(item("edit", "Edit…", act.edit));
    if (t.home_video && act.editRecorded) items.push(item("recorded", t.library_kind === "personal" ? "Edit date and place…" : "Edit date…", act.editRecorded));
    items.push(item("lock", t.locked ? "Unlock" : "Lock", act.lock));
  }
  if (video) items.push(soon("analyze", "Analyze"), soon("optimize", "Optimize…"));
  items.push(soon("download", "Download file"));
  items.push({ kind: "item", id: "delete", label: "Delete…", soon: true, danger: true });

  items.push({ kind: "divider", id: "d2" });
  if (act.history) items.push(item("history", "View play history", act.history));
  else items.push(soon("history", "View play history"));
  if (t.cache_state === "cached") items.push(item("report", "Report a mistake…", act.report));
  if (!opts.onTitlePage) items.push(item("info", "Get info", act.open));
  return items;
}

/**
 * useTitleMenu gives a title a menu: right-click it (onContextMenu) or open
 * it from a button (openFrom). Its dialogs (Fix match, Edit) come with it.
 * onChanged gets the title as it is after a change.
 */
export function useTitleMenu(title: Title, onChanged?: (t: Title) => void, opts: { onTitlePage?: boolean; extra?: MenuItem[] } = {}) {
  const [at, setAt] = useState<MenuAt | null>(null);
  const [dialog, setDialog] = useState<"fix" | "edit" | "order" | "collection" | "history" | "recorded" | null>(null);
  const [playlistTracks, setPlaylistTracks] = useState<number[] | null>(null);
  const audio = useAudio();
  const albumSongs = async () => (await api.songs(title.library_id, { title: title.id, sort: "track", limit: 1000 })).songs;
  const queueAlbum = async (how: "next" | "end" | "playlist") => {
    try {
      const songs = await albumSongs();
      if (!songs.length) return toast("No songs you can play here.", true);
      if (how === "playlist") return setPlaylistTracks(songs.map((x) => x.track_id));
      if (how === "next") audio.playNext(songs.map(songItem));
      else audio.addToQueue(songs.map(songItem));
      toast(how === "next" ? `${title.name} plays next.` : `${title.name} is in the queue.`);
    } catch (e) {
      toast((e as Error).message, true);
    }
  };
  const href = `/libraries/${title.library_id}/titles/${title.id}`;

  const reload = async () => {
    try {
      onChanged?.(await api.title(title.id));
    } catch {
      // The page shows what it had; the next load corrects it.
    }
  };

  // A change to the person's own marks: the server answers the title as it is now.
  const mark = async (run: () => Promise<Title>, done: string) => {
    try {
      const t = await run();
      toast(done);
      onChanged?.(t);
    } catch (e) {
      toast((e as Error).message, true);
    }
  };

  const act = {
    play: () => navigate(`${href}?play=1`),
    open: () => navigate(href),
    report: () => navigate(href),
    fixMatch: () => setDialog("fix"),
    episodeOrder: () => setDialog("order"),
    addToCollection: () => setDialog("collection"),
    edit: () => setDialog("edit"),
    editRecorded: () => setDialog("recorded"),
    history: () => setDialog("history"),
    playNext: () => queueAlbum("next"),
    addToQueue: () => queueAlbum("end"),
    addToPlaylist: () => queueAlbum("playlist"),
    artist: () => navigate(`/libraries/${title.library_id}/artists/${encodeURIComponent(title.artist ?? "")}`),
    setWatched: (watched: boolean) =>
      mark(() => api.setWatched(title.id, watched), watchedToast(title, watched)),
    setWatchlist: (on: boolean) =>
      mark(() => api.setWatchlist(title.id, on), on ? `${title.name} is on your watchlist.` : `${title.name} is off your watchlist.`),
    removeFromContinue: () =>
      mark(() => api.removeFromContinue(title.id), `${title.name} is out of Continue. Playing it again brings it back.`),
    refresh: async () => {
      toast(`Matching ${title.name} with ${matchSource(titleKind(title))}…`);
      try {
        const r = await api.refreshMatch(title.id);
        if (r.error) toast(`Matching ${title.name} failed: ${r.error}`, true);
        else if (r.matched) toast(`${title.name} is matched again.`);
        else toast(`${r.messages[0] ?? "No match"}. It keeps its match; try Fix match.`, true);
        await reload();
      } catch (e) {
        toast((e as Error).message, true);
      }
    },
    lock: async () => {
      try {
        await api.setLocks(title.id, { locked: !title.locked, fields: title.locked_fields ?? [] });
        toast(title.locked ? `${title.name} is unlocked.` : `${title.name} is locked: nothing changes it automatically.`);
        await reload();
      } catch (e) {
        toast((e as Error).message, true);
      }
    },
  };

  const who = useOptionalProfile();
  const items = titleMenuItems(title, act, { ...opts, canEdit: canEditLibrary(who, title.library_id), admin: !who || who.profile.is_admin });

  return {
    onContextMenu: (e: ReactMouseEvent) => {
      e.preventDefault();
      setAt({ x: e.clientX, y: e.clientY });
    },
    openFrom: (el: HTMLElement) => {
      const r = el.getBoundingClientRect();
      // Below the button, or above it when there's no room below.
      setAt({ x: r.left, y: r.bottom + 4, above: r.top - 4 });
    },
    open: at !== null,
    node: (
      <>
        {at ? <Menu items={items} at={at} label={`Actions for ${title.name}`} onClose={() => setAt(null)} /> : null}
        {dialog === "fix" ? <FixMatchDialog title={title} onClose={() => setDialog(null)} onMatched={reload} /> : null}
        {dialog === "recorded" ? <VideoEditDialog titles={[title]} onClose={() => setDialog(null)} onSaved={reload} /> : null}
        {dialog === "edit" ? <EditTitleDialog title={title} onClose={() => setDialog(null)} onSaved={reload} /> : null}
        {dialog === "order" ? <EpisodeOrderDialog title={title} onClose={() => setDialog(null)} onChanged={reload} /> : null}
        {dialog === "collection" ? <AddToCollectionDialog title={title} onClose={() => setDialog(null)} /> : null}
        {dialog === "history" ? <PlayHistoryDialog title={title} onClose={() => setDialog(null)} /> : null}
        {playlistTracks ? <AddToPlaylistDialog trackIds={playlistTracks} what={title.name} onClose={() => setPlaylistTracks(null)} /> : null}
      </>
    ),
  };
}

/** Where a menu opens: a point, and for a button the edge above it. */
type MenuAt = { x: number; y: number; above?: number };

/** A context menu at a point, kept inside the window. */
export function Menu({ items, at, label, onClose }: { items: MenuItem[]; at: MenuAt; label: string; onClose: () => void }) {
  const box = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState<{ x: number; y: number; maxHeight?: number }>(at);

  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    const r = el.getBoundingClientRect();
    const x = Math.max(8, Math.min(at.x, window.innerWidth - r.width - 8));
    const below = window.innerHeight - 8 - at.y;
    if (at.above === undefined) {
      // A right-click: below the pointer, moved up as far as it needs.
      setPos({ x, y: r.height > below ? Math.max(8, window.innerHeight - 8 - r.height) : at.y });
    } else {
      // From a button: never over it. Below if it fits, else above if it
      // fits, else the roomier side, scrolling.
      const above = at.above - 8;
      if (r.height <= below) setPos({ x, y: at.y });
      else if (r.height <= above) setPos({ x, y: at.above - r.height });
      else if (below >= above) setPos({ x, y: at.y, maxHeight: below });
      else setPos({ x, y: 8, maxHeight: above });
    }
    el.querySelector<HTMLElement>("[role=menuitem]:not([aria-disabled=true])")?.focus();
  }, [at]);

  useEffect(() => {
    const close = (e: Event) => {
      if (e.type === "keydown" && (e as KeyboardEvent).key !== "Escape") return;
      if (e.type === "mousedown" && box.current?.contains(e.target as Node)) return;
      onClose();
    };
    // Scrolling the page closes the menu (it would be left behind), but
    // scrolling the menu itself doesn't; nor does a wheel over it, which
    // never reaches the page.
    const onScroll = (e: Event) => {
      if (box.current && e.target instanceof Node && box.current.contains(e.target)) return;
      onClose();
    };
    const onWheel = (e: WheelEvent) => {
      const el = box.current;
      if (!el || !(e.target instanceof Node) || !el.contains(e.target)) return;
      const atTop = el.scrollTop <= 0 && e.deltaY < 0;
      const atEnd = el.scrollTop + el.clientHeight >= el.scrollHeight - 1 && e.deltaY > 0;
      if (atTop || atEnd) e.preventDefault();
    };
    document.addEventListener("mousedown", close, true);
    document.addEventListener("keydown", close, true);
    window.addEventListener("scroll", onScroll, true);
    window.addEventListener("wheel", onWheel, { capture: true, passive: false });
    window.addEventListener("resize", onClose);
    window.addEventListener("blur", onClose);
    return () => {
      document.removeEventListener("mousedown", close, true);
      document.removeEventListener("keydown", close, true);
      window.removeEventListener("scroll", onScroll, true);
      window.removeEventListener("wheel", onWheel, true);
      window.removeEventListener("resize", onClose);
      window.removeEventListener("blur", onClose);
    };
  }, [onClose]);

  const onKey = (e: ReactKeyboardEvent) => {
    const all = [...(box.current?.querySelectorAll<HTMLElement>("[role=menuitem]") ?? [])];
    const i = all.indexOf(document.activeElement as HTMLElement);
    const go = (n: number) => {
      e.preventDefault();
      all[(n + all.length) % all.length]?.focus();
    };
    if (e.key === "ArrowDown") go(i + 1);
    else if (e.key === "ArrowUp") go(i - 1);
    else if (e.key === "Home") go(0);
    else if (e.key === "End") go(all.length - 1);
    else if (e.key === "Tab") onClose();
  };

  return createPortal(
    <div
      ref={box}
      className="cv-menu"
      role="menu"
      aria-label={label}
      style={{ left: pos.x, top: pos.y, maxHeight: pos.maxHeight }}
      onKeyDown={onKey}
      onContextMenu={(e) => e.preventDefault()}
    >
      {items.map((it) =>
        it.kind === "divider" ? (
          <div key={it.id} className="cv-menu__divider" role="separator" />
        ) : (
          <button
            key={it.id}
            type="button"
            role="menuitem"
            className={`cv-menu__item${it.danger ? " is-danger" : ""}${it.soon ? " is-soon" : ""}`}
            aria-disabled={it.soon || undefined}
            tabIndex={-1}
            title={it.soon ? "Not built yet" : undefined}
            onClick={() => {
              if (it.soon) {
                toast(`${it.label.replace(/…$/, "")} isn't built yet.`);
                onClose();
                return;
              }
              onClose();
              it.run?.();
            }}
          >
            <span>{it.label}</span>
            {it.soon ? <span className="cv-menu__soon">Soon</span> : null}
          </button>
        ),
      )}
    </div>,
    portalRoot(),
  );
}

/** A "More" button that opens a title's menu, for its own page. */
export function TitleMoreButton({ title, onChanged }: { title: Title; onChanged: (t: Title) => void }) {
  const menu = useTitleMenu(title, onChanged, { onTitlePage: true });
  const button = useRef<HTMLButtonElement>(null);
  return (
    <>
      <button
        ref={button}
        type="button"
        className="cv-btn cv-btn--small"
        aria-haspopup="menu"
        aria-expanded={menu.open}
        onClick={() => button.current && menu.openFrom(button.current)}
      >
        More…
      </button>
      {menu.node}
    </>
  );
}
