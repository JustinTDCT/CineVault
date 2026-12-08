import { describe, expect, it } from "vitest";
import {
  addToQueue,
  clearUpcoming,
  countsAsPlayed,
  keyed,
  moveItem,
  nextIndex,
  playNext,
  readPrefs,
  removeAt,
  setShuffle,
  songsSummary,
  startQueue,
  storePrefs,
  type QueueSong,
} from "./music";

const songs = (n: number): QueueSong[] => keyed(Array.from({ length: n }, (_, i) => ({ versionId: i + 1, title: `S${i + 1}`, artist: "A", album: "B" })));
const titles = (q: { items: QueueSong[] }) => q.items.map((x) => x.title).join(",");
// A fixed "random" so shuffles are predictable: always the first choice.
const first = () => 0;

describe("the play queue", () => {
  it("starts in order, or shuffled with the chosen song first", () => {
    const s = songs(4);
    expect(titles(startQueue(s, 2, false))).toBe("S1,S2,S3,S4");
    expect(startQueue(s, 2, false).index).toBe(2);
    const q = startQueue(s, 2, true, first);
    expect(q.items[0].title).toBe("S3");
    expect(q.index).toBe(0);
    expect(new Set(q.items.map((x) => x.title)).size).toBe(4);
    expect(startQueue(s, "random", true, first).items).toHaveLength(4);
  });
  it("shuffles what's to come and puts it back", () => {
    const q0 = { ...startQueue(songs(5), 1, false) };
    const on = setShuffle(q0, true, first);
    expect(on.items.slice(0, 2).map((x) => x.title)).toEqual(["S1", "S2"]);
    expect(titles(on)).not.toBe("S1,S2,S3,S4,S5");
    // Played on a little, then shuffle off: the original order after the current song.
    const later = { ...on, index: 2 };
    const current = later.items[2].title;
    const off = setShuffle(later, false);
    expect(off.items[2].title).toBe(current);
    expect(off.items).toHaveLength(5);
    expect(off.shuffle).toBe(false);
  });
  it("plays next, adds to the end, removes and moves", () => {
    let q = startQueue(songs(3), 0, false);
    q = playNext(q, keyed([{ versionId: 9, title: "N", artist: "", album: "" }]));
    expect(titles(q)).toBe("S1,N,S2,S3");
    q = addToQueue(q, keyed([{ versionId: 8, title: "E", artist: "", album: "" }]));
    expect(titles(q)).toBe("S1,N,S2,S3,E");
    q = { ...q, index: 2 }; // playing S2
    q = removeAt(q, 0);
    expect(q.items[q.index].title).toBe("S2");
    q = moveItem(q, 3, 0); // E to the top
    expect(titles(q)).toBe("E,N,S2,S3");
    expect(q.items[q.index].title).toBe("S2");
    expect(titles(clearUpcoming(q))).toBe("E,N,S2");
    // Into an empty queue, it simply starts.
    expect(addToQueue({ items: [], index: 0, shuffle: false }, songs(2)).items).toHaveLength(2);
  });
  it("repeats", () => {
    const end = { ...startQueue(songs(2), 1, false) };
    expect(nextIndex(end, "off", true)).toBeNull();
    expect(nextIndex(end, "all", true)).toBe(0);
    expect(nextIndex(end, "one", true)).toBe(1);
    expect(nextIndex({ ...end, index: 0 }, "one", false)).toBe(1); // pressing Next moves on
  });
  it("counts a play at half the song or 4 minutes", () => {
    expect(countsAsPlayed(100, 200)).toBe(true);
    expect(countsAsPlayed(99, 200)).toBe(false);
    expect(countsAsPlayed(240, 900)).toBe(true);
    expect(countsAsPlayed(29, 29)).toBe(false);
  });
  it("remembers the player's settings", () => {
    const store = new Map<string, string>();
    (globalThis as { localStorage?: unknown }).localStorage = {
      getItem: (k: string) => store.get(k) ?? null,
      setItem: (k: string, v: string) => void store.set(k, v),
    };
    storePrefs({ shuffle: true, repeat: "one", crossfade: 20 }, 7);
    expect(readPrefs(7)).toEqual({ shuffle: true, repeat: "one", crossfade: 12 });
    expect(readPrefs(8)).toEqual({ shuffle: false, repeat: "off", crossfade: 0 });
  });
  it("sums up", () => {
    expect(songsSummary(1, 0)).toBe("1 song");
    expect(songsSummary(12, 2880)).toBe("12 songs · 48 min");
    expect(songsSummary(30, 7500)).toBe("30 songs · 2 h 5 min");
  });
});
