import { describe, expect, it } from "vitest";
import type { AnalysisTask, Library } from "../api";
import { hasReleasedRow, libraryChanges } from "./LibraryEditor";

const lib: Library = {
  id: 1,
  name: "Music",
  media_type: "music",
  paths: ["/mnt/a/music"],
  created_at: "",
  prefer_local_metadata: false,
  retry_not_found_days: 7,
  unrated_min_age: null,
  analysis: { fingerprint: false },
  on_home: true,
};
const tasks: AnalysisTask[] = [
  { id: "fingerprint", media_types: ["music"], default: true, built: true, on: true },
  { id: "loudness", media_types: ["music"], default: true, built: false, on: true },
];
const same = { kind: "music" as const, name: "Music", paths: ["/mnt/a/music"], preferLocal: false, retry: 7, unrated: null, analysis: { fingerprint: false }, onHome: true, subtitleLanguages: null, videoEvents: true, videoDates: true, bookSeries: true };

describe("library popup", () => {
  it("sends nothing when nothing changed", () => {
    expect(libraryChanges(lib, same, tasks)).toEqual({});
    expect(libraryChanges(lib, { ...same, name: " Music " }, tasks)).toEqual({});
  });

  it("sends only what changed, folders whole", () => {
    expect(
      libraryChanges(lib, { ...same, name: "Songs", paths: ["/mnt/a/music", "/mnt/b/music"], unrated: 0, analysis: {} }, tasks),
    ).toEqual({ name: "Songs", paths: ["/mnt/a/music", "/mnt/b/music"], unrated_min_age: 0, analysis: { fingerprint: null } });
    expect(libraryChanges(lib, { ...same, preferLocal: true, retry: 0 }, tasks)).toEqual({ prefer_local_metadata: true, retry_not_found_days: 0 });
  });

  it("sends subtitle languages only when they changed", () => {
    expect(libraryChanges(lib, { ...same, subtitleLanguages: ["eng", "jpn"] }, tasks)).toEqual({ subtitle_languages: ["eng", "jpn"] });
    expect(libraryChanges({ ...lib, subtitle_languages: ["eng"] }, { ...same, subtitleLanguages: null }, tasks)).toEqual({ subtitle_languages: null });
  });

  it("sends Show on Home only when it changed", () => {
    expect(libraryChanges(lib, { ...same, onHome: false }, tasks)).toEqual({ on_home: false });
    expect(libraryChanges(lib, { ...same, onHome: null }, tasks)).toEqual({});
  });

  it("leaves tasks that aren't built alone", () => {
    expect(libraryChanges(lib, { ...same, analysis: { fingerprint: false, loudness: false } }, tasks)).toEqual({});
  });
});

describe("Recently released setting", () => {
  it("shows for libraries with release dates", () => {
    for (const k of ["movie", "tv", "musicvideo", "music", "audiobook", "book", "comic", "adult_movie"]) expect(hasReleasedRow(k)).toBe(true);
    for (const k of ["picture", "personal", "adult_clip", undefined]) expect(hasReleasedRow(k)).toBe(false);
  });

  it("sends home video switches only for personal videos and adult clips", () => {
    const home = { ...lib, kind: "personal" as const, video_events: true, video_dates: true };
    const f = { ...same, kind: "personal" as const };
    expect(libraryChanges(home, { ...f, videoEvents: false }, tasks).video_events).toBe(false);
    expect(libraryChanges(home, { ...f, videoEvents: false }, tasks).video_dates).toBeUndefined();
    expect(libraryChanges(home, { ...f, videoDates: false }, tasks).video_dates).toBe(false);
    expect(libraryChanges(lib, { ...same, videoEvents: false }, tasks)).toEqual({});
  });
});
