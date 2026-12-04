import { describe, expect, it } from "vitest";
import type { AnalysisTask, Library } from "./api";
import { OPTION_TEXT, TASK_TEXT, effective, fingerprintCounts, kindOn, needsOff, overrideNote, phashCounts, phashNow, serverOn, tasksFor } from "./analysis";
import { parseRoute } from "./router";

const fp: AnalysisTask = { id: "fingerprint", media_types: ["music", "musicvideo"], default: true, built: true, on: false };
const phash: AnalysisTask = {
  id: "phash",
  media_types: ["movie", "tv", "musicvideo"],
  default: true,
  built: true,
  gather: true,
  on: true,
  options: [{ id: "phash_deep", default: false, on: false }],
};
const dupes: AnalysisTask = { id: "duplicates", media_types: ["movie", "tv", "musicvideo"], default: true, built: false, needs: "phash", on: true };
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
    for (const id of ["phash", "frames", "duplicates", "fingerprint", "intros", "thumbnails", "chapter_images", "loudness", "commercials"]) {
      expect(TASK_TEXT[id]?.label).toBeTruthy();
    }
    expect(OPTION_TEXT.phash_deep.label).toBe("Deep scan");
    expect(TASK_TEXT.fingerprint.off).toMatch(/less accurate/);
    expect(TASK_TEXT.phash.offList?.join(" ")).toMatch(/duplicate/);
    expect(TASK_TEXT.frames.offList?.join(" ")).toMatch(/previews/);
  });

  it("lets a library override the server", () => {
    const music = lib(1, "Music", "music");
    expect(effective(fp, music)).toBe(false);
    expect(effective(fp, lib(2, "Kids Music", "music", { fingerprint: true }))).toBe(true);
    expect(tasksFor([fp, phash], "music")).toEqual([fp]);
    expect(tasksFor([fp, phash], "book")).toEqual([]);
  });

  it("chooses for the server, each kind of library, and each library", () => {
    const settings = { tasks: [fp, phash, dupes], types: { movie: { phash: false, phash_deep: true } } };
    expect(serverOn(settings.tasks, "phash_deep")).toBe(false);
    expect(kindOn(settings, "movie", "phash")).toBe(false);
    expect(kindOn(settings, "tv", "phash")).toBe(true);
    expect(kindOn(settings, "movie", "phash_deep")).toBe(true);
    expect(effective(phash, lib(1, "Films", "movie"), settings.types)).toBe(false);
    expect(effective(phash, lib(1, "Films", "movie", { phash: true }), settings.types)).toBe(true);
    expect(overrideNote(phash, [lib(2, "Kids", "tv", { phash: false })], settings.types, { movie: "Movies" })).toBe("Off for Movies; Off in Kids");
  });

  it("makes a feature manual while what it needs is off", () => {
    expect(needsOff(dupes, [phash, dupes])).toBeUndefined();
    expect(needsOff(dupes, [{ ...phash, on: false }, dupes])?.id).toBe("phash");
    expect(needsOff(fp, [phash])).toBeUndefined();
  });

  it("says how gathering pHashes is going", () => {
    expect(phashCounts({ files: 10, hashed: 4, deep: 1, failed: 1, waiting: 5 })).toBe(
      "4 of 10 videos fingerprinted · 1 deep scanned · 1 couldn't be read · 5 waiting",
    );
    expect(phashCounts({ files: 2, hashed: 2, waiting: 0 })).toBe("2 of 2 videos fingerprinted · 0 waiting");
    expect(phashNow({ current: "/m/Alien (1979)/Alien.mkv", deep: true })).toBe("Deep scanning Alien.mkv.");
    expect(phashNow({ waiting: "A scan or match is running" })).toBe("Paused: a scan or match is running.");
    expect(phashNow({})).toBe("");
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
