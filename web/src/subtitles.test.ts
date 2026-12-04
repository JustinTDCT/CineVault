import { describe, expect, it } from "vitest";
import { cueCSS, offsetLabel, pickInitial, prefFor, type SubtitleTrack } from "./subtitles";

const t = (id: string, language: string, more: Partial<SubtitleTrack> = {}): SubtitleTrack => ({ id, label: id, language, codec: "subrip", text: true, ...more });

describe("subtitles", () => {
  const tracks = [
    t("s0", "eng", { forced: true }),
    t("s1", "eng"),
    t("s2", "eng", { sdh: true }),
    t("s3", "fra", { forced: true, default: true }),
    t("s4", "eng", { commentary: true }),
  ];

  it("starts with the remembered language, ordinary over forced and commentary", () => {
    expect(pickInitial(tracks, { language: "eng", sdh: false })?.id).toBe("s1");
    expect(pickInitial(tracks, { language: "eng", sdh: true })?.id).toBe("s2");
  });

  it("stays off when off was chosen, else shows a default forced track", () => {
    expect(pickInitial(tracks, { language: "", sdh: false })).toBeUndefined();
    expect(pickInitial(tracks, null)?.id).toBe("s3");
    expect(pickInitial(tracks, { language: "deu", sdh: false })?.id).toBe("s3");
    expect(pickInitial([t("s0", "eng")], null)).toBeUndefined();
  });

  it("remembers the language", () => {
    expect(prefFor(tracks[2])).toEqual({ language: "eng", sdh: true });
    expect(prefFor(undefined)).toEqual({ language: "", sdh: false });
  });

  it("styles cues and labels the timing", () => {
    expect(cueCSS({ size: "large", colour: "yellow", background: "solid" })).toContain("font-size: 135%; color: #ffe24a; background-color: #000");
    expect(offsetLabel(0)).toBe("On time");
    expect(offsetLabel(1.5)).toBe("+1.5 s");
    expect(offsetLabel(-2)).toBe("−2 s");
  });
});
