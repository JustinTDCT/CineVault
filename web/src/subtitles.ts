// Subtitles in the player (SUB-01, SUB-04, SUB-06, SUB-07): which track to
// start with, how they look, and their timing. The server names the tracks
// ("English · SDH") and turns text tracks into WebVTT; picture tracks are
// burned into a converted stream.

export interface SubtitleTrack {
  id: string;
  label: string;
  language?: string;
  codec: string;
  /** Text tracks show as WebVTT; picture tracks are burned in. */
  text: boolean;
  forced?: boolean;
  default?: boolean;
  sdh?: boolean;
  commentary?: boolean;
  external?: boolean;
  /** Downloaded through Settings → Subtitles; download_id removes it. */
  downloaded?: boolean;
  download_id?: number;
}

/** What this browser remembers: the language last chosen ("" for off). */
export interface SubtitlePref {
  language: string;
  sdh: boolean;
}

export interface SubtitleStyle {
  size: "small" | "medium" | "large" | "huge";
  colour: "white" | "yellow";
  background: "outline" | "box" | "solid";
}

export const DEFAULT_STYLE: SubtitleStyle = { size: "medium", colour: "white", background: "outline" };

export const SIZE_LABEL: Record<SubtitleStyle["size"], string> = { small: "Small", medium: "Medium", large: "Large", huge: "Huge" };
export const COLOUR_LABEL: Record<SubtitleStyle["colour"], string> = { white: "White", yellow: "Yellow" };
export const BACKGROUND_LABEL: Record<SubtitleStyle["background"], string> = { outline: "Outline", box: "See-through box", solid: "Black box" };

/** The track to start with: the remembered language (SDH or not as last
 *  time, ordinary over forced and commentary), else a track the file marks
 *  default and forced (foreign dialogue), else none. */
export function pickInitial(tracks: SubtitleTrack[], pref: SubtitlePref | null): SubtitleTrack | undefined {
  if (pref?.language) {
    const same = tracks.filter((t) => t.language === pref.language && !t.commentary);
    const score = (t: SubtitleTrack) => (t.forced ? 2 : 0) + (!!t.sdh !== pref.sdh ? 1 : 0) + (t.text ? 0 : 0.5);
    const best = [...same].sort((a, b) => score(a) - score(b))[0];
    if (best) return best;
  }
  if (pref && pref.language === "") return undefined;
  return tracks.find((t) => t.forced && t.default);
}

/** What to remember when a track is chosen (or none). */
export function prefFor(t: SubtitleTrack | undefined): SubtitlePref {
  return { language: t?.language ?? "", sdh: !!t?.sdh };
}

/** The ::cue rules for a style. */
export function cueCSS(s: SubtitleStyle, selector = ".player-video"): string {
  const size = { small: "70%", medium: "100%", large: "135%", huge: "175%" }[s.size];
  const colour = s.colour === "yellow" ? "#ffe24a" : "#fff";
  const bg =
    s.background === "solid"
      ? "background-color: #000; text-shadow: none;"
      : s.background === "box"
        ? "background-color: rgba(0, 0, 0, 0.6); text-shadow: none;"
        : "background-color: transparent; text-shadow: 0 0 3px #000, 0 0 3px #000, 1px 1px 2px #000;";
  return `${selector}::cue { font-size: ${size}; color: ${colour}; ${bg} }`;
}

/** "+1.5 s", "−0.5 s", "On time". */
export function offsetLabel(seconds: number): string {
  if (Math.abs(seconds) < 0.001) return "On time";
  const n = Math.abs(seconds).toFixed(1).replace(/\.0$/, "");
  return `${seconds > 0 ? "+" : "−"}${n} s`;
}

/** Reads a stored value, or the fallback when it's missing or unreadable. */
export function readStored<T>(key: string, fallback: T): T {
  try {
    const v = localStorage.getItem(key);
    return v ? { ...fallback, ...JSON.parse(v) } : fallback;
  } catch {
    return fallback;
  }
}

export function store(key: string, value: unknown) {
  try {
    localStorage.setItem(key, JSON.stringify(value));
  } catch {
    /* storage may be off; the choice just isn't remembered */
  }
}

export const PREF_KEY = "cv-subtitles";
export const STYLE_KEY = "cv-subtitle-style";
