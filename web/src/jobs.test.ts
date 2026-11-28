import { describe, expect, it } from "vitest";
import type { Job } from "./api";
import { isActive, jobFor, jobLine, percent, pollEvery } from "./jobs";

const job = (over: Partial<Job>): Job => ({
  id: 1, library_id: 4, library_name: "Music", media_type: "music", kind: "scan", state: "running",
  step: "Reading files", done: 0, total: 0, queued_at: "", ...over,
});

describe("jobs", () => {
  it("says how far a job has got", () => {
    expect(jobLine(job({ step: "Finding files", done: 0 }))).toBe("Finding files…");
    expect(jobLine(job({ step: "Finding files", done: 375 }))).toBe("Finding files: 375 so far");
    expect(jobLine(job({ step: "Matching on MusicBrainz", done: 22, total: 50 }))).toBe("Matching on MusicBrainz: 23 of 50");
    expect(jobLine(job({ step: "Reading files", done: 624, total: 624 }))).toBe("Reading files: 624 of 624");
    expect(percent(job({ done: 23, total: 50 }))).toBe(46);
    expect(percent(job({ done: 3, total: 0 }))).toBeNull();
    expect(percent(job({ state: "queued", total: 10 }))).toBeNull();
  });
  it("says what a waiting job waits for", () => {
    const running = job({ id: 1, library_name: "Movies" });
    const waiting = job({ id: 2, state: "queued" });
    expect(jobLine(waiting, [running, waiting])).toBe("Waiting for Movies to finish");
    expect(jobLine(waiting, [waiting])).toBe("Waiting to start");
  });
  it("says how it ended", () => {
    expect(jobLine(job({ state: "done", kind: "rematch" }))).toBe("Match again finished");
    expect(jobLine(job({ state: "failed", error: "scan failed: no such folder" }))).toBe("scan failed: no such folder");
    expect(jobLine(job({ state: "stopped" }))).toBe("Scan stopped");
  });
  it("finds a library's job, active first", () => {
    const list = [job({ id: 1, state: "done" }), job({ id: 3, state: "done" }), job({ id: 2, library_id: 5 })];
    expect(jobFor(list, 4)?.id).toBe(3);
    expect(jobFor([...list, job({ id: 4, state: "queued" })], 4)?.id).toBe(4);
    expect(jobFor(list, 9)).toBeUndefined();
    expect(isActive(job({ state: "queued" }))).toBe(true);
  });
  it("polls often only while something runs", () => {
    expect(pollEvery([job({})])).toBeLessThan(2000);
    expect(pollEvery([job({ state: "done" })])).toBeGreaterThan(10000);
  });
});
