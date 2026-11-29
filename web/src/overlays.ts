// Poster overlays: what each library draws on its posters, Plex-style ("4K
// HDR", "DIRECTOR'S CUT", ratings down the side). A layout puts overlays in
// eight spots; each overlay has items a person switches on or off. The
// server keeps the layout (internal/overlay); this file says what each
// overlay shows and reads it from a title.

import type { Title } from "./api";
import { bestResolution, formatRuntime, ownedEditions } from "./format";

export const SPOTS = ["top_left", "top", "top_right", "left", "right", "bottom_left", "bottom", "bottom_right"] as const;
export type Spot = (typeof SPOTS)[number];

export const SPOT_LABELS: Record<Spot, string> = {
  top_left: "Top left",
  top: "Top",
  top_right: "Top right",
  left: "Left",
  right: "Right",
  bottom_left: "Bottom left",
  bottom: "Bottom",
  bottom_right: "Bottom right",
};

export type OverlayType = "ratings" | "content_rating" | "quality" | "audio" | "edition" | "year" | "runtime" | "new" | "cache" | "series" | "tracks";

export interface OverlayItem {
  type: OverlayType;
  options?: Record<string, boolean>;
}

/** A spot's overlays, top to bottom. */
export type Layout = Partial<Record<Spot, OverlayItem[]>>;

interface OverlayDef {
  type: OverlayType;
  label: string;
  note: string;
  /** The kinds of library it fits. */
  kinds: string[];
  /** Its switches; soon ones have no data yet. */
  items: { id: string; label: string; on: boolean; soon?: boolean }[];
}

const VIDEO = ["movie", "tv", "musicvideo"];
const ALL = ["movie", "tv", "musicvideo", "music", "book", "audiobook", "comic"];

export const OVERLAYS: OverlayDef[] = [
  {
    type: "ratings",
    label: "Ratings",
    note: "Scores stacked as tiles.",
    kinds: ["movie", "tv"],
    items: [
      { id: "tmdb", label: "TMDb", on: true },
      { id: "imdb", label: "IMDb", on: false, soon: true },
      { id: "rotten_tomatoes", label: "Rotten Tomatoes", on: false, soon: true },
      { id: "audience", label: "Audience score", on: false, soon: true },
    ],
  },
  {
    type: "content_rating",
    label: "Age rating",
    note: "R, TV-MA or 15: the rating for the region in Settings → General.",
    kinds: ["movie", "tv"],
    items: [],
  },
  {
    type: "quality",
    label: "Video quality",
    note: "The best file's resolution, HDR and codec: 4K HDR.",
    kinds: VIDEO,
    items: [
      { id: "resolution", label: "Resolution", on: true },
      { id: "only_4k", label: "Only show 4K", on: false },
      { id: "hdr", label: "HDR / Dolby Vision", on: true },
      { id: "codec", label: "Video codec", on: false },
    ],
  },
  {
    type: "audio",
    label: "Audio",
    note: "The best file's sound: TrueHD 7.1.",
    kinds: [...VIDEO, "music"],
    items: [
      { id: "codec", label: "Codec", on: true },
      { id: "channels", label: "Channels", on: true },
    ],
  },
  {
    type: "edition",
    label: "Edition",
    note: "Which cut you have, or how many.",
    kinds: ["movie", "tv", "music"],
    items: [
      { id: "name", label: "Edition name (when it isn't the usual one)", on: true },
      { id: "count", label: "Number of editions (when you have several)", on: true },
    ],
  },
  { type: "year", label: "Year", note: "The release year.", kinds: ALL, items: [] },
  { type: "runtime", label: "Running time", note: "1 h 57 min.", kinds: ["movie", "musicvideo", "audiobook"], items: [] },
  { type: "new", label: "New", note: "On titles added in the last two weeks.", kinds: ALL, items: [] },
  {
    type: "cache",
    label: "CineVault Cache",
    note: "Whether the cache verified this title's editions.",
    kinds: ALL,
    items: [
      { id: "verified", label: "Verified", on: true },
      { id: "researching", label: "Being researched", on: false },
    ],
  },
  { type: "series", label: "Series number", note: "Book 3 of a series.", kinds: ["book", "audiobook"], items: [] },
  { type: "tracks", label: "Count", note: "Tracks on an album, issues in a series, episodes of a show.", kinds: ["music", "comic", "tv"], items: [] },
];

export function overlayDef(type: OverlayType): OverlayDef | undefined {
  return OVERLAYS.find((o) => o.type === type);
}

/** The overlays a kind of library can use. */
export function overlaysFor(mediaType: string): OverlayDef[] {
  return OVERLAYS.filter((o) => o.kinds.includes(mediaType));
}

/** An overlay with its switches at their defaults. */
export function newItem(type: OverlayType): OverlayItem {
  const def = overlayDef(type);
  return { type, options: Object.fromEntries((def?.items ?? []).map((i) => [i.id, i.on])) };
}

/** What a library shows before anyone designs it: close to what cards
 *  showed before, plus ratings for films and shows. */
export function defaultLayout(mediaType: string): Layout {
  switch (mediaType) {
    case "movie":
      return { top_left: [newItem("content_rating")], bottom_left: [newItem("quality"), newItem("edition")], right: [newItem("ratings")] };
    case "tv":
      return { top_left: [newItem("content_rating")], bottom_left: [newItem("quality")], right: [newItem("ratings")] };
    case "musicvideo":
      return { bottom_left: [{ type: "quality", options: { resolution: true, only_4k: true, hdr: true } }] };
    case "music":
      return { bottom_left: [{ type: "edition", options: { name: false, count: true } }] };
  }
  return {};
}

/** The layout to draw for a library: its own, or the default. */
export function layoutOf(lib: { media_type: string; poster_overlays?: Layout | null } | undefined, mediaType: string): Layout {
  return lib?.poster_overlays ?? defaultLayout(mediaType);
}

/** One thing to draw: a pill of text, or a rating tile. */
export type Piece =
  | { kind: "pill"; text: string; tone?: "hdr" | "new" | "good" | "plain" | "cert" }
  | { kind: "rating"; source: string; value: string };

const on = (it: OverlayItem, id: string) => it.options?.[id] ?? overlayDef(it.type)?.items.find((i) => i.id === id)?.on ?? false;

function bestVersion(t: Title) {
  let best: Title["editions"][number]["versions"][number] | undefined;
  for (const e of t.editions) for (const v of e.versions) if (!v.missing && (!best || (v.height ?? 0) > (best.height ?? 0))) best = v;
  return best;
}

const CODECS: Record<string, string> = { hevc: "HEVC", h265: "HEVC", av1: "AV1", h264: "H.264", avc: "H.264", vp9: "VP9", mpeg2video: "MPEG-2" };
const AUDIO: Record<string, string> = {
  truehd: "TrueHD", dts: "DTS", "dts-hd": "DTS-HD", eac3: "Dolby Digital+", ac3: "Dolby Digital", aac: "AAC", flac: "FLAC", opus: "Opus", mp3: "MP3", alac: "ALAC", pcm_s16le: "PCM", pcm_s24le: "PCM",
};

function channels(n?: number): string {
  if (!n) return "";
  if (n === 1) return "Mono";
  if (n === 2) return "Stereo";
  if (n === 6) return "5.1";
  if (n === 8) return "7.1";
  return `${n} ch`;
}

/** What an overlay shows for a title; nothing when it has nothing to say. */
export function overlayPieces(t: Title, it: OverlayItem, now = new Date()): Piece[] {
  switch (it.type) {
    case "ratings": {
      const out: Piece[] = [];
      if (on(it, "tmdb") && t.rating) out.push({ kind: "rating", source: "TMDb", value: `${Math.round(t.rating * 10)}%` });
      return out;
    }
    case "content_rating":
      return t.content_rating ? [{ kind: "pill", text: t.content_rating, tone: "cert" }] : [];
    case "quality": {
      const res = bestResolution(t);
      const v = bestVersion(t);
      if (on(it, "only_4k") && res !== "4K") return [];
      const parts: string[] = [];
      if (on(it, "resolution") && res) parts.push(res);
      const hdr = on(it, "hdr") && v?.hdr ? (/dolby|dv/i.test(v.hdr) ? "DV" : "HDR") : "";
      const codec = on(it, "codec") && v?.video_codec ? (CODECS[v.video_codec.toLowerCase()] ?? v.video_codec.toUpperCase()) : "";
      if (!parts.length && !hdr && !codec) return [];
      const out: Piece[] = [];
      if (parts.length || hdr) out.push({ kind: "pill", text: [...parts, hdr].filter(Boolean).join(" "), tone: hdr ? "hdr" : "plain" });
      if (codec) out.push({ kind: "pill", text: codec });
      return out;
    }
    case "audio": {
      const v = bestVersion(t);
      if (!v) return [];
      const text = [on(it, "codec") && v.audio_codec ? (AUDIO[v.audio_codec.toLowerCase()] ?? v.audio_codec.toUpperCase()) : "", on(it, "channels") ? channels(v.audio_channels) : ""]
        .filter(Boolean)
        .join(" ");
      return text ? [{ kind: "pill", text }] : [];
    }
    case "edition": {
      const owned = ownedEditions(t);
      if (owned.length > 1) return on(it, "count") ? [{ kind: "pill", text: `${owned.length} editions` }] : [];
      const e = owned[0];
      const usual = ["theatrical", "broadcast", "original", "unabridged", "standard", "official_video"];
      if (on(it, "name") && e && !usual.includes(e.edition_type_id)) return [{ kind: "pill", text: (e.cache?.display_name || e.display_name).toUpperCase() }];
      return [];
    }
    case "year":
      return t.year ? [{ kind: "pill", text: String(t.year) }] : [];
    case "runtime": {
      const r = t.runtime_minutes ? t.runtime_minutes * 60 : (bestVersion(t)?.duration_seconds ?? 0);
      return r ? [{ kind: "pill", text: formatRuntime(r) }] : [];
    }
    case "new": {
      const added = t.added_at ? new Date(t.added_at).getTime() : 0;
      return added && now.getTime() - added < 14 * 86400_000 ? [{ kind: "pill", text: "NEW", tone: "new" }] : [];
    }
    case "cache":
      if (on(it, "verified") && t.cache_state === "cached" && !t.cache_withdrawn) return [{ kind: "pill", text: "✓ Verified", tone: "good" }];
      if (on(it, "researching") && t.cache_state === "pending") return [{ kind: "pill", text: "Researching" }];
      return [];
    case "series":
      return t.series_index ? [{ kind: "pill", text: `Book ${t.series_index}` }] : [];
    case "tracks": {
      if (t.media_type === "tv" && t.episode_count) return [{ kind: "pill", text: `${t.episode_count} ep` }];
      if (!t.track_count) return [];
      return [{ kind: "pill", text: `${t.track_count} ${t.media_type === "comic" ? (t.track_count === 1 ? "issue" : "issues") : t.track_count === 1 ? "track" : "tracks"}` }];
    }
  }
  return [];
}
