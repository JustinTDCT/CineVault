import type { Song } from "./api";

// Music (Music spec): the play queue's rules, kept apart from the player so
// they can be tested: Play next, Add to queue, shuffle that can be undone,
// repeat, and when a song counts as played.

/** What the queue holds: enough to play a file and show it. */
export interface QueueSong {
  /** Unique within the queue (the same song can be in it twice). */
  key: string;
  versionId: number;
  trackId?: number;
  title: string;
  artist: string;
  album: string;
  coverUrl?: string;
  href?: string;
  artistHref?: string;
  seconds?: number;
  /** Audiobooks: the title whose listening position is saved, the file's chapters, and where to start. */
  book?: { titleId: number; chapters: { start: number; end: number; name: string }[]; startAt?: number };
}

export type Repeat = "off" | "all" | "one";

export interface QueueState {
  items: QueueSong[];
  index: number;
  shuffle: boolean;
  /** The order before shuffling, to go back to. */
  original?: QueueSong[];
}

let counter = 0;
/** A queue key no other item has. */
export function newKey(): string {
  counter += 1;
  return `q${counter}`;
}

/** Gives items fresh keys (an item added twice is two entries). */
export function keyed<T extends Omit<QueueSong, "key"> & { key?: string }>(items: T[]): QueueSong[] {
  return items.map((it) => ({ ...it, key: newKey() }));
}

/** A song as the queue holds it. */
export function songItem(s: Song): Omit<QueueSong, "key"> {
  return {
    versionId: s.version_id,
    trackId: s.track_id,
    title: s.name,
    artist: s.artist,
    album: s.album,
    coverUrl: s.poster_url || `/api/versions/${s.version_id}/cover`,
    href: `/libraries/${s.library_id}/titles/${s.title_id}`,
    artistHref: artistPath(s.library_id, s.album_artist || s.artist),
    seconds: s.seconds,
  };
}

/** Where an artist's page is. */
export function artistPath(libraryId: number, artist: string): string | undefined {
  return artist ? `/libraries/${libraryId}/artists/${encodeURIComponent(artist)}` : undefined;
}

/** Fisher–Yates with a source of randomness (tests pass their own). */
export function shuffled<T>(xs: T[], rand: () => number = Math.random): T[] {
  const out = xs.slice();
  for (let i = out.length - 1; i > 0; i--) {
    const j = Math.floor(rand() * (i + 1));
    [out[i], out[j]] = [out[j], out[i]];
  }
  return out;
}

/** A new queue. With shuffle, the chosen song plays first and the rest
 *  come at random; with start "random" (a Shuffle button), any song may be
 *  first. */
export function startQueue(items: QueueSong[], start: number | "random", shuffle: boolean, rand: () => number = Math.random): QueueState {
  if (!items.length) return { items: [], index: 0, shuffle };
  if (!shuffle) return { items, index: start === "random" ? 0 : Math.min(Math.max(0, start), items.length - 1), shuffle: false };
  if (start === "random") return { items: shuffled(items, rand), index: 0, shuffle: true, original: items };
  const first = items[Math.min(Math.max(0, start), items.length - 1)];
  const rest = items.filter((x) => x !== first);
  return { items: [first, ...shuffled(rest, rand)], index: 0, shuffle: true, original: items };
}

/** Shuffle on: the songs after the current one are shuffled. Off: they go
 *  back to their order after the current song. */
export function setShuffle(q: QueueState, on: boolean, rand: () => number = Math.random): QueueState {
  if (on === q.shuffle) return q;
  const played = q.items.slice(0, q.index + 1);
  if (on) {
    return { items: [...played, ...shuffled(q.items.slice(q.index + 1), rand)], index: q.index, shuffle: true, original: q.items };
  }
  const original = q.original ?? q.items;
  const current = q.items[q.index];
  const at = current ? original.findIndex((x) => x.key === current.key) : -1;
  const seen = new Set(played.map((x) => x.key));
  // Songs added while shuffled (not in the original order) stay, after.
  const inOriginal = new Set(original.map((x) => x.key));
  const extra = q.items.slice(q.index + 1).filter((x) => !inOriginal.has(x.key));
  const after = original.slice(at + 1).filter((x) => !seen.has(x.key));
  const before = at > 0 ? original.slice(0, at).filter((x) => !seen.has(x.key)) : [];
  // What was skipped over before the current song stays playable, at the end.
  return { items: [...played, ...after, ...extra, ...before], index: q.index, shuffle: false };
}

/** Play next: right after the current song. */
export function playNext(q: QueueState, items: QueueSong[]): QueueState {
  if (!q.items.length) return { ...q, items, index: 0 };
  const at = q.index + 1;
  const out = [...q.items.slice(0, at), ...items, ...q.items.slice(at)];
  return { ...q, items: out, original: q.original ? [...q.original, ...items] : undefined };
}

/** Add to queue: at the end. */
export function addToQueue(q: QueueState, items: QueueSong[]): QueueState {
  if (!q.items.length) return { ...q, items, index: 0 };
  return { ...q, items: [...q.items, ...items], original: q.original ? [...q.original, ...items] : undefined };
}

/** Removes one song; the current one stays playing unless it's removed. */
export function removeAt(q: QueueState, i: number): QueueState {
  if (i < 0 || i >= q.items.length) return q;
  const gone = q.items[i];
  const items = q.items.filter((_, j) => j !== i);
  const index = i < q.index ? q.index - 1 : Math.min(q.index, Math.max(0, items.length - 1));
  return { ...q, items, index, original: q.original?.filter((x) => x.key !== gone.key) };
}

/** Moves a song; the current song keeps playing wherever it ends up. */
export function moveItem(q: QueueState, from: number, to: number): QueueState {
  if (from === to || from < 0 || to < 0 || from >= q.items.length || to >= q.items.length) return q;
  const current = q.items[q.index];
  const items = q.items.slice();
  const [it] = items.splice(from, 1);
  items.splice(to, 0, it);
  return { ...q, items, index: items.indexOf(current) };
}

/** Clears what's still to come. */
export function clearUpcoming(q: QueueState): QueueState {
  const items = q.items.slice(0, q.index + 1);
  return { ...q, items, original: q.original?.filter((x) => items.some((y) => y.key === x.key)) };
}

/** Where to go after the current song. auto: it ended by itself (repeat
 *  one plays it again). null: stop. */
export function nextIndex(q: QueueState, repeat: Repeat, auto: boolean): number | null {
  if (!q.items.length) return null;
  if (auto && repeat === "one") return q.index;
  if (q.index + 1 < q.items.length) return q.index + 1;
  return repeat === "off" ? null : 0;
}

/** Last.fm's rule: a song longer than 30 seconds counts as played after
 *  half of it, or 4 minutes. */
export function countsAsPlayed(listened: number, duration: number): boolean {
  if (!(duration > 30)) return false;
  return listened >= Math.min(duration / 2, 240);
}

/** The player's settings, remembered per person in this browser. */
export interface PlayerPrefs {
  shuffle: boolean;
  repeat: Repeat;
  /** Seconds, 0 off (1–12). */
  crossfade: number;
}

const DEFAULT_PREFS: PlayerPrefs = { shuffle: false, repeat: "off", crossfade: 0 };

export function prefsKey(profileId?: number): string {
  return `cv.player.${profileId ?? 0}`;
}

export function readPrefs(profileId?: number): PlayerPrefs {
  try {
    const raw = JSON.parse(localStorage.getItem(prefsKey(profileId)) ?? "{}") as Partial<PlayerPrefs>;
    return {
      shuffle: raw.shuffle === true,
      repeat: raw.repeat === "all" || raw.repeat === "one" ? raw.repeat : "off",
      crossfade: Number.isFinite(raw.crossfade) ? Math.min(12, Math.max(0, Math.round(raw.crossfade as number))) : 0,
    };
  } catch {
    return { ...DEFAULT_PREFS };
  }
}

export function storePrefs(p: PlayerPrefs, profileId?: number) {
  try {
    localStorage.setItem(prefsKey(profileId), JSON.stringify(p));
  } catch {
    // Private windows may refuse; the settings just aren't remembered.
  }
}

export const REPEAT_NEXT: Record<Repeat, Repeat> = { off: "all", all: "one", one: "off" };

/** A song count and running time: "12 songs · 48 min". */
export function songsSummary(n: number, seconds: number): string {
  const songs = `${n} ${n === 1 ? "song" : "songs"}`;
  if (!seconds) return songs;
  const min = Math.round(seconds / 60);
  return `${songs} · ${min >= 60 ? `${Math.floor(min / 60)} h ${min % 60} min` : `${min} min`}`;
}
