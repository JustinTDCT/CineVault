import { describe, expect, it } from "vitest";
import { countsLine, editorItems, freshName, move, moveTo, sections } from "./collections";
import { parseRoute } from "./router";
import { titleMenuItems } from "./components/TitleMenu";
import type { Title } from "./api";

const entry = (id: number, name: string) => ({ entry: { id, kind: "movie" as const, name } });

describe("collections", () => {
  it("sums up a collection", () => {
    expect(countsLine({ movies: 7, shows: 1, owned: 6, missing: 2 })).toBe("7 movies · 1 show · 2 not in library");
    expect(countsLine({ movies: 1, shows: 0, owned: 1, missing: 0 })).toBe("1 movie");
    expect(countsLine({ movies: 0, shows: 0, owned: 0, missing: 0 })).toBe("Empty");
  });

  it("splits a page at its sections", () => {
    const s = sections([entry(1, "Solo"), { section: "Prequels" }, entry(2, "Phantom Menace"), { section: "Empty" }]);
    expect(s.map((x) => [x.heading, x.items.length])).toEqual([
      ["", 1],
      ["Prequels", 1],
    ]);
    expect(editorItems([{ section: "Prequels" }, entry(2, "x")])).toEqual([{ section: "Prequels" }, { entry_id: 2 }]);
  });

  it("moves rows", () => {
    expect(move([1, 2, 3], 0, -1)).toEqual([1, 2, 3]);
    expect(move([1, 2, 3], 2, -1)).toEqual([1, 3, 2]);
    expect(moveTo([1, 2, 3, 4], 0, 2)).toEqual([2, 3, 1, 4]);
    expect(moveTo([1, 2, 3, 4], 3, 0)).toEqual([4, 1, 2, 3]);
    expect(freshName("Story order", ["Story order", "Story order 2"])).toBe("Story order 3");
  });

  it("has its pages", () => {
    expect(parseRoute("/collections")).toEqual({ page: "collections" });
    expect(parseRoute("/collections/12")).toEqual({ page: "collection", collectionId: 12 });
    expect(parseRoute("/collections/x")).toEqual({ page: "notFound" });
  });

  it("offers Add to collection to admins, for movies and shows", () => {
    const act = { play() {}, open() {}, refresh() {}, fixMatch() {}, edit() {}, lock() {}, report() {}, addToCollection() {} };
    const movie = { id: 1, library_id: 1, media_type: "movie", name: "Alien" } as unknown as Title;
    const album = { ...movie, media_type: "music" } as Title;
    const has = (t: Title, admin: boolean) => titleMenuItems(t, act, { admin }).some((i) => i.kind === "item" && i.id === "collection");
    expect(has(movie, true)).toBe(true);
    expect(has(movie, false)).toBe(false);
    expect(has(album, true)).toBe(false);
  });

  it("adds the page's own items to a title's menu", () => {
    const act = { play() {}, open() {}, refresh() {}, fixMatch() {}, edit() {}, lock() {}, report() {} };
    const movie = { id: 1, library_id: 1, media_type: "movie", name: "Alien" } as unknown as Title;
    const items = titleMenuItems(movie, act, { extra: [{ kind: "item", id: "remove-collection", label: "Remove from Alien Collection", run() {} }] });
    expect(items.some((i) => i.kind === "item" && i.label === "Remove from Alien Collection")).toBe(true);
  });
});
