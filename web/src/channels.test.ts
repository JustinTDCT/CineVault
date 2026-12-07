import { describe, expect, it } from "vitest";
import type { Channel, ChannelEntry, Library } from "./api";
import { channelLetters, entryTitle, guideBlock, navOpenKey, neighbours, readNavOpen, rulesSummary, scopeLabel, sizeLine, storeNavOpen } from "./channels";
import { parseRoute } from "./router";

const e = (more: Partial<ChannelEntry>): ChannelEntry =>
  ({ channel_id: 1, start: "2026-12-06T20:00:00Z", seconds: 1800, version_id: 1, title_id: 1, library_id: 1, media_type: "movie", title: "Alien", ...more }) as ChannelEntry;

describe("channels", () => {
  it("has its addresses", () => {
    expect(parseRoute("/guide")).toEqual({ page: "guide" });
    expect(parseRoute("/channels/new")).toEqual({ page: "channelEdit", channelId: 0 });
    expect(parseRoute("/channels/12")).toEqual({ page: "channel", channelId: 12 });
    expect(parseRoute("/channels/12/edit")).toEqual({ page: "channelEdit", channelId: 12 });
    expect(parseRoute("/channels/x")).toEqual({ page: "notFound" });
    expect(parseRoute("/settings/channels")).toEqual({ page: "settings", section: "channels" });
  });
  it("says what's on", () => {
    expect(entryTitle(e({ year: 1979 }))).toBe("Alien (1979)");
    expect(entryTitle(e({ media_type: "tv", title: "3 Body Problem", season: 1, episode: 2, episode_name: "Red Coast" }))).toBe("3 Body Problem · S1 E2 · Red Coast");
    expect(entryTitle(e({ media_type: "music", title: "Hunting High and Low", song: "Take On Me", artist: "a-ha" }))).toBe("Take On Me · a-ha");
    expect(entryTitle(e({ media_type: "musicvideo", title: "Take On Me", artist: "a-ha" }))).toBe("Take On Me · a-ha");
  });
  it("makes letters for a logo", () => {
    expect(channelLetters("MTV")).toBe("MTV");
    expect(channelLetters("80s Music Videos")).toBe("8MV");
    expect(channelLetters("Cartoons")).toBe("CART");
  });
  it("sums up the rules and who it's for", () => {
    const libs = [{ id: 1, name: "Music videos" }, { id: 2, name: "Films" }] as Library[];
    expect(rulesSummary({ groups: [{ libraries: [1], year_from: 1980, year_to: 1989 }, { libraries: [2], genres: ["Comedy"] }], order: "shuffle", rated_up_to: "PG" }, libs)).toBe(
      "Music videos · 1980–1989 or Films · Comedy · Shuffle · up to PG",
    );
    const c = { scope: "shared", share_with: "picked", picks: [3, 4], mine: true } as unknown as Channel;
    expect(scopeLabel(c)).toBe("Shared with 2 people");
    expect(scopeLabel({ ...c, scope: "server" })).toBe("For everyone on this server");
    expect(scopeLabel({ ...c, scope: "shared", added: true, owner_name: "Bob", mine: false })).toBe("Added from Bob");
    expect(sizeLine({ item_count: 0 })).toBe("Nothing matches yet");
    expect(sizeLine({ items: 2, seconds: 7200 })).toBe("2 items · 2 h");
  });
  it("lays out the Guide and changes channel", () => {
    const from = new Date("2026-12-06T20:00:00Z");
    expect(guideBlock(e({ start: "2026-12-06T19:30:00Z", seconds: 3600 }), from, 4)).toEqual({ left: 0, width: 12.5 });
    expect(guideBlock(e({ start: "2026-12-06T22:00:00Z", seconds: 1800 }), from, 4)).toEqual({ left: 50, width: 12.5 });
    const list = [{ id: 1 }, { id: 2 }, { id: 3 }] as Channel[];
    expect(neighbours(list, 1)).toEqual({ up: list[1], down: list[2] });
    expect(neighbours([list[0]], 1)).toEqual({});
  });
});

describe("the side menu's Channels group", () => {
  it("is open by default and remembers being folded, per profile", () => {
    const m = new Map<string, string>();
    const st = { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v), removeItem: (k: string) => void m.delete(k) };
    const k = navOpenKey(7);
    expect(readNavOpen(k, st)).toBe(true);
    storeNavOpen(k, false, st);
    expect(readNavOpen(k, st)).toBe(false);
    expect(readNavOpen(navOpenKey(8), st)).toBe(true);
    storeNavOpen(k, true, st);
    expect(m.size).toBe(0);
  });
});
