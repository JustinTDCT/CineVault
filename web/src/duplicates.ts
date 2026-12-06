import type { DupFile, DupGroup, DupKind, Library } from "./api";
import { episodeCode, formatRuntime, formatSize, resolution } from "./format";

// The Duplicates page: what each kind of group means, and how a file is described.

export const KIND_LABEL: Record<DupKind, string> = {
  same: "Same video",
  trimmed: "Trimmed copy",
  cut: "Different cuts",
  picture: "Same picture",
};

export const KIND_NOTE: Record<DupKind, string> = {
  same: "The same video at another size, quality or format.",
  trimmed: "The same video with the start or end cut off in some copies. The whole one is suggested to keep.",
  cut: "Different cuts of one film: scenes added or taken out. Never deleted here; Merge files them as editions of one title.",
  picture: "The same picture more than once.",
};

/** Libraries Find duplicates can look in: those whose files get a pHash. */
export function duplicateLibraries(libs: Library[]): Library[] {
  return libs.filter((l) => ["movie", "tv", "musicvideo", "picture"].includes(l.media_type));
}

/** "Alien (1979)", "Testshow · S1 E2". */
export function fileTitle(f: DupFile): string {
  if (f.gone) return "No longer in the library";
  const name = f.year ? `${f.title_name} (${f.year})` : f.title_name;
  return f.episode ? `${name} · ${episodeCode(f.season ?? 0, f.episode)}` : name;
}

/** "1080p · HDR · HEVC · 8.2 Mb/s · 4.1 GB · 1 h 56 min". */
export function fileFacts(f: DupFile): string {
  if (f.gone) return "";
  const parts = [
    f.width && f.height ? `${resolution(f)} (${f.width}×${f.height})` : "",
    f.hdr ? "HDR" : "",
    (f.video_codec ?? "").toUpperCase(),
    f.bitrate ? `${(f.bitrate / 1e6).toFixed(1)} Mb/s` : "",
    f.size_bytes ? formatSize(f.size_bytes) : "",
    f.duration_seconds ? formatRuntime(f.duration_seconds) : "",
  ];
  return parts.filter(Boolean).join(" · ");
}

/** The page's three lists: to review, to delete by hand, and done. */
export function sections(groups: DupGroup[]): { open: DupGroup[]; byHand: DupGroup[]; done: DupGroup[] } {
  const open: DupGroup[] = [];
  const byHand: DupGroup[] = [];
  const done: DupGroup[] = [];
  for (const g of groups) {
    if (!g.decision) open.push(g);
    else if (g.decision.state === "delete_failed") byHand.push(g);
    else done.push(g);
  }
  done.sort((a, b) => (b.decision!.decided_at > a.decision!.decided_at ? 1 : -1));
  return { open, byHand, done };
}

/** What was done with a group, in words. */
export function decisionLine(g: DupGroup): string {
  const d = g.decision;
  if (!d) return "";
  if (d.action === "ignore") return "Ignored: not asked again.";
  if (d.action === "merge") return "Merged: filed under one title.";
  if (d.state === "delete_failed") return "Deleted what could be; the rest needs deleting by hand.";
  return "Deleted: only the copy kept is left.";
}

/** The files a Delete would remove: all but the one kept, and not gone already. */
export function toDelete(g: DupGroup, keep: number): DupFile[] {
  return g.files.filter((f) => f.version_id !== keep && !f.gone);
}

/** "350 files compared, 40 with a Deep scan" and what's missing. */
export function runLine(r: { files: number; deep_files: number; unhashed: number }): string {
  const parts = [`${r.files} ${r.files === 1 ? "file" : "files"} compared`];
  if (r.files) parts.push(`${r.deep_files} with a Deep scan`);
  let s = parts.join(", ") + ".";
  if (r.unhashed) s += ` ${r.unhashed} ${r.unhashed === 1 ? "file has" : "files have"} no pHash yet (Settings → Analysis → Gather pHash).`;
  if (r.files && r.deep_files < r.files) s += " Trimmed copies and different cuts are found only between files with a Deep scan.";
  return s;
}
