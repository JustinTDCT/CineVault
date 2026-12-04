import { useEffect, useState } from "react";
import { api, type EditionType, type MergeOffer, type MoveResult, type MoveTarget, type Title } from "../api";
import {
  editionChoices,
  editionLabel,
  editionList,
  emptiesTitle,
  nameYear,
  offerSides,
  planProblem,
  plannedMoves,
  titleFiles,
  type FilePlan,
} from "../fileMoves";
import { fileName, formatRuntime, formatSize } from "../format";
import { navigate } from "../router";
import { canEditLibrary, useOptionalProfile } from "../pages/AuthGate";
import { toast } from "./Toast";

// Moving files by hand (editions spec §5): the Edit dialog's Files section,
// and the "same film" offer on a title page. Every change can be undone
// from its message.

const titlePath = (libraryId: number, titleId: number) => `/libraries/${libraryId}/titles/${titleId}`;

/** The Edition List for a kind of title, loaded once per dialog. */
export function useEditionTypes(mediaType: string): EditionType[] {
  const [types, setTypes] = useState<EditionType[]>([]);
  useEffect(() => {
    let live = true;
    api.editionTypes(mediaType).then((t) => live && setTypes(t), () => {});
    return () => {
      live = false;
    };
  }, [mediaType]);
  return types;
}

/** Undoes changes, newest first, then reloads the title the files came back to. */
async function undoAll(libraryId: number, done: MoveResult[], fallback: number) {
  let back = fallback;
  try {
    for (const r of [...done].reverse()) {
      if (!r.batch_id) continue;
      back = (await api.undoMove(r.title_id, r.batch_id)).title_id;
    }
  } catch (e) {
    toast((e as Error).message, true);
    return;
  }
  toast("Undone.");
  location.assign(titlePath(libraryId, back));
}

/** Carries out the Files section's plans. Returns where to go next: the
 *  title the files went to when this one was emptied, else undefined. */
export async function applyFilePlans(title: Title, plans: Record<number, FilePlan>): Promise<number | undefined> {
  const moves = plannedMoves(title, plans);
  if (!moves.length) return undefined;
  const done: MoveResult[] = [];
  let goTo: number | undefined;
  try {
    for (const m of moves) {
      const r = await api.moveFiles(title.id, m.move);
      done.push(r);
      if (r.removed) goTo = r.title_id;
    }
  } finally {
    if (done.length) {
      const n = done.length;
      toast(goTo ? `Merged into the other title.` : n === 1 ? "The file is moved." : "The files are moved.", false, {
        label: "Undo",
        run: () => void undoAll(title.library_id, done, title.id),
      });
    }
  }
  return goTo;
}

/** The Edit dialog's Files section: each file's edition, and the title it belongs to. */
export function FilesPanel({ title, plans, onChange }: { title: Title; plans: Record<number, FilePlan>; onChange: (p: Record<number, FilePlan>) => void }) {
  const types = useEditionTypes(title.media_type);
  const files = titleFiles(title);
  const set = (id: number, p: Partial<FilePlan>) => onChange({ ...plans, [id]: { ...plans[id], ...p } });
  // A title not chosen yet is said on the file itself; Save says it again.
  const problem = planProblem(title, plans).startsWith("Choose") ? "" : planProblem(title, plans);
  const empties = emptiesTitle(title, plans);
  return (
    <div className="files-panel">
      <p className="cv-caption">
        Choose each file's edition, or the title it belongs to. A file you change stays where you put it when the library is scanned again.
        Changes happen when you save, and can be undone.
      </p>
      {files.length === 0 ? <p className="cv-caption">This title has no files.</p> : null}
      <ul className="files-panel__list">
        {files.map(({ version: v, edition }) => {
          const p = plans[v.id] ?? { edition, into: "same" };
          const changed = p.edition !== edition || p.into !== "same";
          const facts = [v.label, formatRuntime(v.duration_seconds), formatSize(v.size_bytes), v.missing ? "missing" : ""].filter(Boolean).join(" · ");
          return (
            <li key={v.id} className={`files-panel__file${changed ? " is-changed" : ""}`}>
              <div className="files-panel__name" title={v.path}>
                {fileName(v.path)}
                {v.edition_locked ? <span className="cv-caption"> · filed by hand</span> : null}
              </div>
              <div className="cv-caption">{facts}</div>
              <div className="files-panel__controls">
                <label>
                  <span>Edition</span>
                  <select value={p.edition} onChange={(e) => set(v.id, { edition: e.target.value })}>
                    {editionChoices(types, p.edition).map((t) => (
                      <option key={t.id} value={t.id}>
                        {t.display_name}
                      </option>
                    ))}
                  </select>
                </label>
                <label>
                  <span>Belongs to</span>
                  <select
                    value={typeof p.into === "object" ? "other" : p.into}
                    onChange={(e) => {
                      const val = e.target.value;
                      if (val === "same" || val === "own") set(v.id, { into: val });
                      else if (typeof p.into !== "object") set(v.id, { into: { id: 0, name: "" } });
                    }}
                  >
                    <option value="same">This title</option>
                    <option value="other">Another title…</option>
                    {/* The only file can't leave for a title of its own: this one would be empty. */}
                    <option value="own" disabled={files.length < 2}>
                      A title of its own{files.length < 2 ? " (needs another file here)" : ""}
                    </option>
                  </select>
                </label>
              </div>
              {typeof p.into === "object" ? <TargetPicker title={title} chosen={p.into} onChoose={(t) => set(v.id, { into: t })} /> : null}
              {changed ? <p className="files-panel__what">{describePlan(types, title, p)}</p> : null}
            </li>
          );
        })}
      </ul>
      {problem ? (
        <p className="edit-error" role="alert">
          {problem}
        </p>
      ) : empties ? (
        <p className="files-panel__what">
          Every file leaves this title, so it will be merged away. Its plays and progress go with the files. You can undo it.
        </p>
      ) : null}
    </div>
  );
}

function describePlan(types: EditionType[], title: Title, p: FilePlan): string {
  const ed = editionLabel(types, p.edition);
  if (p.into === "same") return `Becomes the ${ed} of ${title.name}.`;
  if (p.into === "own") return `Moves to a new title of its own, as the ${ed}. It keeps this title's match; use Fix match on it if it's a different film.`;
  if (!p.into.id) return "Search for the title it belongs to.";
  return `Moves to ${p.into.name} as the ${ed}.`;
}

/** Search the library for the title a file belongs to. */
function TargetPicker({ title, chosen, onChoose }: { title: Title; chosen: { id: number; name: string }; onChoose: (t: { id: number; name: string }) => void }) {
  const [q, setQ] = useState("");
  const [found, setFound] = useState<MoveTarget[] | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    if (chosen.id || !q.trim()) {
      setFound(null);
      return;
    }
    let live = true;
    const t = window.setTimeout(() => {
      api.moveTargets(title.id, q).then(
        (r) => live && (setFound(r), setError("")),
        (e: Error) => live && setError(e.message),
      );
    }, 250);
    return () => {
      live = false;
      window.clearTimeout(t);
    };
  }, [q, chosen.id, title.id]);
  if (chosen.id) {
    return (
      <div className="files-panel__target">
        <strong>{chosen.name}</strong>
        <button type="button" className="cv-btn cv-btn--small" onClick={() => onChoose({ id: 0, name: "" })}>
          Change
        </button>
      </div>
    );
  }
  return (
    <div className="files-panel__picker">
      <input type="search" value={q} autoFocus placeholder="Type the name of the title it belongs to" aria-label="Search for the title it belongs to" onChange={(e) => setQ(e.target.value)} />
      {error ? <p className="edit-error">{error}</p> : null}
      {found && found.length === 0 ? <p className="cv-caption">No other title in this library has that name.</p> : null}
      {found?.length ? (
        <ul className="files-panel__results">
          {found.map((t) => (
            <li key={t.title_id}>
              <button type="button" onClick={() => onChoose({ id: t.title_id, name: nameYear(t.name, t.year) })}>
                <strong>{nameYear(t.name, t.year)}</strong>
                <span className="cv-caption">{t.editions.length ? t.editions.join(", ") : "no files"}</span>
              </button>
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  );
}

/** On a title page: other titles in the library matched to the same film, with Merge and Keep apart. */
export function MergeOffers({ title, onChanged }: { title: Title; onChanged: () => void }) {
  const who = useOptionalProfile();
  const allowed = canEditLibrary(who, title.library_id) && (title.media_type === "movie" || title.media_type === "musicvideo");
  const [offers, setOffers] = useState<MergeOffer[]>([]);
  useEffect(() => {
    if (!allowed) return;
    let live = true;
    api.mergeOffers(title.id).then((o) => live && setOffers(o), () => {});
    return () => {
      live = false;
    };
  }, [title.id, allowed]);
  if (!allowed || !offers.length) return null;
  return (
    <>
      {offers.map((o) => (
        <Offer key={`${o.keep.title_id}-${o.lose.title_id}`} title={title} offer={o} onDone={() => setOffers((x) => x.filter((y) => y !== o))} onChanged={onChanged} />
      ))}
    </>
  );
}

function Offer({ title, offer, onDone, onChanged }: { title: Title; offer: MergeOffer; onDone: () => void; onChanged: () => void }) {
  const types = useEditionTypes(title.media_type);
  const { thisMoves, other } = offerSides(offer, title.id);
  const single = offer.lose.files.length === 1 ? offer.lose.files[0] : undefined;
  const [edition, setEdition] = useState(single?.edition_type_id ?? "");
  const [busy, setBusy] = useState(false);
  const clash = single && offer.keep.files.some((f) => f.edition_type_id === edition);
  const merge = async () => {
    setBusy(true);
    try {
      const r = await api.moveFiles(offer.lose.title_id, { into: offer.keep.title_id, edition: single ? edition : undefined });
      toast(`Merged into ${nameYear(offer.keep.name, offer.keep.year)}.`, false, {
        label: "Undo",
        run: () => void undoAll(title.library_id, [r], offer.lose.title_id),
      });
      onDone();
      if (thisMoves) navigate(titlePath(title.library_id, offer.keep.title_id));
      else onChanged();
    } catch (e) {
      toast((e as Error).message, true);
    } finally {
      setBusy(false);
    }
  };
  const apart = async () => {
    setBusy(true);
    try {
      await api.keepApart(title.id, other.title_id);
      onDone();
    } catch (e) {
      toast((e as Error).message, true);
    } finally {
      setBusy(false);
    }
  };
  const otherFiles =
    other.files.length === 1
      ? [other.files[0].edition, other.files[0].label, formatRuntime(other.files[0].duration_seconds)].filter(Boolean).join(" · ")
      : `${other.files.length} files: ${editionList(other.files)}`;
  return (
    <div className="merge-offer" role="group" aria-label="Same film">
      <p>
        <strong>Same film?</strong> {nameYear(other.name, other.year)} is also in this library ({otherFiles}).{" "}
        {thisMoves ? "Merge this title into it" : `Merge it into this title`}
        {single ? " as:" : ", keeping each file's edition."}
      </p>
      <div className="merge-offer__actions">
        {single ? (
          <select aria-label="Edition for the merged file" value={edition} onChange={(e) => setEdition(e.target.value)}>
            {editionChoices(types, edition).map((t) => (
              <option key={t.id} value={t.id}>
                {t.display_name}
              </option>
            ))}
          </select>
        ) : null}
        <button type="button" className="cv-btn cv-btn--primary cv-btn--small" disabled={busy} onClick={merge}>
          Merge
        </button>
        <button type="button" className="cv-btn cv-btn--small" disabled={busy} onClick={apart}>
          Keep apart
        </button>
      </div>
      {clash ? (
        <p className="cv-caption">
          {nameYear(offer.keep.name, offer.keep.year)} already has a {editionLabel(types, edition)} file; this one would be another copy of it. Pick the edition it really is.
        </p>
      ) : null}
    </div>
  );
}
