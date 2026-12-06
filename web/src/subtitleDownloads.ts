// Subtitle downloads through the CineVault Cache (Subtitle downloads spec):
// Settings → Subtitles, each library's languages, and Find subtitles….

export interface SubtitleSettings {
  /** Wanted languages, in order (ISO 639-2). */
  languages: string[];
  auto: boolean;
  sdh: "prefer" | "avoid" | "either";
  forced: boolean;
  sync: boolean;
}

export interface SubtitleLanguage {
  code: string;
  name: string;
}

export interface SubtitleCounts {
  downloaded: number;
  downloaded_today: number;
  waiting: number;
  gave_up: number;
  to_check: number;
}

export interface SubtitleWorker {
  last_run?: string;
  last_error?: string;
  downloaded: number;
  current?: string;
  waiting?: string;
  paused_until?: string;
}

export interface SubtitleSettingsView {
  settings: SubtitleSettings;
  subscribed: boolean;
  provider: string;
  counts?: SubtitleCounts;
  worker?: SubtitleWorker;
  languages: SubtitleLanguage[];
}

/** A search result scored for one file. */
export interface ScoredSubtitle {
  id: string;
  provider: string;
  language: string;
  release?: string;
  hash_match?: boolean;
  fps?: number;
  sdh?: boolean;
  forced?: boolean;
  machine_translated?: boolean;
  ai_translated?: boolean;
  trusted?: boolean;
  downloads?: number;
  uploaded?: string;
  format: string;
  stored?: boolean;
  score: number;
  reasons: string[];
}

export const SDH_LABEL: Record<SubtitleSettings["sdh"], string> = {
  either: "Either",
  prefer: "Prefer SDH",
  avoid: "Avoid SDH",
};

/** "English, Japanese" for a list of codes. */
export function languageNames(codes: string[], all: SubtitleLanguage[]): string {
  return codes.map((c) => all.find((l) => l.code === c)?.name ?? c.toUpperCase()).join(", ");
}

/** A score in words: how sure the match is. */
export function matchLabel(r: ScoredSubtitle): string {
  if (r.hash_match) return "Exact match";
  if (r.score >= 60) return "Good match";
  if (r.score >= 20) return "Same film";
  return "Weak match";
}

/** The line under a result: what it says about itself. */
export function resultFacts(r: ScoredSubtitle): string {
  const bits = [];
  if (r.sdh) bits.push("SDH");
  if (r.forced) bits.push("Forced");
  if (r.downloads) bits.push(`${r.downloads.toLocaleString()} downloads`);
  if (r.uploaded) bits.push(`uploaded ${r.uploaded.slice(0, 4)}`);
  return bits.join(" · ");
}
