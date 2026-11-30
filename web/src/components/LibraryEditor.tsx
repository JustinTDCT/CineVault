import { useState } from "react";
import { api, type AnalysisTask, type Library } from "../api";
import { TASK_TEXT, taskLabel, tasksFor } from "../analysis";
import { canRematch, matchSource } from "../format";
import { RETRY_CHOICES } from "../retry";
import { AGE_BANDS } from "./RateTitles";
import { Dialog } from "./Dialog";
import { FolderPicker } from "./FolderPicker";
import { Icon } from "./Icon";
import { Row, Switch } from "./SettingRow";

/** What a library's popup changes, as PATCH /api/libraries/{id} takes it:
 *  only what differs from the library. */
export function libraryChanges(
  lib: Library,
  f: { name: string; paths: string[]; preferLocal: boolean; retry: number; unrated: number | null; analysis: Record<string, boolean> },
  tasks: AnalysisTask[],
): Parameters<typeof api.updateLibrary>[1] {
  const out: Parameters<typeof api.updateLibrary>[1] = {};
  if (f.name.trim() !== lib.name) out.name = f.name.trim();
  if (f.paths.join("\n") !== lib.paths.join("\n")) out.paths = f.paths;
  if (f.preferLocal !== lib.prefer_local_metadata) out.prefer_local_metadata = f.preferLocal;
  if (matchSource(lib.media_type) && f.retry !== (lib.retry_not_found_days ?? 7)) out.retry_not_found_days = f.retry;
  if (f.unrated !== (lib.unrated_min_age ?? null)) out.unrated_min_age = f.unrated;
  const analysis: Record<string, boolean | null> = {};
  for (const t of tasksFor(tasks, lib.media_type).filter((t) => t.built)) {
    if (lib.analysis?.[t.id] !== f.analysis[t.id]) analysis[t.id] = f.analysis[t.id] ?? null;
  }
  if (Object.keys(analysis).length) out.analysis = analysis;
  return out;
}

/** A library's settings, in a popup: its name and folders, how its titles
 *  are looked up and rated, and its analysis. Saved together. */
export function LibraryEditor({
  library,
  tasks,
  busy,
  onClose,
  onSaved,
  onDesign,
  onRematch,
  onDelete,
}: {
  library: Library;
  tasks: AnalysisTask[];
  /** A scan or match of it is running. */
  busy: boolean;
  onClose: () => void;
  /** foldersChanged: scan it so the change shows. */
  onSaved: (lib: Library, foldersChanged: boolean) => void;
  onDesign: () => void;
  onRematch: () => void;
  onDelete: () => void;
}) {
  const [name, setName] = useState(library.name);
  const [paths, setPaths] = useState(library.paths);
  const [preferLocal, setPreferLocal] = useState(library.prefer_local_metadata);
  const [retry, setRetry] = useState(library.retry_not_found_days ?? 7);
  const [unrated, setUnrated] = useState<number | null>(library.unrated_min_age ?? null);
  const [analysis, setAnalysis] = useState<Record<string, boolean>>({ ...(library.analysis ?? {}) });
  const [picking, setPicking] = useState(false);
  const [problem, setProblem] = useState("");
  const [saving, setSaving] = useState(false);
  const source = matchSource(library.media_type);
  const shownTasks = tasksFor(tasks, library.media_type);
  const removed = library.paths.filter((p) => !paths.includes(p));
  const foldersChanged = paths.join("\n") !== library.paths.join("\n");
  const dirty = Object.keys(libraryChanges(library, { name, paths, preferLocal, retry, unrated, analysis }, tasks)).length > 0;
  const saveFirst = dirty ? "Save or cancel your changes first" : undefined;

  async function save() {
    const change = libraryChanges(library, { name, paths, preferLocal, retry, unrated, analysis }, tasks);
    if (Object.keys(change).length === 0) return onClose();
    setSaving(true);
    setProblem("");
    try {
      onSaved(await api.updateLibrary(library.id, change), !!change.paths);
    } catch (e) {
      setProblem((e as Error).message);
      setSaving(false);
    }
  }

  // The folder picker takes the popup's place while it's open, so Escape
  // closes only the picker.
  if (picking) {
    return (
      <FolderPicker
        start={paths[paths.length - 1]}
        onClose={() => setPicking(false)}
        onPick={(p) => {
          setPaths((x) => (x.includes(p) ? x : [...x, p]));
          setPicking(false);
        }}
      />
    );
  }

  return (
    <Dialog
      wide
      title={library.name}
      subtitle="Nothing changes until you save."
      onClose={onClose}
      footer={
        <>
          <button className="cv-btn cv-btn--danger-quiet library-editor__delete" onClick={onDelete} disabled={busy}>
            Delete…
          </button>
          <button className="cv-btn" onClick={onClose}>
            Cancel
          </button>
          <button className="cv-btn cv-btn--primary" onClick={save} disabled={saving || !name.trim() || paths.length === 0}>
            {saving ? "Saving…" : "Save"}
          </button>
        </>
      }
    >
      <div className="cv-settings-group library-editor">
        <Row label="Name">
          <input className="cv-input" aria-label="Library name" value={name} onChange={(e) => setName(e.target.value)} maxLength={80} />
        </Row>
        <div className="cv-setting library-editor__folders">
          <div className="cv-setting__text">
            <div className="cv-setting__label">Folders</div>
            <div className="cv-setting__note">
              Everything in these folders on the server is in this library. A folder can't be in two libraries.
              {foldersChanged ? " Saving scans the library." : null}
              {removed.length ? (
                <span className="settings-result">
                  Titles only in {removed.length === 1 ? "the folder" : "the folders"} you take away show as missing after the scan. They keep
                  their details and progress, in case the files come back.
                </span>
              ) : null}
            </div>
            <ul className="library-editor__paths">
              {paths.map((p) => (
                <li key={p}>
                  <Icon name="folders" />
                  <code title={p}>{p}</code>
                  <button
                    className="cv-btn cv-btn--small"
                    onClick={() => setPaths((x) => x.filter((q) => q !== p))}
                    disabled={paths.length === 1}
                    title={paths.length === 1 ? "A library needs at least one folder" : undefined}
                    aria-label={`Take away ${p}`}
                  >
                    Take away
                  </button>
                </li>
              ))}
            </ul>
            <button className="cv-btn cv-btn--small" onClick={() => setPicking(true)}>
              <Icon name="plus" /> Add a folder…
            </button>
          </div>
        </div>
        <Row
          label="Prefer what the files say"
          note={
            preferLocal
              ? `Tags, embedded details and file names win${source ? `; ${source} only fills in what's missing` : ""}.`
              : `${source || "Looked-up details"} win${source ? "s" : ""} over the files. Fields you edit by hand are always kept.`
          }
        >
          <Switch on={preferLocal} label="Prefer what the files say" onChange={setPreferLocal} />
        </Row>
        {source ? (
          <Row label="Look up titles not found again" note={`${source} adds titles all the time, so titles it didn't have are looked up again on this schedule.`}>
            <select className="cv-select" aria-label="How often titles not found are looked up again" value={retry} onChange={(e) => setRetry(Number(e.target.value))}>
              {RETRY_CHOICES.map(([days, label]) => (
                <option key={days} value={days}>
                  {label}
                </option>
              ))}
            </select>
          </Row>
        ) : null}
        <Row
          label="Titles with no rating count as"
          note={`For accounts with an age limit. Titles rated by hand, by their files or by a source keep their own rating; this is for the rest. "Hidden" keeps them from anyone with a limit until they're rated.`}
        >
          <select
            className="cv-select"
            aria-label="What titles with no rating count as"
            value={String(unrated ?? "")}
            onChange={(e) => setUnrated(e.target.value === "" ? null : Number(e.target.value))}
          >
            <option value="">Hidden</option>
            {AGE_BANDS.map((b) => (
              <option key={b.age} value={b.age}>
                {b.label}
              </option>
            ))}
          </select>
        </Row>
        {shownTasks.length ? (
          <>
            <h3 className="library-editor__heading">Analysis</h3>
            <p className="cv-caption library-editor__lead">Each task follows the server's setting (Settings → Analysis) unless this library chooses for itself.</p>
            {shownTasks.map((t) => (
              <Row
                key={t.id}
                label={
                  <>
                    {taskLabel(t.id)} {t.built ? null : <span className="cv-chip cv-chip--info">Coming later</span>}
                  </>
                }
                note={TASK_TEXT[t.id]?.off ?? TASK_TEXT[t.id]?.note}
              >
                <select
                  className="cv-select"
                  aria-label={taskLabel(t.id)}
                  value={analysis[t.id] === undefined ? "" : analysis[t.id] ? "on" : "off"}
                  disabled={!t.built}
                  onChange={(e) =>
                    setAnalysis((x) => {
                      const next = { ...x };
                      if (e.target.value === "") delete next[t.id];
                      else next[t.id] = e.target.value === "on";
                      return next;
                    })
                  }
                >
                  <option value="">Server setting ({t.on ? "on" : "off"})</option>
                  <option value="on">On</option>
                  <option value="off">Off</option>
                </select>
              </Row>
            ))}
          </>
        ) : null}
        <h3 className="library-editor__heading">More</h3>
        <Row
          label="Poster overlays"
          note={`${library.poster_overlays ? "Your own layout." : "The default layout."} What the posters show in each corner and down the sides.`}
        >
          <button className="cv-btn cv-btn--small" onClick={onDesign} disabled={dirty} title={saveFirst}>
            Design…
          </button>
        </Row>
        {canRematch(library.media_type) ? (
          <Row label="Match every title again" note={`Looks every title up on ${source} again, matched or not. Locked titles are left alone.`}>
            <button className="cv-btn cv-btn--small" onClick={onRematch} disabled={busy || dirty} title={saveFirst}>
              Match again
            </button>
          </Row>
        ) : null}
        {problem ? (
          <p className="settings-result is-problem" role="alert">
            {problem}
          </p>
        ) : null}
      </div>
    </Dialog>
  );
}
