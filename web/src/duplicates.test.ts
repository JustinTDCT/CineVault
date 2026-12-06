import { describe, expect, it } from "vitest";
import type { DupFile, DupGroup, Library } from "./api";
import { decisionLine, duplicateLibraries, fileFacts, fileTitle, runLine, sections, toDelete } from "./duplicates";
import { parseRoute } from "./router";

const f = (v: number, more: Partial<DupFile> = {}): DupFile =>
  ({ version_id: v, title_id: 1, title_name: "Alien", year: 1979, media_type: "movie", library_id: 1, library_name: "Movies", path: `/m/${v}.mkv`, size_bytes: 4.1e9, ...more }) as DupFile;
const g = (key: string, more: Partial<DupGroup> = {}): DupGroup =>
  ({ key, kind: "same", files: [f(1), f(2)], keep_version_id: 1, can_merge: true, can_delete: true, version_ids: [1, 2], ...more }) as DupGroup;

describe("the Duplicates page", () => {
  it("lives in Settings, and its old address leads there", () => {
    expect(parseRoute("/settings/duplicates")).toEqual({ page: "settings", section: "duplicates" });
    expect(parseRoute("/duplicates")).toEqual({ page: "settings", section: "duplicates" });
  });
  it("looks only in libraries with pHashes", () => {
    const libs = [{ id: 1, media_type: "movie" }, { id: 2, media_type: "music" }, { id: 3, media_type: "picture" }] as Library[];
    expect(duplicateLibraries(libs).map((l) => l.id)).toEqual([1, 3]);
  });
  it("describes a file", () => {
    expect(fileTitle(f(1))).toBe("Alien (1979)");
    expect(fileTitle(f(1, { season: 1, episode: 2, year: 0 }))).toBe("Alien · S1 E2");
    expect(fileTitle(f(1, { gone: true }))).toBe("No longer in the library");
    expect(fileFacts(f(1, { width: 3840, height: 2160, hdr: "HDR10", video_codec: "hevc", bitrate: 8_200_000, duration_seconds: 6960 }))).toBe(
      "4K (3840×2160) · HDR · HEVC · 8.2 Mb/s · 4.1 GB · 1 h 56 min",
    );
  });
  it("sorts groups into to review, delete by hand, and done", () => {
    const s = sections([
      g("a"),
      g("b", { decision: { action: "delete", state: "delete_failed", decided_at: "2026-12-06T10:00:00Z" } }),
      g("c", { decision: { action: "ignore", state: "done", decided_at: "2026-12-06T09:00:00Z" } }),
      g("d", { decision: { action: "merge", state: "done", decided_at: "2026-12-06T11:00:00Z" } }),
    ]);
    expect(s.open.map((x) => x.key)).toEqual(["a"]);
    expect(s.byHand.map((x) => x.key)).toEqual(["b"]);
    expect(s.done.map((x) => x.key)).toEqual(["d", "c"]);
    expect(decisionLine(s.done[1])).toBe("Ignored: not asked again.");
  });
  it("deletes all but the one kept, never what's gone", () => {
    const grp = g("a", { files: [f(1), f(2), f(3, { gone: true })] });
    expect(toDelete(grp, 1).map((x) => x.version_id)).toEqual([2]);
  });
  it("says what a run compared and what it couldn't", () => {
    expect(runLine({ files: 350, deep_files: 350, unhashed: 0 })).toBe("350 files compared, 350 with a Deep scan.");
    expect(runLine({ files: 10, deep_files: 2, unhashed: 1 })).toContain("1 file has no pHash yet");
    expect(runLine({ files: 10, deep_files: 2, unhashed: 0 })).toContain("only between files with a Deep scan");
  });
});
