import type { Title } from "./api";
import { episodeCode, formatRuntime } from "./format";

/** How far through a title its saved progress is, from 0 to 1; undefined when unknown. */
export function progressFraction(t: Pick<Title, "media_type" | "progress">): number | undefined {
  const p = t.progress;
  if (!p) return undefined;
  if (t.media_type === "book") return Math.min(1, Math.max(0, p.position_seconds));
  if (t.media_type === "comic") {
    return p.page_count ? Math.min(1, (p.position_seconds + 1) / p.page_count) : undefined;
  }
  return p.duration_seconds ? Math.min(1, p.position_seconds / p.duration_seconds) : undefined;
}

/** Started and not finished: worth a place in "Continue". Albums don't count, nor
 *  a title the person removed from Continue (until it's played again). */
export function isInProgress(t: Pick<Title, "media_type" | "progress">): boolean {
  if (t.media_type === "music" || t.progress?.off_continue) return false;
  const f = progressFraction(t);
  if (f === undefined) return false;
  if (t.media_type === "comic") return (t.progress?.position_seconds ?? 0) > 0 && f < 1;
  return f >= 0.02 && f < 0.95;
}

/** What a "Continue" card says: "S1 E3 · 32 min left", "42% read", "Page 12 of 30". */
export function progressCaption(t: Pick<Title, "media_type" | "progress">): string {
  const p = t.progress;
  if (!p) return "";
  if (t.media_type === "book") return `${Math.round(p.position_seconds * 100)}% read`;
  if (t.media_type === "comic") return p.page_count ? `Page ${p.position_seconds + 1} of ${p.page_count}` : "";
  const left = p.duration_seconds ? Math.max(0, p.duration_seconds - p.position_seconds) : 0;
  const leftText = left >= 60 ? `${formatRuntime(left)} left` : left > 0 ? "Under a minute left" : "";
  const episode = p.episode_number ? episodeCode(p.season_number ?? 0, p.episode_number) : "";
  return [episode, leftText].filter(Boolean).join(" · ");
}
