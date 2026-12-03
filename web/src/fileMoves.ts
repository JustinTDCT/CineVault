import type { EditionType, MergeOffer, MoveFiles, Title, Version } from "./api";

// Moving files by hand (editions spec §5): what the Edit dialog's Files
// section turns into requests, and the words for it.

/** The media types whose files can be moved (as the server's MediaTypesWithFileMoves). */
export function canMoveFiles(mediaType: string): boolean {
  return mediaType === "movie" || mediaType === "musicvideo";
}

/** Where one file should be: its edition, and this title, a title of its own, or another title. */
export interface FilePlan {
  edition: string;
  into: "same" | "own" | { id: number; name: string };
}

export interface TitleFile {
  version: Version;
  edition: string;
}

/** A title's files with the edition each is in now. */
export function titleFiles(t: Title): TitleFile[] {
  return t.editions.flatMap((e) => e.versions.map((v) => ({ version: v, edition: e.edition_type_id })));
}

export function startPlans(t: Title): Record<number, FilePlan> {
  return Object.fromEntries(titleFiles(t).map((f) => [f.version.id, { edition: f.edition, into: "same" } as FilePlan]));
}

/** One request, and where it sends the files. */
export interface PlannedMove {
  move: MoveFiles;
  /** "same", "own" or the other title's ID. */
  to: "same" | "own" | number;
}

/** The requests that carry out the plans, in the order to send them: edition
 *  changes first, then splits, then moves to other titles (the last of which
 *  may empty this title). Files going the same way go in one request. */
export function plannedMoves(t: Title, plans: Record<number, FilePlan>): PlannedMove[] {
  const groups = new Map<string, PlannedMove>();
  for (const f of titleFiles(t)) {
    const p = plans[f.version.id];
    if (!p || (p.into === "same" && p.edition === f.edition)) continue;
    if (typeof p.into === "object" && !p.into.id) continue; // no title chosen yet (planProblem says so)
    const to: PlannedMove["to"] = p.into === "same" || p.into === "own" ? p.into : p.into.id;
    const key = `${to}|${p.edition}`;
    let g = groups.get(key);
    if (!g) {
      const move: MoveFiles = { version_ids: [], edition: p.edition };
      if (to === "own") move.into = 0;
      else if (to !== "same") move.into = to;
      g = { move, to };
      groups.set(key, g);
    }
    g.move.version_ids!.push(f.version.id);
  }
  const rank = (m: PlannedMove) => (m.to === "same" ? 0 : m.to === "own" ? 1 : 2);
  return [...groups.values()].sort((a, b) => rank(a) - rank(b));
}

/** What would stop the plans, in plain words; "" when they're fine. */
export function planProblem(t: Title, plans: Record<number, FilePlan>): string {
  const files = titleFiles(t);
  if (files.some((f) => {
    const into = plans[f.version.id]?.into;
    return typeof into === "object" && !into.id;
  })) {
    return "Choose the title each file belongs to, or set Belongs to back to This title.";
  }
  if (files.length > 0 && files.every((f) => plans[f.version.id]?.into === "own")) {
    return "Those are all of this title's files, so there's nothing to split off. Leave at least one in this title.";
  }
  return "";
}

/** Whether every file leaves this title for other titles, so it will be removed. */
export function emptiesTitle(t: Title, plans: Record<number, FilePlan>): boolean {
  const files = titleFiles(t);
  return files.length > 0 && files.every((f) => {
    const into = plans[f.version.id]?.into;
    return into !== undefined && into !== "same" && into !== "own";
  });
}

/** An edition's display name from the list, else its ID. */
export function editionLabel(types: EditionType[], id: string): string {
  return types.find((e) => e.id === id)?.display_name ?? id;
}

/** The editions to offer for a file: the list's visible ones, plus the file's own if it's hidden. */
export function editionChoices(types: EditionType[], current: string): EditionType[] {
  const shown = types.filter((e) => !e.hidden || e.id === current).sort((a, b) => a.sort_order - b.sort_order);
  if (!shown.some((e) => e.id === current)) {
    shown.unshift({ id: current, display_name: current, short_label: current, media_types: [], sort_order: -1, is_default: false });
  }
  return shown;
}

/** A merge offer seen from a title page: the other title, and whether this one moves. */
export function offerSides(o: MergeOffer, titleId: number) {
  const thisMoves = o.lose.title_id === titleId;
  return { thisMoves, other: thisMoves ? o.keep : o.lose };
}

/** "Theatrical, Director's Cut", each edition once. */
export function editionList(files: { edition: string }[]): string {
  return [...new Set(files.map((f) => f.edition))].join(", ");
}

/** A name with its year: "Aliens (1986)". */
export function nameYear(name: string, year?: number): string {
  return year ? `${name} (${year})` : name;
}
