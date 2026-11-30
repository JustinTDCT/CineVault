import type { CollectionCounts, CollectionItem, CollectionOrderItem } from "./api";

/** "7 movies · 1 show · 2 not in library". */
export function countsLine(c: CollectionCounts): string {
  const parts: string[] = [];
  if (c.movies) parts.push(`${c.movies} ${c.movies === 1 ? "movie" : "movies"}`);
  if (c.shows) parts.push(`${c.shows} ${c.shows === 1 ? "show" : "shows"}`);
  if (c.missing) parts.push(`${c.missing} not in library`);
  return parts.join(" · ") || "Empty";
}

/** The page's items split at their section headings, for one grid each. */
export function sections(items: CollectionItem[]): { heading: string; items: CollectionItem[] }[] {
  const out: { heading: string; items: CollectionItem[] }[] = [];
  for (const it of items) {
    if (it.section !== undefined && it.section !== "") {
      out.push({ heading: it.section, items: [] });
      continue;
    }
    if (out.length === 0) out.push({ heading: "", items: [] });
    out[out.length - 1].items.push(it);
  }
  return out.filter((s) => s.items.length > 0 || s.heading === "");
}

/** The order's items as the editor starts with them: what the page shows
 *  (an admin sees every entry). */
export function editorItems(items: CollectionItem[]): CollectionOrderItem[] {
  return items.map((it) => (it.entry ? { entry_id: it.entry.id } : { section: it.section ?? "" }));
}

/** Moves item i by delta (−1 up, +1 down), staying in the list. */
export function move<T>(list: T[], i: number, delta: number): T[] {
  const j = i + delta;
  if (j < 0 || j >= list.length) return list;
  const out = list.slice();
  [out[i], out[j]] = [out[j], out[i]];
  return out;
}

/** Moves item from to where to (drag and drop). */
export function moveTo<T>(list: T[], from: number, to: number): T[] {
  if (from === to || from < 0 || to < 0 || from >= list.length || to >= list.length) return list;
  const out = list.slice();
  const [it] = out.splice(from, 1);
  out.splice(to, 0, it);
  return out;
}

/** A new order's name that isn't taken: "Story order", "Story order 2"… */
export function freshName(base: string, taken: string[]): string {
  if (!taken.includes(base)) return base;
  for (let n = 2; ; n++) {
    if (!taken.includes(`${base} ${n}`)) return `${base} ${n}`;
  }
}
