import { describe, expect, it } from "vitest";
import { groupOrders } from "./components/EpisodeOrder";
import { rematchSummary } from "./pages/LibraryPage";
import { sourceCredit } from "./pages/TitlePage";
import { RETRY_CHOICES } from "./pages/SettingsPage";

describe("better matching", () => {
  it("groups episode orders by source, TMDb first", () => {
    const g = groupOrders([
      { id: "tmdb", name: "Aired order", source: "TMDb" },
      { id: "tvdb:dvd", name: "DVD order", source: "TheTVDB" },
      { id: "tmdb-group:x", name: "DVD Order", source: "TMDb" },
    ]);
    expect(g.map(([s, l]) => `${s}:${l.length}`)).toEqual(["TMDb:2", "TheTVDB:1"]);
  });
  it("counts close matches to check", () => {
    expect(rematchSummary({ matched: 3, not_found: 1, errors: 0, review: 2, messages: [] }, "music")).toContain(
      "2 close matches to check with Fix match",
    );
  });
  it("credits TheTVDB for its episode orders", () => {
    expect(sourceCredit({ match_status: "matched", episode_order: "tvdb:dvd" })).toBe("Episode details from TheTVDB");
    expect(sourceCredit({ match_status: "matched", episode_order: "tmdb-group:x" })).toBe("");
  });
  it("retries weekly by default, and can stop", () => {
    expect(RETRY_CHOICES.find(([d]) => d === 7)?.[1]).toBe("Every week");
    expect(RETRY_CHOICES.some(([d]) => d === 0)).toBe(true);
  });
});
