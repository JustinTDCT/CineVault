import type { Library, Title } from "./api";
import { ownedEditions } from "./format";

/** Books and audiobooks (Book series spec). */
export function isBookLibrary(lib?: Pick<Library, "media_type">): boolean {
  return lib?.media_type === "book" || lib?.media_type === "audiobook";
}

/** Whether the library shows the Series tab. */
export function showsSeries(lib?: Pick<Library, "media_type" | "book_series">): boolean {
  return isBookLibrary(lib) && lib?.book_series !== false;
}

export function seriesHref(libraryId: number, name: string): string {
  return `/libraries/${libraryId}/series/${encodeURIComponent(name)}`;
}

export function authorHref(libraryId: number, name: string): string {
  return `/libraries/${libraryId}/authors/${encodeURIComponent(name)}`;
}

/** "Book 2", "Book 2.5"; "" with no number. */
export function bookNumber(n?: number): string {
  return n ? `Book ${n}` : "";
}

/** A book's editions worth naming (Unabridged, Abridged, Dramatized,
 *  Revised…): those it has files for, not an ebook's plain Original.
 *  short: the short labels, for cards. */
export function bookEditions(t: Pick<Title, "editions" | "media_type">, short = false): string[] {
  if (t.media_type !== "book" && t.media_type !== "audiobook") return [];
  const out: string[] = [];
  for (const e of ownedEditions(t as Title)) {
    if (e.edition_type_id === "original" || e.edition_type_id === "theatrical") continue;
    const name = short ? e.short_label || e.display_name : e.display_name;
    if (name && !out.includes(name)) out.push(name);
  }
  return out;
}

/** An author's books grouped: each series in order, then the rest. */
export function groupBySeries(books: Title[]): { series: string; books: Title[] }[] {
  const groups: { series: string; books: Title[] }[] = [];
  const rest: Title[] = [];
  for (const b of books) {
    if (!b.series) {
      rest.push(b);
      continue;
    }
    const g = groups.find((x) => x.series.toLowerCase() === b.series!.trim().toLowerCase());
    if (g) g.books.push(b);
    else groups.push({ series: b.series.trim(), books: [b] });
  }
  if (rest.length) groups.push({ series: "", books: rest });
  return groups;
}

/** The next book after this one in its series (by number), or none. */
export function nextInSeries(books: Pick<Title, "id" | "series_index">[], current: Pick<Title, "id" | "series_index">) {
  const at = current.series_index;
  if (!at) return undefined;
  return books
    .filter((b) => b.id !== current.id && (b.series_index ?? 0) > at)
    .sort((a, b) => (a.series_index ?? 0) - (b.series_index ?? 0))[0];
}
