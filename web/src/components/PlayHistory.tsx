import { useCallback, useEffect, useState } from "react";
import { api, type Play, type Title } from "../api";
import { linkTo } from "../router";
import { Dialog } from "./Dialog";
import { useOptionalProfile } from "../pages/AuthGate";
import { playLength, playWhat, playWhen, playWho } from "../watching";

/** Pages through plays: the first page, then More. */
function usePlays(load: (before: string) => Promise<{ plays: Play[]; next?: string; everyone: boolean }>, deps: unknown[]) {
  const [plays, setPlays] = useState<Play[] | null>(null);
  const [next, setNext] = useState("");
  const [everyone, setEveryone] = useState(false);
  const [problem, setProblem] = useState("");
  const [busy, setBusy] = useState(false);
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const get = useCallback(load, deps);
  useEffect(() => {
    let live = true;
    setPlays(null);
    setProblem("");
    get("").then(
      (p) => live && (setPlays(p.plays), setNext(p.next ?? ""), setEveryone(p.everyone)),
      (e: Error) => live && setProblem(e.message),
    );
    return () => {
      live = false;
    };
  }, [get]);
  const more = async () => {
    setBusy(true);
    try {
      const p = await get(next);
      setPlays((cur) => [...(cur ?? []), ...p.plays]);
      setNext(p.next ?? "");
    } catch (e) {
      setProblem((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return { plays, next, everyone, problem, busy, more };
}

/** A list of plays: when, who (when it's everyone's), what and for how long. */
function PlayList({ plays, showWho, showTitle }: { plays: Play[]; showWho: boolean; showTitle: boolean }) {
  return (
    <div className="cv-table-wrap">
    <table className="cv-table play-history">
      <thead>
        <tr>
          <th scope="col">When</th>
          {showWho ? <th scope="col">Who</th> : null}
          {showTitle ? <th scope="col">Title</th> : null}
          <th scope="col">What</th>
          <th scope="col">Watched for</th>
        </tr>
      </thead>
      <tbody>
        {plays.map((p) => (
          <tr key={p.id}>
            <td>{playWhen(p)}</td>
            {showWho ? <td>{playWho(p)}</td> : null}
            {showTitle ? (
              <td>
                {p.title_id && p.library_id ? <a {...linkTo(`/libraries/${p.library_id}/titles/${p.title_id}`)}>{p.title_name}</a> : p.title_name}
              </td>
            ) : null}
            <td>{playWhat(p)}</td>
            <td>{playLength(p)}</td>
          </tr>
        ))}
      </tbody>
    </table>
    </div>
  );
}

/** The title menu's View play history: everyone's for an admin, else the person's own. */
export function PlayHistoryDialog({ title, onClose }: { title: Title; onClose: () => void }) {
  const h = usePlays((before) => api.titlePlays(title.id, before), [title.id]);
  return (
    <Dialog title={`Play history: ${title.name}`} subtitle={h.everyone ? "Everyone's plays, newest first." : "Your plays, newest first."} onClose={onClose} wide>
      {h.problem ? <p className="cv-notice cv-notice--error">{h.problem}</p> : null}
      {!h.plays ? <p className="cv-sub">Loading…</p> : null}
      {h.plays && !h.plays.length ? <p className="cv-sub">{h.everyone ? "Nobody has played this yet." : "You haven't played this yet."}</p> : null}
      {h.plays?.length ? <PlayList plays={h.plays} showWho={h.everyone} showTitle={false} /> : null}
      {h.next ? (
        <button type="button" className="cv-btn cv-btn--small" onClick={h.more} disabled={h.busy}>
          {h.busy ? "Loading…" : "More"}
        </button>
      ) : null}
    </Dialog>
  );
}

/** The History page: the person's plays, or everyone's for an admin who asks. */
export function HistoryPage() {
  const who = useOptionalProfile();
  const admin = !who || who.profile.is_admin || who.profile.kind === "owner";
  const [everyone, setEveryone] = useState(false);
  const h = usePlays((before) => api.myPlays(everyone, before), [everyone]);
  return (
    <section className="history-page" aria-label="History">
      <div className="cv-page-head history-head">
        <h1 className="cv-page-title">History</h1>
        {admin ? (
          <div className="history-toggle" role="group" aria-label="Whose plays">
            <button type="button" className={`cv-btn cv-btn--small${!everyone ? " is-on" : ""}`} aria-pressed={!everyone} onClick={() => setEveryone(false)}>
              Mine
            </button>
            <button type="button" className={`cv-btn cv-btn--small${everyone ? " is-on" : ""}`} aria-pressed={everyone} onClick={() => setEveryone(true)}>
              Everyone
            </button>
          </div>
        ) : null}
      </div>
      {h.problem ? <p className="cv-notice cv-notice--error">{h.problem}</p> : null}
      {!h.plays ? <p className="cv-sub">Loading…</p> : null}
      {h.plays && !h.plays.length ? <p className="cv-sub">Nothing played yet. What you watch, read or listen to shows up here.</p> : null}
      {h.plays?.length ? <PlayList plays={h.plays} showWho={h.everyone} showTitle /> : null}
      {h.next ? (
        <button type="button" className="cv-btn" onClick={h.more} disabled={h.busy}>
          {h.busy ? "Loading…" : "More"}
        </button>
      ) : null}
    </section>
  );
}
