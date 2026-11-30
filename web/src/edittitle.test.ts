import { describe, expect, it } from "vitest";
import type { Title } from "./api";
import { LIST_SEP, draftOf, draftProblems, editFromDraft, generalFields, listOf, locksAfter, tagFields } from "./components/EditTitle";

const movie = (over: Partial<Title> = {}) =>
  ({
    id: 1, library_id: 1, media_type: "movie", name: "Star Wars: The Rise of Skywalker", sort_name: "star wars: the rise of skywalker",
    original_title: "Star Wars: Episode IX", year: 2019, genres: ["Action", "Adventure"], directors: ["J.J. Abrams"],
    match_status: "matched", editions: [], locked_fields: [], ...over,
  }) as unknown as Title;

describe("the Edit dialog", () => {
  it("offers the fields each kind has", () => {
    expect(generalFields("movie")).toEqual(["name", "sort_name", "original_title", "year", "content_rating", "tagline", "overview"]);
    expect(generalFields("book")).toContain("content_rating"); // home videos and books can be rated by hand too
    expect(generalFields("audiobook")).toContain("narrator");
    expect(generalFields("comic")).toContain("publisher");
    expect(tagFields("movie")).toEqual(["genres", "directors"]);
    expect(tagFields("book")).toEqual(["genres"]);
  });

  it("sends an age rating typed by hand", () => {
    const t = movie();
    expect(editFromDraft(t, { ...draftOf(t), content_rating: " PG " })).toEqual({ content_rating: "PG" });
  });

  it("sends only what changed, lists as lists", () => {
    const t = movie();
    expect(editFromDraft(t, draftOf(t))).toEqual({});
    const d = { ...draftOf(t), sort_name: "SW11 Star Wars", directors: ["J.J. Abrams", "Abrams, J.J."].join(LIST_SEP), tagline: " The saga ends. " };
    expect(editFromDraft(t, d)).toEqual({ sort_name: "SW11 Star Wars", directors: ["J.J. Abrams", "Abrams, J.J."], tagline: "The saga ends." });
    expect(editFromDraft(t, { ...draftOf(t), sort_name: "" })).toEqual({ sort_name: "" });
  });

  it("reads typed lists", () => {
    expect(listOf("Pop; Eurodance, Dance")).toEqual(["Pop", "Eurodance", "Dance"]);
    expect(listOf(["Abrams, J.J.", "Lucas"].join(LIST_SEP))).toEqual(["Abrams, J.J.", "Lucas"]);
    expect(listOf("")).toEqual([]);
  });

  it("checks the form", () => {
    const t = movie();
    expect(draftProblems(draftOf(t))).toEqual([]);
    expect(draftProblems({ ...draftOf(t), name: " ", year: "19" })).toHaveLength(2);
  });

  it("keeps padlocks, locks edits and the art chosen", () => {
    const t = movie({ locked_fields: ["genres", "poster"] });
    expect(locksAfter(t, new Set(["genres"]), { tagline: "x" }, { poster: true, background: false })).toEqual(["genres", "poster", "tagline"]);
    expect(locksAfter(t, new Set(["sort_name"]), { sort_name: "" }, { poster: false, background: true })).toEqual(["backdrop"]);
  });
});
