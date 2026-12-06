import type { Play, Title } from "./api";
import { episodeCode, formatRuntime } from "./format";

// A person's marks on titles (task 3): watched, the watchlist, Remove from
// Continue, play history, and the player's speed.

/** Titles that read rather than play are "finished". */
function reads(t: Pick<Title, "media_type">): boolean {
  return t.media_type === "book" || t.media_type === "comic" || t.media_type === "audiobook";
}

/** Whether a title takes watched marks and a watchlist place (albums don't). */
export function markable(t: Pick<Title, "media_type">): boolean {
  return t.media_type !== "music" && t.media_type !== "picture";
}

/**
 * The menu's watched lines: "Mark as watched" while there's something left
 * to watch, "Mark as unwatched" once anything is. A show part way through
 * has both.
 */
export function watchedActions(t: Pick<Title, "media_type" | "watched" | "watched_episodes">): { mark?: string; unmark?: string } {
  if (!markable(t)) return {};
  const r = reads(t);
  const some = t.media_type === "tv" ? (t.watched_episodes ?? 0) > 0 : !!t.watched;
  return {
    mark: t.watched ? undefined : r ? "Mark as finished" : "Mark as watched",
    unmark: some ? (r ? "Mark as not finished" : "Mark as unwatched") : undefined,
  };
}

/** What a toast says after a mark. */
export function watchedToast(t: Pick<Title, "name" | "media_type">, watched: boolean): string {
  const r = reads(t);
  if (watched) return `${t.name} is marked ${r ? "finished" : "watched"}.`;
  return `${t.name} is marked ${r ? "not finished" : "unwatched"}.`;
}

/** "3 of 8 watched" for a show part way through; "" otherwise. */
export function episodesWatched(t: Pick<Title, "media_type" | "watched_episodes" | "episode_count" | "watched">): string {
  if (t.media_type !== "tv" || t.watched || !t.watched_episodes || !t.episode_count) return "";
  return `${t.watched_episodes} of ${t.episode_count} watched`;
}

/** What was played: "S1 E3 · Countdown", or an edition such as "Director's Cut". */
export function playWhat(p: Play): string {
  if (p.episode_number) return [episodeCode(p.season_number ?? 0, p.episode_number), p.episode_name].filter(Boolean).join(" · ");
  return p.media_type === "movie" ? (p.edition ?? "") : "";
}

/** How long a sitting was: "45 min", "Under a minute". */
export function playLength(p: Pick<Play, "seconds">): string {
  if (p.seconds < 60) return "Under a minute";
  return formatRuntime(p.seconds);
}

/** When a sitting was, as a date and time in the browser's own style. */
export function playWhen(p: Pick<Play, "last_at">): string {
  const d = new Date(p.last_at);
  if (Number.isNaN(d.getTime())) return "";
  return d.toLocaleString(undefined, { day: "numeric", month: "short", year: "numeric", hour: "numeric", minute: "2-digit" });
}

/** Who watched: the name, and "guest" for a guest. */
export function playWho(p: Pick<Play, "viewer_name" | "source">): string {
  return p.source === "guest" ? `${p.viewer_name} (guest)` : p.viewer_name;
}

/** The player's speeds. */
export const SPEEDS = [0.5, 0.75, 1, 1.25, 1.5, 1.75, 2] as const;

/** "1×", "1.25×". */
export function speedLabel(s: number): string {
  return `${s}×`;
}

/** Where the speed is kept: per profile, in this browser. */
export function speedKey(profileId: number | undefined): string {
  return profileId ? `cv-speed-${profileId}` : "cv-speed";
}

/** The remembered speed, or 1; anything not on the list goes back to 1. */
export function readSpeed(key: string, storage: Pick<Storage, "getItem"> | undefined = safeStorage()): number {
  try {
    const n = Number(storage?.getItem(key));
    return (SPEEDS as readonly number[]).includes(n) ? n : 1;
  } catch {
    return 1;
  }
}

export function storeSpeed(key: string, s: number, storage: Pick<Storage, "setItem" | "removeItem"> | undefined = safeStorage()) {
  try {
    if (s === 1) storage?.removeItem(key);
    else storage?.setItem(key, String(s));
  } catch {
    /* storage may be off; the speed just isn't remembered */
  }
}

/** The next speed up or down the list, for the keyboard (> and <). */
export function stepSpeed(s: number, by: 1 | -1): number {
  const list = SPEEDS as readonly number[];
  const i = list.indexOf(s);
  const at = i < 0 ? list.indexOf(1) : i;
  return list[Math.max(0, Math.min(list.length - 1, at + by))];
}

function safeStorage(): Storage | undefined {
  try {
    return typeof localStorage === "undefined" ? undefined : localStorage;
  } catch {
    return undefined;
  }
}
