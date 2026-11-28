import { describe, expect, it } from "vitest";
import { pathSteps } from "./components/FolderPicker";

describe("folder picker trail", () => {
  it("splits a path into steps", () => {
    expect(pathSteps("/")).toEqual([{ label: "/", path: "/" }]);
    expect(pathSteps("/mnt/cinevault/TV Shows")).toEqual([
      { label: "/", path: "/" },
      { label: "mnt", path: "/mnt" },
      { label: "cinevault", path: "/mnt/cinevault" },
      { label: "TV Shows", path: "/mnt/cinevault/TV Shows" },
    ]);
  });
});
