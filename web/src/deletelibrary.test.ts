import { describe, expect, it } from "vitest";
import { deletedSummary, keptSummary, KEEP_NOTHING, KEEP_OPTIONS } from "./components/DeleteLibrary";
import type { Library } from "./api";

const movies: Library = { id: 1, name: "Movies", media_type: "movie", paths: ["/m"], created_at: "", prefer_local_metadata: false };

describe("deleting a library", () => {
  it("keeps nothing by default", () => {
    expect(Object.values(KEEP_NOTHING).every((v) => v === false)).toBe(true);
    expect(KEEP_OPTIONS.map((o) => o.id).sort()).toEqual(Object.keys(KEEP_NOTHING).sort());
  });
  it("says what went and what was kept", () => {
    expect(deletedSummary({ titles: 120, kept: 0, kept_overlays: false }, movies)).toBe("Deleted Movies and its 120 movies.");
    const s = deletedSummary({ titles: 120, kept: 1, kept_overlays: true }, movies);
    expect(s).toContain("Kept what you ticked for 1 title:");
    expect(s).toContain("overlay layout waits");
  });
  it("says what is waiting", () => {
    expect(keptSummary({ titles: 0, overlays: [] })).toBe("");
    expect(keptSummary({ titles: 1, overlays: [] })).toContain("1 title from deleted libraries is waiting for its files");
    expect(keptSummary({ titles: 3, overlays: [{ library_name: "Movies", media_type: "movie" }] })).toContain("layouts waiting for a new library: Movies.");
  });
});
