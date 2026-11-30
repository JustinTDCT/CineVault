import type { AnalysisTask, Library, MediaType } from "./api";

// Settings → Analysis: what each task is called and what turning it off
// costs. The server owns which tasks exist and what they apply to.

export const TASK_TEXT: Record<string, { label: string; note: string; off?: string }> = {
  fingerprint: {
    label: "Identify songs by their sound",
    note:
      "Fingerprints songs and music videos with fpcalc and looks them up on AcoustID, so a song is matched to its MusicBrainz recording whatever its format, tags or file name.",
    off:
      "Turning it off makes song matching less accurate: AcoustID can't be asked without a fingerprint, so songs are matched by their tags and names only, and explicit and clean marks aren't shared with other servers by recording.",
  },
  phash: {
    label: "Find duplicate videos",
    note: "Takes a visual fingerprint of each video, so copies are found even when their format, size or quality differ.",
    off: "Turning it off stops duplicates from being found automatically.",
  },
  intros: {
    label: "Find intros, recaps and credits",
    note: "For Skip intro and Skip credits, and so Up Next starts when the credits do. Each edition is checked on its own, since cuts differ.",
    off: "Turning it off leaves only the skip points in the files' own chapters.",
  },
  thumbnails: {
    label: "Seek-bar previews",
    note: "Pictures along the seek bar, so you can see where you're going. They take some disk space for each video.",
  },
  chapter_images: {
    label: "Chapter pictures",
    note: "A picture for each chapter in the chapter list.",
  },
  loudness: {
    label: "Even out loudness",
    note: "Measures how loud each file is, so quiet and loud ones play at the same level. Files aren't changed.",
  },
  commercials: {
    label: "Find commercials",
    note: "Marks the ad breaks in recorded TV so they can be skipped. Off unless turned on: it's slow, and only recordings have them.",
  },
};

export function taskLabel(id: string): string {
  return TASK_TEXT[id]?.label ?? id;
}

/** The tasks that apply to a library of this kind. */
export function tasksFor(tasks: AnalysisTask[], mediaType: MediaType): AnalysisTask[] {
  return tasks.filter((t) => t.media_types.includes(mediaType));
}

/** Whether a task runs for a library: its own choice, else the server's. */
export function effective(task: AnalysisTask, lib: Library): boolean {
  const own = lib.analysis?.[task.id];
  return own ?? task.on;
}

/** One line for a library: "Follows the server", or what it chooses itself. */
export function librarySummary(tasks: AnalysisTask[], lib: Library): string {
  const own = tasksFor(tasks, lib.media_type).filter((t) => lib.analysis?.[t.id] !== undefined);
  if (own.length === 0) return "Follows the server's settings.";
  return own.map((t) => `${taskLabel(t.id)}: ${lib.analysis![t.id] ? "on" : "off"}`).join(" · ") + ". The rest follow the server.";
}

/** The libraries that choose differently from the server for a task, for
 *  the Analysis page ("Off in Kids Music"). */
export function overrideNote(task: AnalysisTask, libraries: Library[]): string {
  const differ = (on: boolean) =>
    libraries.filter((l) => task.media_types.includes(l.media_type) && l.analysis?.[task.id] === on && on !== task.on).map((l) => l.name);
  const parts: string[] = [];
  const on = differ(true);
  const off = differ(false);
  if (on.length) parts.push(`On in ${on.join(", ")}`);
  if (off.length) parts.push(`Off in ${off.join(", ")}`);
  return parts.join("; ");
}

/** The fingerprint counts as one line. */
export function fingerprintCounts(files: Record<string, number> | undefined): string {
  if (!files) return "";
  const n = (k: string) => (files[k] ?? 0).toLocaleString();
  const parts = [`${n("matched")} matched`, `${n("not_found")} not found`];
  if (files.ambiguous) parts.push(`${n("ambiguous")} unsure`);
  if (files.failed) parts.push(`${n("failed")} couldn't be read`);
  parts.push(`${n("waiting")} waiting`);
  return parts.join(" · ");
}
