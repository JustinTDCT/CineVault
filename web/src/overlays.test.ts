import { describe, expect, it } from "vitest";
import type { Title } from "./api";
import { defaultLayout, layoutOf, newItem, overlayPieces, overlaysFor } from "./overlays";
import { sameLayout, tidyLayout } from "./components/OverlayDesigner";

const v = (o: object) => ({ id: 1, path: "/m.mkv", size_bytes: 1, edition_locked: false, missing: false, ...o });
const title = (o: Partial<Title> = {}) =>
  ({
    id: 1, library_id: 1, media_type: "movie", name: "Pitch Black", year: 2000, rating: 6.8, match_status: "matched",
    editions: [{ id: 1, edition_type_id: "directors_cut", display_name: "Director's Cut", short_label: "DC",
      versions: [v({ width: 3840, height: 2160, hdr: "HDR10", video_codec: "hevc", audio_codec: "truehd", audio_channels: 8 })] }],
    ...o,
  }) as unknown as Title;

describe("poster overlays", () => {
  it("read a title like Plex's poster", () => {
    const t = title();
    expect(overlayPieces(t, newItem("quality"))).toEqual([{ kind: "pill", text: "4K HDR", tone: "hdr" }]);
    expect(overlayPieces(t, newItem("edition"))).toEqual([{ kind: "pill", text: "DIRECTOR'S CUT" }]);
    expect(overlayPieces(t, newItem("ratings"))).toEqual([{ kind: "rating", source: "TMDb", value: "68%" }]);
    expect(overlayPieces(t, newItem("audio"))).toEqual([{ kind: "pill", text: "TrueHD 7.1" }]);
    expect(overlayPieces(t, { type: "quality", options: { resolution: true, hdr: false, codec: true } })).toEqual([
      { kind: "pill", text: "4K", tone: "plain" },
      { kind: "pill", text: "HEVC" },
    ]);
  });
  it("say nothing when there's nothing to say", () => {
    const hd = title({ rating: undefined, editions: [{ id: 2, edition_type_id: "theatrical", display_name: "Theatrical", short_label: "Th", versions: [v({ width: 1920, height: 1080 })] }] as Title["editions"] });
    expect(overlayPieces(hd, { type: "quality", options: { resolution: true, only_4k: true } })).toEqual([]);
    expect(overlayPieces(hd, newItem("edition"))).toEqual([]);
    expect(overlayPieces(hd, newItem("ratings"))).toEqual([]);
    expect(overlayPieces(hd, newItem("new"), new Date())).toEqual([]);
  });
  it("count editions, mark new and verified titles", () => {
    const two = title({ editions: [...title().editions, { id: 3, edition_type_id: "theatrical", display_name: "Theatrical", short_label: "Th", versions: [v({})] }] as Title["editions"] });
    expect(overlayPieces(two, newItem("edition"))).toEqual([{ kind: "pill", text: "2 editions" }]);
    const now = new Date("2026-11-28T12:00:00Z");
    expect(overlayPieces(title({ added_at: "2026-11-20T00:00:00Z" }), newItem("new"), now)).toEqual([{ kind: "pill", text: "NEW", tone: "new" }]);
    expect(overlayPieces(title({ cache_state: "cached" }), newItem("cache"))).toEqual([{ kind: "pill", text: "✓ Verified", tone: "good" }]);
  });
  it("offer what fits the library", () => {
    expect(overlaysFor("book").map((o) => o.type)).toEqual(["year", "new", "cache", "series"]);
    expect(overlaysFor("movie").map((o) => o.type)).toContain("ratings");
    expect(layoutOf({ media_type: "movie", poster_overlays: null }, "movie")).toEqual(defaultLayout("movie"));
    expect(layoutOf({ media_type: "movie", poster_overlays: { top: [newItem("year")] } }, "movie")).toEqual({ top: [newItem("year")] });
  });
  it("save only drawn spots", () => {
    expect(tidyLayout({ top: [], right: [newItem("ratings")] })).toEqual({ right: [newItem("ratings")] });
    expect(sameLayout({ ...defaultLayout("movie"), top: [] }, defaultLayout("movie"))).toBe(true);
  });
});
