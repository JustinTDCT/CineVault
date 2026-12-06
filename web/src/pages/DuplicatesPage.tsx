import { useCallback, useContext, useEffect, useState } from "react";
import { api, type DupGroup, type DuplicatesPage as Page } from "../api";
import { Dialog } from "../components/Dialog";
import { LibrariesContext } from "../components/Overlays";
import { toast } from "../components/Toast";
import { linkTo } from "../router";
import { timeAgo } from "../format";
import { KIND_LABEL, KIND_NOTE, decisionLine, duplicateLibraries, fileFacts, fileTitle, runLine, sections, toDelete } from "../duplicates";

/** Settings → Duplicates (admins): pick libraries or all, Find duplicates, then
 *  Ignore, Merge or Delete each group found. embedded leaves out the page's own
 *  heading (Settings shows the section's). */
export function DuplicatesPage({ embedded = false }: { embedded?: boolean }) {
  const libraries = duplicateLibraries(useContext(LibrariesContext) ?? []);
  const [page, setPage] = useState<Page | null>(null);
  const [problem, setProblem] = useState("");
  const [chosen, setChosen] = useState<number[] | "all">("all");
  const [tab, setTab] = useState<"open" | "byHand" | "done">("open");

  const load = useCallback(() => {
    api.duplicates().then(
      (p) => {
        setPage(p);
        setProblem("");
      },
      (e: Error) => setProblem(e.message),
    );
  }, []);
  useEffect(load, [load]);
  // While a run goes, look again every two seconds.
  useEffect(() => {
    if (!page?.running) return;
    const t = window.setTimeout(load, 2000);
    return () => window.clearTimeout(t);
  }, [page, load]);

  const find = async () => {
    try {
      await api.findDuplicates(chosen === "all" ? [] : chosen);
      setPage((p) => (p ? { ...p, running: true } : p));
      window.setTimeout(load, 500);
    } catch (e) {
      toast((e as Error).message, true);
    }
  };
  const replace = (g: DupGroup) => setPage((p) => p && { ...p, groups: p.groups.map((x) => (x.key === g.key ? g : x)) });

  const s = sections(page?.groups ?? []);
  const shown = tab === "open" ? s.open : tab === "byHand" ? s.byHand : s.done;
  const run = page?.run;
  const runLibs =
    run && run.library_ids.length
      ? run.library_ids.map((id) => libraries.find((l) => l.id === id)?.name ?? `library ${id}`).join(", ")
      : "all libraries";

  return (
    <section className="dups" aria-label="Duplicates">
      {embedded ? null : (
        <header className="cv-page-head">
          <div>
            <h1 className="cv-page-title">Duplicates</h1>
            <p className="cv-sub">Copies found from each file's pHash (Settings → Analysis → Gather pHash). Nothing changes until you choose.</p>
          </div>
        </header>
      )}

      <div className="dups-find cv-panel">
        <fieldset className="dups-libs">
          <legend>Look in</legend>
          <label className="dups-lib">
            <input type="checkbox" checked={chosen === "all"} onChange={(e) => setChosen(e.target.checked ? "all" : [])} />
            All libraries
          </label>
          {libraries.map((l) => (
            <label key={l.id} className="dups-lib">
              <input
                type="checkbox"
                checked={chosen === "all" || chosen.includes(l.id)}
                onChange={(e) => {
                  const cur = chosen === "all" ? libraries.map((x) => x.id) : chosen;
                  const next = e.target.checked ? [...cur, l.id] : cur.filter((x) => x !== l.id);
                  setChosen(next.length === libraries.length ? "all" : next);
                }}
              />
              {l.name}
            </label>
          ))}
        </fieldset>
        <div className="dups-run">
          <button type="button" className="cv-btn cv-btn--primary" onClick={find} disabled={!!page?.running || (chosen !== "all" && chosen.length === 0)}>
            {page?.running ? "Finding duplicates…" : "Find duplicates"}
          </button>
          {run && !page?.running ? (
            <p className="cv-caption">
              {run.error
                ? `The last run stopped: ${run.error}`
                : `Last run ${timeAgo(run.finished_at ?? run.started_at)} over ${runLibs}: ${runLine(run)}`}
            </p>
          ) : null}
        </div>
      </div>

      {problem ? <p className="cv-notice cv-notice--error">{problem}</p> : null}

      <div className="dups-tabs" role="tablist">
        {(
          [
            ["open", `To review (${s.open.length})`],
            ["byHand", `Delete by hand (${s.byHand.length})`],
            ["done", `Done (${s.done.length})`],
          ] as const
        ).map(([id, label]) => (
          <button key={id} type="button" role="tab" aria-selected={tab === id} className={`cv-btn cv-btn--small${tab === id ? " is-on" : ""}`} onClick={() => setTab(id)}>
            {label}
          </button>
        ))}
      </div>

      {!page ? <p className="cv-caption">Loading…</p> : null}
      {page && !shown.length ? (
        <p className="cv-sub">
          {tab === "open"
            ? run
              ? "Nothing to review. Find duplicates again after more files are hashed."
              : "Choose libraries and press Find duplicates."
            : tab === "byHand"
              ? "No files waiting to be deleted by hand."
              : "Nothing decided yet."}
        </p>
      ) : null}
      {shown.map((g) => (
        <DupCard key={g.key} group={g} onChanged={replace} onForgotten={load} />
      ))}
    </section>
  );
}

function DupCard({ group: g, onChanged, onForgotten }: { group: DupGroup; onChanged: (g: DupGroup) => void; onForgotten: () => void }) {
  const [keep, setKeep] = useState(g.keep_version_id);
  const [busy, setBusy] = useState("");
  const [confirming, setConfirming] = useState(false);
  const decided = !!g.decision;

  const act = async (action: "ignore" | "merge" | "delete") => {
    setBusy(action);
    setConfirming(false);
    try {
      const after = await api.decideDuplicates(g.key, action, keep);
      onChanged(after);
      const d = after.decision;
      toast(d?.state === "delete_failed" ? "Some files couldn't be deleted: they're under Delete by hand." : decisionLine(after));
    } catch (e) {
      toast((e as Error).message, true);
    } finally {
      setBusy("");
    }
  };
  const showAgain = async () => {
    try {
      await api.showDuplicatesAgain(g.key);
      onForgotten();
    } catch (e) {
      toast((e as Error).message, true);
    }
  };
  const failed = new Map((g.decision?.failures ?? []).map((f) => [f.version_id, f.error]));

  return (
    <article className={`dup-card dup-card--${g.kind}`}>
      <header className="dup-card__head">
        <div>
          <h2 className="dup-card__kind">
            {KIND_LABEL[g.kind]}
            {g.shared ? <span className="cv-caption"> · {Math.round(g.shared * 100)}% shared</span> : null}
          </h2>
          <p className="cv-caption">{decided ? decisionLine(g) : KIND_NOTE[g.kind]}</p>
          {g.decision?.note ? <p className="dup-card__note">{g.decision.note}</p> : null}
        </div>
      </header>
      <ul className="dup-files" role={decided ? undefined : "radiogroup"} aria-label="Which to keep">
        {g.files.map((f) => (
          <li key={f.version_id} className={`dup-file${f.version_id === keep ? " is-keep" : ""}${f.gone ? " is-gone" : ""}`}>
            {!decided && !f.gone ? (
              <input
                type="radio"
                name={`keep-${g.key}`}
                checked={f.version_id === keep}
                onChange={() => setKeep(f.version_id)}
                aria-label={`Keep ${f.path}`}
              />
            ) : (
              <span className="dup-file__mark">{f.version_id === keep ? "Kept" : ""}</span>
            )}
            {!f.gone ? (
              <img
                className="dup-file__thumb"
                src={f.media_type === "picture" ? `/api/versions/${f.version_id}/picture?size=320` : `/api/versions/${f.version_id}/thumb`}
                alt=""
                loading="lazy"
              />
            ) : (
              <span className="dup-file__thumb" />
            )}
            <div className="dup-file__body">
              <p className="dup-file__title">
                {f.gone ? (
                  fileTitle(f)
                ) : (
                  <a {...linkTo(`/libraries/${f.library_id}/titles/${f.title_id}`)}>{fileTitle(f)}</a>
                )}
                {!f.gone ? <span className="cv-caption"> · {f.library_name}</span> : null}
                {f.edition ? <span className="cv-chip cv-chip--info dup-file__edition">{f.edition}</span> : null}
                {!decided && f.version_id === keep ? <span className="cv-chip cv-chip--accent">Keep</span> : null}
              </p>
              <p className="cv-caption">{fileFacts(f)}</p>
              {!f.gone ? <p className="dup-file__path">{f.path}</p> : null}
              {failed.has(f.version_id) ? (
                <p className="dup-file__error">
                  Couldn't delete: {failed.get(f.version_id)}. Delete it by hand, then scan the library.
                </p>
              ) : null}
            </div>
          </li>
        ))}
      </ul>
      <div className="cv-actions dup-card__actions">
        {decided ? (
          g.decision!.state === "delete_failed" ? null : (
            <button type="button" className="cv-btn cv-btn--small" onClick={showAgain}>
              Show again
            </button>
          )
        ) : (
          <>
            <button type="button" className="cv-btn cv-btn--small" onClick={() => act("ignore")} disabled={!!busy}>
              Ignore
            </button>
            <button
              type="button"
              className="cv-btn cv-btn--small"
              onClick={() => act("merge")}
              disabled={!!busy || !g.can_merge}
              title={g.merge_note || "File them all under the kept file's title, each keeping its edition."}
            >
              {busy === "merge" ? "Merging…" : g.kind === "cut" ? "Merge as editions" : "Merge"}
            </button>
            {g.can_delete ? (
              <button type="button" className="cv-btn cv-btn--small dup-delete" onClick={() => setConfirming(true)} disabled={!!busy}>
                {busy === "delete" ? "Deleting…" : `Delete the other ${toDelete(g, keep).length === 1 ? "copy" : `${toDelete(g, keep).length} copies`}`}
              </button>
            ) : null}
            {!g.can_merge && g.merge_note ? <span className="cv-caption">{g.merge_note}</span> : null}
          </>
        )}
      </div>
      {confirming ? (
        <Dialog
          title="Delete these files?"
          subtitle="They're removed from disk. This can't be undone."
          onClose={() => setConfirming(false)}
          footer={
            <>
              <button type="button" className="cv-btn" onClick={() => setConfirming(false)}>
                Cancel
              </button>
              <button type="button" className="cv-btn cv-btn--primary dup-delete" onClick={() => act("delete")}>
                Delete {toDelete(g, keep).length === 1 ? "1 file" : `${toDelete(g, keep).length} files`}
              </button>
            </>
          }
        >
          <ul className="dup-confirm">
            {toDelete(g, keep).map((f) => (
              <li key={f.version_id}>{f.path}</li>
            ))}
          </ul>
          <p className="cv-caption">
            Keeping {g.files.find((f) => f.version_id === keep)?.path}.{" "}
            {g.can_merge ? "Anything that can't be deleted is filed under the kept file's title instead, and listed under Delete by hand." : "Anything that can't be deleted is listed under Delete by hand."}
          </p>
        </Dialog>
      ) : null}
    </article>
  );
}
