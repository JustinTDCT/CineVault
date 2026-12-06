import { describe, expect, it } from "vitest";
import type { Play, Title } from "./api";
import { titleMenuItems } from "./components/TitleMenu";
import { isInProgress } from "./home";
import { parseRoute } from "./router";
import {
  episodesWatched,
  playLength,
  playWhat,
  playWho,
  readSpeed,
  speedKey,
  stepSpeed,
  storeSpeed,
  watchedActions,
} from "./watching";

const noop = () => {};
const base = { id: 1, library_id: 1, name: "Aliens", match_status: "matched", editions: [] } as unknown as Title;
const act = {
  play: noop, open: noop, refresh: noop, fixMatch: noop, edit: noop, lock: noop, report: noop,
  setWatched: noop, setWatchlist: noop, removeFromContinue: noop, history: noop,
};
const labels = (t: Partial<Title>) =>
  titleMenuItems({ ...base, ...t } as Title, act).flatMap((i) => (i.kind === "item" && !i.soon ? [i.label] : []));

describe("the title menu's own marks", () => {
  it("offers watched, watchlist and history, built", () => {
    const l = labels({ media_type: "movie" });
    expect(l).toContain("Add to watchlist");
    expect(l).toContain("Mark as watched");
    expect(l).not.toContain("Mark as unwatched");
    expect(l).toContain("View play history");
    expect(l).not.toContain("Remove from Continue");
  });
  it("turns round once watched or listed", () => {
    const l = labels({ media_type: "movie", watched: true, on_watchlist: true });
    expect(l).toContain("Remove from watchlist");
    expect(l).toContain("Mark as unwatched");
    expect(l).not.toContain("Mark as watched");
  });
  it("gives a show part way through both", () => {
    const l = labels({ media_type: "tv", watched_episodes: 2, episode_count: 8 });
    expect(l).toContain("Mark as watched");
    expect(l).toContain("Mark as unwatched");
  });
  it("says finished for books and has nothing for albums", () => {
    expect(labels({ media_type: "book" })).toContain("Mark as finished");
    expect(labels({ media_type: "comic", watched: true })).toContain("Mark as not finished");
    const album = labels({ media_type: "music" });
    expect(album.some((x) => /watch|finished/i.test(x))).toBe(false);
  });
  it("offers Remove from Continue only part way through", () => {
    const at = (pos: number, off = false) =>
      labels({ media_type: "movie", progress: { version_id: 1, position_seconds: pos, duration_seconds: 100, updated_at: "", off_continue: off } });
    expect(at(50)).toContain("Remove from Continue");
    expect(at(99)).not.toContain("Remove from Continue");
    expect(at(50, true)).not.toContain("Remove from Continue");
  });
});

describe("Continue", () => {
  it("leaves out a title removed from it", () => {
    const t = { media_type: "movie", progress: { version_id: 1, position_seconds: 50, duration_seconds: 100, updated_at: "" } } as Title;
    expect(isInProgress(t)).toBe(true);
    expect(isInProgress({ ...t, progress: { ...t.progress!, off_continue: true } })).toBe(false);
  });
});

describe("watched lines", () => {
  it("counts a show's episodes", () => {
    expect(episodesWatched({ media_type: "tv", watched_episodes: 3, episode_count: 8 })).toBe("3 of 8 watched");
    expect(episodesWatched({ media_type: "tv", watched_episodes: 8, episode_count: 8, watched: true })).toBe("");
    expect(episodesWatched({ media_type: "movie", watched_episodes: 3, episode_count: 8 })).toBe("");
    expect(watchedActions({ media_type: "picture" })).toEqual({});
  });
});

describe("play history", () => {
  const p = { id: 1, title_name: "3 Body Problem", viewer_name: "Bob", source: "guest", started_at: "", last_at: "", seconds: 2700 } as Play;
  it("says what, who and how long", () => {
    expect(playWhat({ ...p, season_number: 1, episode_number: 2, episode_name: "Red Coast" })).toBe("S1 E2 · Red Coast");
    expect(playWhat({ ...p, media_type: "movie", edition: "Director's Cut" })).toBe("Director's Cut");
    expect(playWhat({ ...p, media_type: "book", edition: "Default" })).toBe("");
    expect(playWho(p)).toBe("Bob (guest)");
    expect(playWho({ ...p, source: "household" })).toBe("Bob");
    expect(playLength(p)).toBe("45 min");
    expect(playLength({ seconds: 20 })).toBe("Under a minute");
  });
  it("has its pages", () => {
    expect(parseRoute("/history")).toEqual({ page: "history" });
    expect(parseRoute("/watchlist")).toEqual({ page: "watchlist" });
  });
});

describe("playback speed", () => {
  it("is remembered per profile, and only the speeds on the list", () => {
    const m = new Map<string, string>();
    const st = { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v), removeItem: (k: string) => void m.delete(k) };
    const k = speedKey(7);
    expect(k).toBe("cv-speed-7");
    expect(readSpeed(k, st)).toBe(1);
    storeSpeed(k, 1.5, st);
    expect(readSpeed(k, st)).toBe(1.5);
    expect(readSpeed(speedKey(8), st)).toBe(1);
    storeSpeed(k, 1, st);
    expect(m.has(k)).toBe(false);
    m.set(k, "9");
    expect(readSpeed(k, st)).toBe(1);
  });
  it("steps along the list and stops at its ends", () => {
    expect(stepSpeed(1, 1)).toBe(1.25);
    expect(stepSpeed(1, -1)).toBe(0.75);
    expect(stepSpeed(2, 1)).toBe(2);
    expect(stepSpeed(0.5, -1)).toBe(0.5);
    expect(stepSpeed(1.1, 1)).toBe(1.25);
  });
});
