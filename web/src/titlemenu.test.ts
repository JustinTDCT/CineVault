import { describe, expect, it } from "vitest";
import type { Title } from "./api";
import { titleMenuItems } from "./components/TitleMenu";
import { searchesByArtist, titleLocation } from "./components/FixMatch";

const noop = () => {};
const act = { play: noop, open: noop, refresh: noop, fixMatch: noop, edit: noop, lock: noop, report: noop };
const base = { id: 1, library_id: 1, name: "Aliens", match_status: "matched", editions: [] } as unknown as Title;
const labels = (t: Partial<Title>, onTitlePage = false) =>
  titleMenuItems({ ...base, ...t } as Title, act, { onTitlePage }).flatMap((i) => (i.kind === "item" ? [`${i.label}${i.soon ? "*" : ""}`] : ["—"]));

describe("a title's menu", () => {
  it("lists Plex's actions, with the ones not built marked", () => {
    expect(labels({ media_type: "movie", cache_state: "cached" })).toEqual([
      "Play", "Add to watchlist*", "Play next*", "Add to queue*", "Play trailer*", "Share…*", "—",
      "Mark as watched*", "Match again", "Fix match…", "Unmatch*", "Edit…", "Lock", "Analyze*", "Optimize…*", "Download file*", "Delete…*", "—",
      "View play history*", "Report a mistake…", "Get info",
    ]);
  });
  it("fits the kind of title", () => {
    const book = labels({ media_type: "book", match_status: "not_found", locked: true });
    expect(book[0]).toBe("Open");
    expect(book).toContain("Match");
    expect(book).toContain("Unlock");
    expect(book).toContain("Mark as finished*");
    expect(book).not.toContain("Play trailer*");
    expect(book).not.toContain("Analyze*");
    expect(book).not.toContain("Report a mistake…");
  });
  it("leaves out Open and Get info on the title's own page", () => {
    const own = labels({ media_type: "movie" }, true);
    expect(own).not.toContain("Play");
    expect(own).not.toContain("Get info");
  });
});

describe("Fix match", () => {
  it("asks for an artist or author where the source needs one", () => {
    expect(["movie", "tv", "comic"].map(searchesByArtist)).toEqual([false, false, false]);
    expect(["musicvideo", "music", "book", "audiobook"].every(searchesByArtist)).toBe(true);
  });
  it("shows the title's first file", () => {
    const t = { ...base, editions: [{ versions: [] }, { versions: [{ path: "/movies/Aliens (1986).mkv" }] }] } as unknown as Title;
    expect(titleLocation(t)).toBe("/movies/Aliens (1986).mkv");
    expect(titleLocation(base)).toBe("");
  });
});
