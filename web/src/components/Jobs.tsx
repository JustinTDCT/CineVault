import { createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode } from "react";
import { api, type Job } from "../api";
import { isActive, jobLine, percent, pollEvery } from "../jobs";

interface Jobs {
  jobs: Job[];
  /** Ask the server for jobs now (after starting one). */
  refresh: () => void;
  /** Start a scan, match again or stop: the list updates at once. */
  start: (run: () => Promise<Job>) => Promise<Job>;
  stop: (job: Job) => Promise<void>;
}

const JobsContext = createContext<Jobs>({ jobs: [], refresh: () => {}, start: (run) => run(), stop: async () => {} });

export const useJobs = () => useContext(JobsContext);

/** Keeps the list of scans and matches fresh for every page. */
export function JobsProvider({ children }: { children: ReactNode }) {
  const [jobs, setJobs] = useState<Job[]>([]);
  const timer = useRef<number | undefined>(undefined);

  const refresh = useCallback(() => {
    window.clearTimeout(timer.current);
    api.jobs().then(
      (list) => {
        setJobs(list);
        timer.current = window.setTimeout(refresh, pollEvery(list));
      },
      () => {
        timer.current = window.setTimeout(refresh, 5000);
      },
    );
  }, []);

  useEffect(() => {
    refresh();
    return () => window.clearTimeout(timer.current);
  }, [refresh]);

  const start = useCallback(
    async (run: () => Promise<Job>) => {
      const j = await run();
      setJobs((list) => [...list.filter((x) => x.id !== j.id), j]);
      refresh();
      return j;
    },
    [refresh],
  );
  const stop = useCallback(
    async (j: Job) => {
      await api.stopJob(j.id);
      refresh();
    },
    [refresh],
  );
  return <JobsContext.Provider value={{ jobs, refresh, start, stop }}>{children}</JobsContext.Provider>;
}

/** A job's progress: a bar, what it's doing, and Stop. */
export function JobProgress({ job, compact }: { job: Job; compact?: boolean }) {
  const { jobs, stop } = useJobs();
  const [stopping, setStopping] = useState(false);
  const pct = percent(job);
  const active = isActive(job);
  return (
    <div className={`job${compact ? " job--compact" : ""}${active ? "" : " is-finished"}`} role="status" aria-live="polite">
      <div className="job__row">
        <span className="job__line">{jobLine(job, jobs)}</span>
        {pct !== null ? <span className="job__pct">{pct}%</span> : null}
        {active ? (
          <button
            className="cv-btn cv-btn--small"
            disabled={stopping}
            onClick={async () => {
              setStopping(true);
              try {
                await stop(job);
              } finally {
                setStopping(false);
              }
            }}
          >
            {job.state === "queued" ? "Cancel" : stopping ? "Stopping…" : "Stop"}
          </button>
        ) : null}
      </div>
      {active ? (
        <div
          className={`job__bar${pct === null ? " is-unknown" : ""}`}
          role="progressbar"
          aria-valuemin={0}
          aria-valuemax={100}
          aria-valuenow={pct ?? undefined}
          aria-label={jobLine(job, jobs)}
        >
          <span style={pct === null ? undefined : { width: `${pct}%` }} />
        </div>
      ) : null}
    </div>
  );
}
