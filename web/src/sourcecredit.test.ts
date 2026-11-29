import { describe, expect, it } from "vitest";
import { sourceCredit } from "./pages/TitlePage";

describe("source credit", () => {
  it("credits Google Books and Audible, not the usual sources", () => {
    expect(sourceCredit({ match_status: "matched", match_source: "Google Books" })).toBe("Details from Google Books");
    expect(sourceCredit({ match_status: "matched", match_source: "Audible" })).toBe("Details from Audible");
    expect(sourceCredit({ match_status: "matched", match_source: "Open Library" })).toBe("");
    expect(sourceCredit({ match_status: "matched" })).toBe("");
    expect(sourceCredit({ match_status: "not_found", match_source: "Google Books" })).toBe("");
  });
});
