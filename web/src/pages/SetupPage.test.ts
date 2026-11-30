import { describe, expect, it } from "vitest";
import type { AnalysisTask } from "../api";
import { cleanFolder, newForm } from "../components/LibraryFields";
import { createRequest } from "./SetupPage";

const tasks: AnalysisTask[] = [
  { id: "fingerprint", media_types: ["music", "musicvideo"], default: true, built: true, on: true },
  { id: "phash", media_types: ["movie"], default: true, built: false, on: true },
];

describe("add a library", () => {
  it("names it after its kind when no name is typed, and sends only what differs", () => {
    expect(createRequest({ ...newForm("tv"), paths: ["/mnt/tv"] }, tasks)).toEqual(["TV Shows", "tv", ["/mnt/tv"], {}]);
    expect(
      createRequest(
        { ...newForm("music"), name: " Songs ", paths: ["/a", "/b"], preferLocal: true, retry: 0, unrated: 13, analysis: { fingerprint: false } },
        tasks,
      ),
    ).toEqual(["Songs", "music", ["/a", "/b"], { prefer_local_metadata: true, retry_not_found_days: 0, unrated_min_age: 13, analysis: { fingerprint: false } }]);
  });

  it("drops choices for tasks its kind doesn't have, after the kind changed", () => {
    const [, , , more] = createRequest({ ...newForm("movie"), paths: ["/m"], analysis: { fingerprint: false, phash: false } }, tasks);
    expect(more).toEqual({});
  });

  it("takes typed folders as full paths only", () => {
    expect(cleanFolder(" /mnt/media/ ")).toBe("/mnt/media");
    expect(cleanFolder("/")).toBe("/");
    expect(cleanFolder("media")).toBe("");
  });
});
