import { describe, expect, it } from "vitest";
import { DEFAULT_VIEW, filtering, ratingOrder, toggle, viewFromSearch, viewParams, withSort } from "./browse";
import { newItem, overlayPieces } from "./overlays";
import type { Title } from "./api";

describe("browse view", () => {
  it("round-trips through the address", () => {
    const v = { ...DEFAULT_VIEW, sort: "added" as const, desc: true, genres: ["Drama", "Sci-Fi & Fantasy"], ratings: ["R"], yearFrom: 1990, yearTo: 1999 };
    expect(viewFromSearch("?" + viewParams(v).toString())).toEqual(v);
  });
  it("keeps a plain address for the default view", () => {
    expect(viewParams(DEFAULT_VIEW).toString()).toBe("");
  });
  it("drops bad values", () => {
    const v = viewFromSearch("?sort=nope&order=sideways&year_from=12&year_to=abc&from=7");
    expect(v).toEqual(DEFAULT_VIEW);
  });
  it("only keeps the letter for title sort", () => {
    expect(viewFromSearch("?sort=year&from=B").from).toBe("");
    expect(viewFromSearch("?from=b").from).toBe("B");
  });
  it("starts a new sort in its usual direction from the top", () => {
    const v = withSort({ ...DEFAULT_VIEW, from: "M" }, "added");
    expect(v).toMatchObject({ sort: "added", desc: true, from: "" });
    expect(withSort(v, "title").desc).toBe(false);
  });
  it("knows when filters are on", () => {
    expect(filtering(DEFAULT_VIEW)).toBe(false);
    expect(filtering({ ...DEFAULT_VIEW, sort: "rating" })).toBe(false);
    expect(filtering({ ...DEFAULT_VIEW, yearTo: 2000 })).toBe(true);
  });
  it("toggles filter values", () => {
    expect(toggle(["A"], "B")).toEqual(["A", "B"]);
    expect(toggle(["A", "B"], "A")).toEqual(["B"]);
  });
  it("orders age ratings mildest first", () => {
    expect(["R", "TV-MA", "G", "PG-13", "NR", "PG"].sort(ratingOrder)).toEqual(["G", "PG", "PG-13", "R", "TV-MA", "NR"]);
    expect(["18", "12", "U", "15", "PG"].sort(ratingOrder)).toEqual(["PG", "12", "15", "18", "U"]);
  });
});

describe("age rating overlay", () => {
  it("draws the rating as a certificate pill, or nothing", () => {
    const t = { content_rating: "PG-13" } as Title;
    expect(overlayPieces(t, newItem("content_rating"))).toEqual([{ kind: "pill", text: "PG-13", tone: "cert" }]);
    expect(overlayPieces({} as Title, newItem("content_rating"))).toEqual([]);
  });
});

describe("artist, series and not rated", () => {
  it("round-trips through the address", () => {
    const v = { ...DEFAULT_VIEW, artist: "Stephen King", series: "The Dark Tower", ratings: ["none"] };
    expect(viewFromSearch("?" + viewParams(v).toString())).toEqual(v);
    expect(filtering({ ...DEFAULT_VIEW, artist: "Stephen King" })).toBe(true);
  });
  it("orders All ages first, Explicit after the ages, Not rated last", () => {
    expect(["none", "18+", "Explicit", "All ages", "13+"].sort(ratingOrder)).toEqual(["All ages", "13+", "18+", "Explicit", "none"]);
  });
});
