import { describe, expect, it } from "vitest";
import type { Library } from "./api";
import { overlaps, sharedNote, spaceLine, totalLine } from "./space";

const lib = (id: number, name: string, paths: string[], media_type: Library["media_type"] = "movie"): Library => ({
  id,
  name,
  media_type,
  paths,
  created_at: "",
  prefer_local_metadata: false,
});

describe("space used", () => {
  const now = new Date("2026-11-30T19:00:00Z");
  it("says what a library holds as of its last scan", () => {
    const s = { library_id: 1, titles: 312, files: 3104, bytes: 48_200_000_000, shared_bytes: 0, scanned_at: "2026-11-30T17:00:00Z" };
    expect(spaceLine(lib(1, "Music", ["/m"], "music"), s, now)).toBe("312 albums · 3,104 files · 48.2 GB, as of the last scan (2 hours ago)");
    expect(spaceLine(lib(1, "Films", ["/m"]), { ...s, titles: 1, files: 1, scanned_at: undefined }, now)).toBe(
      "1 movie · 1 file · 48.2 GB. Scan to bring this up to date",
    );
    expect(sharedNote(s)).toBe("");
    expect(sharedNote({ ...s, shared_bytes: 1_000_000_000 })).toMatch(/^1\.0 GB of it is the same files/);
  });

  it("totals every library with each file once", () => {
    const u = {
      libraries: [
        { library_id: 1, titles: 2, files: 2, bytes: 1500, shared_bytes: 1000 },
        { library_id: 2, titles: 1, files: 1, bytes: 1000, shared_bytes: 1000 },
      ],
      files: 2,
      bytes: 1500,
    };
    expect(totalLine(u, 2)).toBe("All libraries: 2 files · 1.5 KB, files reached by two paths counted once (1.0 KB less than adding up the libraries).");
    expect(totalLine({ ...u, libraries: [u.libraries[0]] }, 1)).toBe("");
  });

  it("finds libraries set up sharing folders", () => {
    const o = overlaps([lib(1, "Movies", ["/mnt/a"]), lib(2, "Kids", ["/mnt/a/kids"]), lib(3, "TV", ["/mnt/tv"]), lib(4, "Docs", ["/mnt/aa"])]);
    expect(o.get(1)).toEqual(["Kids"]);
    expect(o.get(2)).toEqual(["Movies"]);
    expect(o.has(3) || o.has(4)).toBe(false);
  });
});
