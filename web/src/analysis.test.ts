import { describe, expect, it } from "vitest";
import type { AnalysisTask, Library } from "./api";
import { TASK_TEXT, effective, fingerprintCounts, librarySummary, overrideNote, tasksFor } from "./analysis";
import { parseRoute } from "./router";

const fp: AnalysisTask = { id: "fingerprint", media_types: ["music", "musicvideo"], default: true, built: true, on: false };
const phash: AnalysisTask = { id: "phash", media_types: ["movie", "tv", "musicvideo"], default: true, built: false, on: true };
const lib = (id: number, name: string, media_type: Library["media_type"], analysis?: Record<string, boolean>): Library => ({
  id,
  name,
  media_type,
  paths: [],
  created_at: "",
  prefer_local_metadata: false,
  analysis,
});

describe("analysis settings", () => {
  it("has wording for every task the server lists", () => {
    for (const id of ["fingerprint", "phash", "intros", "thumbnails", "chapter_images", "loudness", "commercials"]) {
      expect(TASK_TEXT[id]?.label).toBeTruthy();
    }
    expect(TASK_TEXT.fingerprint.off).toMatch(/less accurate/);
    expect(TASK_TEXT.phash.off).toMatch(/duplicates/);
  });

  it("lets a library override the server", () => {
    const music = lib(1, "Music", "music");
    expect(effective(fp, music)).toBe(false);
    expect(effective(fp, lib(2, "Kids Music", "music", { fingerprint: true }))).toBe(true);
    expect(tasksFor([fp, phash], "music")).toEqual([fp]);
    expect(tasksFor([fp, phash], "book")).toEqual([]);
  });

  it("sums up a library's own choices", () => {
    expect(librarySummary([fp, phash], lib(1, "Music", "music"))).toBe("Follows the server's settings.");
    expect(librarySummary([fp, phash], lib(1, "Music", "music", { fingerprint: true }))).toBe(
      "Identify songs by their sound: on. The rest follow the server.",
    );
  });

  it("names the libraries that differ from the server", () => {
    const libs = [lib(1, "Music", "music", { fingerprint: false }), lib(2, "Kids Music", "music", { fingerprint: true }), lib(3, "Films", "movie")];
    expect(overrideNote(fp, libs)).toBe("On in Kids Music");
    expect(overrideNote({ ...fp, on: true }, libs)).toBe("Off in Music");
  });

  it("counts fingerprints", () => {
    expect(fingerprintCounts({ matched: 1043, not_found: 7, ambiguous: 2, failed: 2, waiting: 0 })).toBe(
      "1,043 matched · 7 not found · 2 unsure · 2 couldn't be read · 0 waiting",
    );
    expect(fingerprintCounts({ matched: 5, not_found: 0, waiting: 3 })).toBe("5 matched · 0 not found · 3 waiting");
  });

  it("has its own Settings page", () => {
    expect(parseRoute("/settings/analysis")).toEqual({ page: "settings", section: "analysis" });
  });
});
