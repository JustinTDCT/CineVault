import type { Job } from "./api";

/** Is the job waiting or running? */
export const isActive = (j: Job) => j.state === "queued" || j.state === "running";

/** A library's newest job, active ones first. */
export function jobFor(jobs: Job[], libraryId: number): Job | undefined {
  const mine = jobs.filter((j) => j.library_id === libraryId);
  return mine.find(isActive) ?? mine.sort((a, b) => b.id - a.id)[0];
}

/** How far a job has got, 0–100, or null when it can't be told yet. */
export function percent(j: Job): number | null {
  if (j.state !== "running" || j.total <= 0) return null;
  return Math.max(0, Math.min(100, Math.round((j.done / j.total) * 100)));
}

const VERB = { scan: "Scan", match: "Match", rematch: "Match again" } as const;

/** The progress line: "Matching on MusicBrainz: 23 of 50". */
export function jobLine(j: Job, jobs: Job[] = []): string {
  if (j.state === "queued") {
    const running = jobs.find((x) => x.state === "running" && x.id !== j.id);
    return running ? `Waiting for ${running.library_name} to finish` : "Waiting to start";
  }
  if (j.state === "running") {
    if (j.total > 0) return `${j.step}: ${Math.min(j.done + 1, j.total)} of ${j.total}`;
    if (j.done > 0) return `${j.step}: ${j.done} so far`;
    return `${j.step}…`;
  }
  if (j.state === "stopped") return `${VERB[j.kind]} stopped`;
  if (j.state === "failed") return j.error ?? `${VERB[j.kind]} failed`;
  return `${VERB[j.kind]} finished`;
}

/** How often to ask for jobs: often while one runs, rarely otherwise. */
export function pollEvery(jobs: Job[]): number {
  return jobs.some(isActive) ? 1500 : 15000;
}
