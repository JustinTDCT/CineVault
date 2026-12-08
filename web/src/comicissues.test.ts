import { describe, expect, it } from "vitest";
import { issueDate } from "./pages/ComicIssues";
describe("comic issue dates", () => {
  it("reads as exact as it's known", () => {
    expect(issueDate({ release_date: "2012-05-16", release_precision: "day" })).toBe("16 May 2012");
    expect(issueDate({ release_date: "2012-04-01", release_precision: "month" })).toBe("Apr 2012");
    expect(issueDate({ release_date: "2012-01-01", release_precision: "year" })).toBe("2012");
    expect(issueDate({})).toBe("");
  });
});
