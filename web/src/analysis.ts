import type { AnalysisSettings, AnalysisTask, Library, LibraryKind } from "./api";

// Settings → Analysis: what each task is called, what it does, and what
// turning it off changes. The server owns which tasks exist, what they
// apply to and what they need. Choices are made for the server, for each
// kind of library and for each library; the closest wins.

export interface TaskText {
  label: string;
  note: string;
  /** One line on what turning it off changes (for libraries' choices). */
  off?: string;
  /** For gather tasks: what stops happening automatically when it's off. */
  offList?: string[];
}

export const TASK_TEXT: Record<string, TaskText> = {
  phash: {
    label: "Gather pHash",
    note:
      "After files are added, and never while a scan runs, takes a visual fingerprint of nine frames spread through each video, so copies at another size, quality or format can be recognised. A few seconds a file.",
    off: "Off, nothing is fingerprinted automatically; Find duplicate videos runs only when you start it.",
    offList: [
      "Find duplicate videos runs only when you start it, and fingerprints the files it needs first",
      "Deep scan doesn't run (copies with the start or end cut off aren't found)",
      "Later: telling a film's cuts apart, and recognising a re-encoded file that moved",
    ],
  },
  frames: {
    label: "Gather frames",
    note: "After files are added, saves pictures from through each video, for previews and for finding intros and commercials. Takes some disk space for each video.",
    off: "Off, no pictures are saved automatically; previews, chapter pictures, intros and commercials run only when you start them.",
    offList: [
      "Seek-bar previews and chapter pictures are made only when you start them",
      "Intros, recaps, credits and commercials are found from the picture only when you start it (skip points from the files' own chapters still work)",
    ],
  },
  duplicates: {
    label: "Find duplicate videos",
    note: "Compares the fingerprints to find copies of the same video, whatever their format, size or quality, and lists them for you to choose from. Nothing is moved or deleted.",
    off: "Off, duplicates are found only when you start it.",
  },
  intros: {
    label: "Find intros, recaps and credits",
    note: "For Skip intro and Skip credits, and so Up Next starts when the credits do. Each edition is checked on its own, since cuts differ.",
    off: "Off, only the skip points in the files' own chapters are used until you start it.",
  },
  thumbnails: {
    label: "Seek-bar previews",
    note: "Pictures along the seek bar, so you can see where you're going. They take some disk space for each video.",
  },
  chapter_images: {
    label: "Chapter pictures",
    note: "A picture for each chapter in the chapter list.",
  },
  commercials: {
    label: "Find commercials",
    note: "Marks the ad breaks in recorded TV so they can be skipped. Off unless turned on: it's slow, and only recordings have them.",
  },
  fingerprint: {
    label: "Identify songs by their sound",
    note:
      "Fingerprints songs and music videos with fpcalc and looks them up on AcoustID, so a song is matched to its MusicBrainz recording whatever its format, tags or file name.",
    off:
      "Turning it off makes song matching less accurate: AcoustID can't be asked without a fingerprint, so songs are matched by their tags and names only, and explicit and clean marks aren't shared with other servers by recording.",
  },
  loudness: {
    label: "Even out loudness",
    note: "Measures how loud each file is, so quiet and loud ones play at the same level. Files aren't changed.",
  },
};

export const OPTION_TEXT: Record<string, TaskText> = {
  phash_deep: {
    label: "Deep scan",
    note:
      "Also fingerprints a frame every second through the whole video, so copies with the start or end cut off (and different cuts of a film) can be found. Takes much longer: about as long as decoding the file, minutes for a film and more for 4K.",
  },
};

export function taskLabel(id: string): string {
  return TASK_TEXT[id]?.label ?? OPTION_TEXT[id]?.label ?? id;
}

const kindOf = (l: Library): LibraryKind => l.kind ?? l.media_type;

/** The tasks that apply to a library of this kind. */
export function tasksFor(tasks: AnalysisTask[], mediaType: LibraryKind): AnalysisTask[] {
  return tasks.filter((t) => t.media_types.includes(mediaType));
}

/** A choice's server value: a task's or one of its options'. */
export function serverOn(tasks: AnalysisTask[], id: string): boolean {
  for (const t of tasks) {
    if (t.id === id) return t.on;
    const o = t.options?.find((o) => o.id === id);
    if (o) return o.on;
  }
  return false;
}

/** A choice for a kind of library: its own, else the server's. */
export function kindOn(settings: Pick<AnalysisSettings, "tasks" | "types">, kind: LibraryKind, id: string): boolean {
  const own = settings.types?.[kind]?.[id];
  return own ?? serverOn(settings.tasks, id);
}

/** Whether a task runs for a library: its own choice, else its kind's,
 *  else the server's. */
export function effective(task: AnalysisTask, lib: Library, types?: AnalysisSettings["types"]): boolean {
  const own = lib.analysis?.[task.id];
  return own ?? types?.[kindOf(lib)]?.[task.id] ?? task.on;
}

/** The kinds and libraries that choose differently from the server, for
 *  the Analysis page ("Off for Movies; On in Kids Music"). */
export function overrideNote(task: AnalysisTask, libraries: Library[], types?: AnalysisSettings["types"], labels?: Record<string, string>): string {
  const parts: string[] = [];
  for (const on of [true, false]) {
    if (on === task.on) continue;
    const kinds = Object.entries(types ?? {})
      .filter(([k, o]) => task.media_types.includes(k as LibraryKind) && o[task.id] === on)
      .map(([k]) => labels?.[k] ?? k);
    if (kinds.length) parts.push(`${on ? "On" : "Off"} for ${kinds.join(", ")}`);
  }
  for (const on of [true, false]) {
    const libs = libraries
      .filter((l) => task.media_types.includes(kindOf(l)) && l.analysis?.[task.id] === on && on !== (types?.[kindOf(l)]?.[task.id] ?? task.on))
      .map((l) => l.name);
    if (libs.length) parts.push(`${on ? "On" : "Off"} in ${libs.join(", ")}`);
  }
  return parts.join("; ");
}

/** The gather task a feature needs, when that's off for the server (the
 *  feature then runs only when started). */
export function needsOff(task: AnalysisTask, tasks: AnalysisTask[]): AnalysisTask | undefined {
  if (!task.needs) return undefined;
  const g = tasks.find((t) => t.id === task.needs);
  return g && !g.on ? g : undefined;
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

/** The pHash counts as one line: "4 of 10 videos fingerprinted · 1 deep scanned · 6 waiting". */
export function phashCounts(files: Record<string, number> | undefined): string {
  if (!files) return "";
  const n = (k: string) => (files[k] ?? 0).toLocaleString();
  const parts = [`${n("hashed")} of ${n("files")} videos fingerprinted`];
  if (files.deep) parts.push(`${n("deep")} deep scanned`);
  if (files.failed) parts.push(`${n("failed")} couldn't be read`);
  parts.push(`${n("waiting")} waiting`);
  return parts.join(" · ");
}

/** What the pHash worker is doing, in words; "" when idle. */
export function phashNow(worker: { current?: string; deep?: boolean; waiting?: string } | undefined): string {
  if (!worker) return "";
  if (worker.waiting) return `Paused: ${worker.waiting.charAt(0).toLowerCase()}${worker.waiting.slice(1)}.`;
  if (worker.current) {
    const name = worker.current.split("/").pop() ?? worker.current;
    return `${worker.deep ? "Deep scanning" : "Fingerprinting"} ${name}.`;
  }
  return "";
}

/** The kinds of library any built task applies to, in the list's order. */
export function kindsWithChoices(tasks: AnalysisTask[], kinds: { type: LibraryKind }[]): LibraryKind[] {
  return kinds.map((k) => k.type).filter((k) => tasks.some((t) => t.built && t.media_types.includes(k)));
}
