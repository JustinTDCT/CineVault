import { describe, expect, it } from "vitest";
import { LETTERS, letterFromSearch } from "./pages/LibraryPage";
import { parseRoute } from "./router";

describe("library browsing", () => {
  it("reads the starting letter from the address", () => {
    expect(letterFromSearch("?from=b")).toBe("B");
    expect(letterFromSearch("?from=Z&scan=1")).toBe("Z");
    expect(letterFromSearch("")).toBe("");
    expect(letterFromSearch("?from=#")).toBe("");
    expect(letterFromSearch("?from=ab")).toBe("");
    expect(letterFromSearch("?from=1")).toBe("");
  });
  it("offers # then A to Z", () => {
    expect(LETTERS).toHaveLength(27);
    expect(LETTERS[0]).toBe("#");
    expect(LETTERS[26]).toBe("Z");
  });
  it("has an About page in Settings", () => {
    expect(parseRoute("/settings/about")).toEqual({ page: "settings", section: "about" });
  });
});
