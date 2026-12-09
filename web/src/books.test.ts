import { describe, expect, it } from "vitest";
import type { Title } from "./api";
import { authorHref, bookEditions, groupBySeries, nextInSeries, seriesHref, showsSeries } from "./books";
import { parseRoute } from "./router";

const t = (id: number, series?: string, idx?: number): Title => ({ id, name: `B${id}`, series, series_index: idx, media_type: "audiobook", editions: [] }) as unknown as Title;

describe("books", () => {
  it("routes series and author pages", () => {
    expect(parseRoute(seriesHref(2, "The Expanse"))).toEqual({ page: "series", libraryId: 2, name: "The Expanse" });
    expect(parseRoute(authorHref(2, "J. R. R. Tolkien"))).toEqual({ page: "author", libraryId: 2, name: "J. R. R. Tolkien" });
  });
  it("groups an author's books by series, the rest last", () => {
    const g = groupBySeries([t(1, "Dune", 1), t(2, "dune", 2), t(3), t(4, "Other", 1)]);
    expect(g.map((x) => [x.series, x.books.map((b) => b.id)])).toEqual([["Dune", [1, 2]], ["Other", [4]], ["", [3]]]);
  });
  it("finds the next book by number", () => {
    const books = [t(1, "S", 1), t(2, "S", 2), t(3, "S", 3.5)];
    expect(nextInSeries(books, books[1])?.id).toBe(3);
    expect(nextInSeries(books, books[2])).toBeUndefined();
    expect(nextInSeries(books, t(9, "S"))).toBeUndefined();
  });
  it("names editions but not an ebook's Original", () => {
    const ed = (id: string, name: string) => ({ id: 1, edition_type_id: id, display_name: name, short_label: name, versions: [{ id: 1 }] });
    expect(bookEditions({ media_type: "audiobook", editions: [ed("unabridged", "Unabridged")] } as unknown as Title)).toEqual(["Unabridged"]);
    expect(bookEditions({ media_type: "book", editions: [ed("original", "Original")] } as unknown as Title)).toEqual([]);
    expect(bookEditions({ media_type: "movie", editions: [ed("extended", "Extended")] } as unknown as Title)).toEqual([]);
  });
  it("has a Series tab only when on", () => {
    expect(showsSeries({ media_type: "audiobook" })).toBe(true);
    expect(showsSeries({ media_type: "book", book_series: false })).toBe(false);
    expect(showsSeries({ media_type: "movie" })).toBe(false);
  });
});
