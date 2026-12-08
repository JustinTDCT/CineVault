/** How a library page is sorted and filtered, kept in the page's address
 *  so a reload, a link or Back keeps it. */

export type BrowseSort = "title" | "added" | "released" | "year" | "rating" | "runtime" | "recorded";

export interface BrowseView {
  sort: BrowseSort;
  desc: boolean;
  /** A letter of the A–Z picker; title sort only. */
  from: string;
  genres: string[];
  ratings: string[];
  yearFrom: number;
  yearTo: number;
  /** Only this artist's or author's titles, and only this series. */
  artist: string;
  series: string;
}

export const DEFAULT_VIEW: BrowseView = {
  sort: "title",
  desc: false,
  from: "",
  genres: [],
  ratings: [],
  yearFrom: 0,
  yearTo: 0,
  artist: "",
  series: "",
};

/** The rating filter's value for titles with no rating. */
export const RATING_NONE = "none";

/** How a rating reads in a filter: "Not rated" for none. */
export function ratingLabel(r: string): string {
  return r === RATING_NONE ? "Not rated" : r;
}

/** The sorts, as the menu lists them, and which way each starts. */
export const SORTS: { id: BrowseSort; label: string; desc: boolean }[] = [
  { id: "title", label: "Title", desc: false },
  { id: "added", label: "Date added", desc: true },
  { id: "released", label: "Release date", desc: true },
  { id: "year", label: "Year", desc: true },
  { id: "rating", label: "Rating", desc: true },
  { id: "runtime", label: "Running time", desc: false },
  { id: "recorded", label: "Date recorded", desc: true },
];

/** The sorts a library offers: Date recorded only for personal videos and
 *  adult clips with dates on, and no release dates or ratings there. */
export function sortsFor(kind?: string, dates = true): typeof SORTS {
  const home = kind === "personal" || kind === "adult_clip";
  return SORTS.filter((s) => (s.id === "recorded" ? home && dates : !(home && (s.id === "released" || s.id === "rating"))));
}

const SORT_IDS = new Set(SORTS.map((s) => s.id));

function year(v: string | null): number {
  const n = Number(v);
  return Number.isInteger(n) && n >= 1800 && n <= 2200 ? n : 0;
}

/** Reads a view from a page address's query string. */
export function viewFromSearch(search: string): BrowseView {
  const p = new URLSearchParams(search);
  const sort = (SORT_IDS.has(p.get("sort") as BrowseSort) ? p.get("sort") : "title") as BrowseSort;
  const from = (p.get("from") ?? "").toUpperCase();
  return {
    sort,
    desc: p.get("order") === "desc",
    from: sort === "title" && from.length === 1 && from >= "A" && from <= "Z" ? from : "",
    genres: p.getAll("genre").filter(Boolean),
    ratings: p.getAll("rating").filter(Boolean),
    yearFrom: year(p.get("year_from")),
    yearTo: year(p.get("year_to")),
    artist: (p.get("artist") ?? "").trim(),
    series: (p.get("series") ?? "").trim(),
  };
}

/** The query string for a view: only what differs from the default, so a
 *  plain library keeps a plain address. */
export function viewParams(v: BrowseView): URLSearchParams {
  const p = new URLSearchParams();
  if (v.sort !== "title") p.set("sort", v.sort);
  if (v.desc) p.set("order", "desc");
  if (v.sort === "title" && v.from) p.set("from", v.from);
  for (const g of v.genres) p.append("genre", g);
  for (const r of v.ratings) p.append("rating", r);
  if (v.yearFrom) p.set("year_from", String(v.yearFrom));
  if (v.yearTo) p.set("year_to", String(v.yearTo));
  if (v.artist) p.set("artist", v.artist);
  if (v.series) p.set("series", v.series);
  return p;
}

/** Whether any filter is on (sorting isn't a filter). */
export function filtering(v: BrowseView): boolean {
  return v.genres.length > 0 || v.ratings.length > 0 || v.yearFrom > 0 || v.yearTo > 0 || !!v.artist || !!v.series;
}

/** A different sort starts in its usual direction, from the top. */
export function withSort(v: BrowseView, sort: BrowseSort): BrowseView {
  return { ...v, sort, desc: SORTS.find((s) => s.id === sort)?.desc ?? false, from: "" };
}

/** Adds a value to a filter list, or takes it out. */
export function toggle(list: string[], value: string): string[] {
  return list.includes(value) ? list.filter((x) => x !== value) : [...list, value];
}

/** US film and TV ratings, mildest first; other countries' numeric ratings
 *  sort by age. */
const US_ORDER = ["G", "TV-Y", "TV-Y7", "TV-G", "PG", "TV-PG", "PG-13", "TV-14", "R", "TV-MA", "NC-17", "NR", "Unrated"];

/** Orders age ratings mildest first, so the filter reads like a scale:
 *  "All ages" first, "Explicit" after the ages, "Not rated" last. */
export function ratingOrder(a: string, b: string): number {
  const rank = (r: string) => (r === "All ages" ? -1 : r === RATING_NONE ? 2 : r === "Explicit" ? 1 : 0);
  if (rank(a) !== rank(b)) return rank(a) - rank(b);
  const ia = US_ORDER.indexOf(a);
  const ib = US_ORDER.indexOf(b);
  if (ia >= 0 && ib >= 0) return ia - ib;
  const na = parseInt(a.replace(/\D+/g, ""), 10);
  const nb = parseInt(b.replace(/\D+/g, ""), 10);
  if (!Number.isNaN(na) && !Number.isNaN(nb) && na !== nb) return na - nb;
  if (ia >= 0 || ib >= 0) return ia >= 0 ? -1 : 1;
  return a.localeCompare(b);
}
