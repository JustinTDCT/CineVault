import { createContext, useContext } from "react";
import { api, type Channel, type ChannelEntry, type ChannelOrder, type ChannelRules, type ChannelsList, type Library } from "./api";
import { episodeCode, formatRuntime } from "./format";

// Channels (Channels spec): labels, the Guide's layout, and the app-wide list.

export const ORDER_LABEL: Record<ChannelOrder, string> = {
  shuffle: "Shuffle",
  release: "Release order",
  episodes: "Shows in episode order",
  rotate: "Rotate shows (next episode of each in turn)",
};

/** Library kinds a channel can play. */
export function channelLibraries(libs: Library[]): Library[] {
  return libs.filter((l) => ["movie", "tv", "musicvideo", "music"].includes(l.media_type));
}

/** A new channel's rules: everything in the libraries given, shuffled. */
export function emptyRules(libraries: number[] = []): ChannelRules {
  return { groups: [{ libraries }], order: "shuffle" };
}

/** What's on, in one line: "Alien (1979)", "3 Body Problem · S1 E2 · Red Coast", "Take On Me · a-ha". */
export function entryTitle(e: ChannelEntry): string {
  if (e.media_type === "tv" && e.episode) {
    return [e.title, episodeCode(e.season ?? 0, e.episode), e.episode_name].filter(Boolean).join(" · ");
  }
  if (e.media_type === "music") return [e.song || e.title, e.artist].filter(Boolean).join(" · ");
  if (e.media_type === "musicvideo") return [e.title, e.artist].filter(Boolean).join(" · ");
  return e.year ? `${e.title} (${e.year})` : e.title;
}

/** "9:30 PM" in the browser's own style. */
export function clock(iso: string | Date): string {
  const d = typeof iso === "string" ? new Date(iso) : iso;
  return d.toLocaleTimeString(undefined, { hour: "numeric", minute: "2-digit" });
}

/** When an entry ends. */
export function entryEnd(e: ChannelEntry): Date {
  return new Date(new Date(e.start).getTime() + e.seconds * 1000);
}

/** "12 · MTV". */
export function channelLabel(c: Pick<Channel, "number" | "name">): string {
  return `${c.number} · ${c.name}`;
}

/** Letters for a channel with no logo: "MTV", "80s", "CN". */
export function channelLetters(name: string): string {
  const words = name.trim().split(/\s+/).filter(Boolean);
  if (words.length === 1) return words[0].slice(0, 4).toUpperCase();
  return words
    .slice(0, 3)
    .map((w) => w[0])
    .join("")
    .toUpperCase();
}

/** Who a channel is for, in words. */
export function scopeLabel(c: Pick<Channel, "scope" | "share_with" | "picks" | "mine" | "owner_name" | "added">): string {
  if (c.scope === "server") return "For everyone on this server";
  if (c.added) return `Added from ${c.owner_name || "someone"}`;
  if (c.scope === "shared") return c.share_with === "picked" ? `Shared with ${c.picks.length} ${c.picks.length === 1 ? "person" : "people"}` : "Shared with everyone";
  return "Just for you";
}

/** "Music videos · 1980–1989 · Shuffle · up to PG". */
export function rulesSummary(r: ChannelRules, libs: Library[]): string {
  const groups = r.groups.map((g) => {
    const names = g.libraries.map((id) => libs.find((l) => l.id === id)?.name ?? "a library").join(" + ");
    const years = g.year_from || g.year_to ? `${g.year_from ?? "…"}–${g.year_to ?? "…"}` : "";
    const genres = g.genres?.length ? g.genres.join(", ") : "";
    const length = g.min_minutes || g.max_minutes ? `${g.min_minutes ?? 0}–${g.max_minutes ?? "∞"} min` : "";
    return [names, genres, years, length].filter(Boolean).join(" · ");
  });
  const parts = [groups.join(" or "), ORDER_LABEL[r.order].split(" (")[0]];
  if (r.rated_up_to) parts.push(`up to ${r.rated_up_to}${r.include_unrated ? " (and unrated)" : ""}`);
  return parts.join(" · ");
}

/** "214 items · 13 h 20 min". */
export function sizeLine(c: { item_count?: number; items?: number; total_seconds?: number; seconds?: number }): string {
  const n = c.item_count ?? c.items ?? 0;
  const s = c.total_seconds ?? c.seconds ?? 0;
  if (!n) return "Nothing matches yet";
  return `${n} ${n === 1 ? "item" : "items"} · ${formatRuntime(s) || "under a minute"}`;
}

/** A Guide block: where an entry sits in the window, as percentages. */
export function guideBlock(e: ChannelEntry, from: Date, hours: number): { left: number; width: number } {
  const span = hours * 3600_000;
  const start = Math.max(new Date(e.start).getTime(), from.getTime());
  const end = Math.min(entryEnd(e).getTime(), from.getTime() + span);
  return { left: ((start - from.getTime()) / span) * 100, width: Math.max(0, ((end - start) / span) * 100) };
}

/** The channels either side, for up and down in the player. */
export function neighbours(list: Channel[], id: number): { up?: Channel; down?: Channel } {
  const i = list.findIndex((c) => c.id === id);
  if (i < 0 || list.length < 2) return {};
  return { up: list[(i + 1) % list.length], down: list[(i - 1 + list.length) % list.length] };
}

/** The app's channels, and a way to read them again after a change. */
export const ChannelsContext = createContext<{ list: ChannelsList | null; reload: () => void }>({ list: null, reload: () => {} });
export const useChannels = () => useContext(ChannelsContext);

/** Whether the side menu's Channels group is open: per profile, in this browser (open by default). */
export function navOpenKey(profileId: number | undefined): string {
  return profileId ? `cv-nav-channels-${profileId}` : "cv-nav-channels";
}
export function readNavOpen(key: string, storage: Pick<Storage, "getItem"> | undefined = safeStorage()): boolean {
  try {
    return storage?.getItem(key) !== "closed";
  } catch {
    return true;
  }
}
export function storeNavOpen(key: string, open: boolean, storage: Pick<Storage, "setItem" | "removeItem"> | undefined = safeStorage()) {
  try {
    if (open) storage?.removeItem(key);
    else storage?.setItem(key, "closed");
  } catch {
    /* not remembered */
  }
}
function safeStorage(): Storage | undefined {
  try {
    return typeof localStorage === "undefined" ? undefined : localStorage;
  } catch {
    return undefined;
  }
}

/** Pin or unpin a channel, saying so. */
export async function togglePin(c: Pick<Channel, "id" | "name" | "pinned">, reload: () => void, say: (msg: string, error?: boolean) => void) {
  try {
    await api.pinChannel(c.id, !c.pinned);
    say(c.pinned ? `${c.name} is off your side menu.` : `${c.name} is pinned to your side menu.`);
    reload();
  } catch (e) {
    say((e as Error).message, true);
  }
}
