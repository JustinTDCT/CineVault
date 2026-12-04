import { describe, expect, it } from "vitest";
import { LETTERS, letterFromSearch } from "./pages/LibraryPage";
import { parseRoute } from "./router";

describe("library browsing", () => {
  it("reads the starting letter from the address", () => {
    expect(letterFromSearch("?from=b")).toBe("B");
    expect(letterFromSearch("?from=Z&scan=1")).toBe("Z");
    expect(letterFromSearch("")).toBe("");
    expect(letterFromSearch("?from=#")).toBe("");
    expect(letterFromSearch("?from=ab")).toBe("");
    expect(letterFromSearch("?from=1")).toBe("");
  });
  it("offers # then A to Z", () => {
    expect(LETTERS).toHaveLength(27);
    expect(LETTERS[0]).toBe("#");
    expect(LETTERS[26]).toBe("Z");
  });
  it("has an About page in Settings", () => {
    expect(parseRoute("/settings/about")).toEqual({ page: "settings", section: "about" });
  });
});

describe("library kinds", () => {
  it("looks adult movies up on TMDb, and personal videos and adult clips nowhere", async () => {
    const { matchSource, libraryKind, titleKind } = await import("./format");
    expect(matchSource("adult_movie")).toBe("TMDb");
    expect(matchSource("personal")).toBe("");
    expect(matchSource("adult_clip")).toBe("");
    expect(libraryKind({ kind: "adult_clip", media_type: "movie" })).toBe("adult_clip");
    expect(libraryKind({ media_type: "tv" })).toBe("tv");
    expect(matchSource(titleKind({ library_kind: "personal", media_type: "movie" }))).toBe("");
    expect(matchSource(titleKind({ media_type: "movie" }))).toBe("TMDb");
  });

  it("offers the new kinds with what they mean", async () => {
    const { KINDS } = await import("./kinds");
    expect(KINDS.find((k) => k.type === "adult_movie")?.note).toMatch(/18\+/);
    expect(KINDS.find((k) => k.type === "adult_clip")?.note).toMatch(/Never looked up/);
    expect(KINDS.find((k) => k.type === "personal")?.label).toBe("Personal videos");
  });
});
