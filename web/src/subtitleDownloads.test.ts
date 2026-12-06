import { describe, expect, it } from "vitest";
import { languageNames, matchLabel, resultFacts, type ScoredSubtitle } from "./subtitleDownloads";

const r = (more: Partial<ScoredSubtitle>): ScoredSubtitle => ({ id: "os-1", provider: "opensubtitles", language: "eng", format: "srt", score: 0, reasons: [], ...more });

describe("subtitle downloads", () => {
  it("names languages", () => {
    expect(languageNames(["eng", "jpn", "xyz"], [{ code: "eng", name: "English" }, { code: "jpn", name: "Japanese" }])).toBe("English, Japanese, XYZ");
  });
  it("says how good a match is", () => {
    expect(matchLabel(r({ hash_match: true, score: 100 }))).toBe("Exact match");
    expect(matchLabel(r({ score: 70 }))).toBe("Good match");
    expect(matchLabel(r({ score: 20 }))).toBe("Same film");
    expect(matchLabel(r({ score: -30 }))).toBe("Weak match");
  });
  it("lists a result's facts", () => {
    expect(resultFacts(r({ sdh: true, ai_translated: true, downloads: 48211, uploaded: "2014-03-02T10:20:00Z" }))).toBe(
      "SDH · 48,211 downloads · uploaded 2014",
    );
  });
});
