import { describe, expect, it } from "vitest";
import { LETTERS, letterFromSearch, libraryTabs, startTab } from "./pages/LibraryPage";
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

describe("art and names for clips", () => {
  it("uses a still for clips and personal videos, and after the poster for films", async () => {
    const { artCandidates, stillsOnly } = await import("./components/PosterCard");
    const { itemNoun } = await import("./format");
    const v = { id: 9, path: "/c/a.mp4", size_bytes: 1, edition_locked: false, missing: false };
    const ed = [{ id: 1, edition_type_id: "theatrical", display_name: "Theatrical", short_label: "", versions: [v] }];
    const clip = { id: 1, library_id: 1, media_type: "movie", library_kind: "adult_clip", name: "x", editions: ed } as never;
    const film = { id: 2, library_id: 1, media_type: "movie", name: "y", poster_url: "/api/images/p.jpg", editions: ed } as never;
    expect(stillsOnly(clip)).toBe(true);
    expect(stillsOnly(film)).toBe(false);
    expect(artCandidates(clip)).toEqual(["/api/versions/9/thumb"]);
    expect(artCandidates(film)).toEqual(["/api/images/p.jpg", "/api/versions/9/thumb"]);
    expect(itemNoun("adult_clip", 2)).toBe("clips");
    expect(itemNoun("personal", 1)).toBe("video");
    expect(itemNoun("adult_movie", 2)).toBe("movies");
  });
});

describe("library tabs", () => {
  it("lists Recommended first, Albums/Songs/Playlists for music", () => {
    expect(libraryTabs("movie").map((t) => t.label)).toEqual(["Recommended", "Library", "Collections", "Genres"]);
    expect(libraryTabs("music").map((t) => t.label)).toEqual(["Recommended", "Albums", "Songs", "Playlists", "Collections", "Genres"]);
  });
  it("opens on the address's tab, a browse address, the last tab, else Recommended", () => {
    expect(startTab("", "movie", null)).toBe("recommended");
    expect(startTab("", "movie", "genres")).toBe("genres");
    expect(startTab("?tab=collections", "movie", "genres")).toBe("collections");
    expect(startTab("?genre=Comedy", "movie", "recommended")).toBe("library");
    expect(startTab("?tab=albums", "music", null)).toBe("library");
    expect(startTab("?tab=songs", "movie", null)).toBe("recommended");
    expect(startTab("", "movie", "songs")).toBe("recommended");
  });
});
