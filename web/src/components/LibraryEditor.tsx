import { useState } from "react";
import { api, type AnalysisTask, type Library } from "../api";
import { canRematch, libraryKind, matchSource } from "../format";
import { Dialog } from "./Dialog";
import { FolderPicker } from "./FolderPicker";
import { LibraryFields, formFor, ownTasks, showsOnHome, type LibraryForm } from "./LibraryFields";
import { Row } from "./SettingRow";

/** What a library's popup changes, as PATCH /api/libraries/{id} takes it:
 *  only what differs from the library. */
export function libraryChanges(lib: Library, f: LibraryForm, tasks: AnalysisTask[]): Parameters<typeof api.updateLibrary>[1] {
  const out: Parameters<typeof api.updateLibrary>[1] = {};
  if (f.name.trim() !== lib.name) out.name = f.name.trim();
  if (f.paths.join("\n") !== lib.paths.join("\n")) out.paths = f.paths;
  if (f.preferLocal !== lib.prefer_local_metadata) out.prefer_local_metadata = f.preferLocal;
  if (matchSource(libraryKind(lib)) && f.retry !== (lib.retry_not_found_days ?? 7)) out.retry_not_found_days = f.retry;
  if (f.unrated !== (lib.unrated_min_age ?? null)) out.unrated_min_age = f.unrated;
  if (JSON.stringify(f.subtitleLanguages) !== JSON.stringify(lib.subtitle_languages ?? null)) out.subtitle_languages = f.subtitleLanguages;
  if (f.onHome !== null && lib.on_home !== undefined && showsOnHome(f) !== lib.on_home) out.on_home = showsOnHome(f);
  if ((lib.kind === "personal" || lib.kind === "adult_clip") && f.videoEvents !== (lib.video_events ?? true)) out.video_events = f.videoEvents;
  if ((lib.kind === "personal" || lib.kind === "adult_clip") && f.videoDates !== (lib.video_dates ?? true)) out.video_dates = f.videoDates;
  if ((lib.kind === "book" || lib.kind === "audiobook" || lib.media_type === "book" || lib.media_type === "audiobook") && f.bookSeries !== (lib.book_series ?? true))
    out.book_series = f.bookSeries;
  const own = ownTasks(f, tasks);
  const analysis: Record<string, boolean | null> = {};
  for (const t of tasks.filter((t) => t.built && t.media_types.includes(lib.media_type))) {
    for (const id of [t.id, ...(t.options ?? []).map((o) => o.id)]) {
      if (lib.analysis?.[id] !== own[id]) analysis[id] = own[id] ?? null;
    }
  }
  if (Object.keys(analysis).length) out.analysis = analysis;
  return out;
}

/** A library's settings, in a popup: the fields Add a library has, then
 *  poster overlays, Match again and Delete. Saved together. */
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
  const [form, setForm] = useState<LibraryForm>(() => formFor(library));
  const [picking, setPicking] = useState<{ start?: string } | null>(null);
  const [problem, setProblem] = useState("");
  const [saving, setSaving] = useState(false);
  const source = matchSource(libraryKind(library));
  const change = libraryChanges(library, form, tasks);
  const dirty = Object.keys(change).length > 0;
  const saveFirst = dirty ? "Save or cancel your changes first" : undefined;

  async function save() {
    if (!dirty) return onClose();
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
        start={picking.start}
        onClose={() => setPicking(null)}
        onPick={(p) => {
          setForm((f) => (f.paths.includes(p) ? f : { ...f, paths: [...f.paths, p] }));
          setPicking(null);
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
          <button className="cv-btn cv-btn--primary" onClick={save} disabled={saving || !form.name.trim() || form.paths.length === 0}>
            {saving ? "Saving…" : "Save"}
          </button>
        </>
      }
    >
      <div className="cv-settings-group library-editor">
        <LibraryFields form={form} onChange={setForm} tasks={tasks} existing={library} onBrowse={(start) => setPicking({ start })} />
        <h3 className="library-editor__heading">More</h3>
        <Row
          label="Poster overlays"
          note={`${library.poster_overlays ? "Your own layout." : "The default layout."} What the posters show in each corner and down the sides.`}
        >
          <button className="cv-btn cv-btn--small" onClick={onDesign} disabled={dirty} title={saveFirst}>
            Design…
          </button>
        </Row>
        {library.media_type === "picture" ? <UploadsRow library={library} /> : null}
        {hasReleasedRow(libraryKind(library)) ? <ReleasedRow library={library} /> : null}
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

/** Where camera uploads into a Pictures library will go (scaffold; they
 *  come with the phone apps). Saved on its own. */
function UploadsRow({ library }: { library: Library }) {
  const [folder, setFolder] = useState(library.upload_folder ?? "");
  const [note, setNote] = useState("");
  const [bad, setBad] = useState(false);
  const save = async () => {
    try {
      await api.updateLibrary(library.id, { upload_folder: folder.trim() });
      setBad(false);
      setNote(folder.trim() ? "Saved. Uploads from the phone apps will land here." : "Uploads are off for this library.");
    } catch (e) {
      setBad(true);
      setNote((e as Error).message);
    }
  };
  return (
    <Row label="Uploads go to" note="For camera upload from the phone apps (coming with them): a folder inside this library that the server can write to." problem={bad}>
      <div className="maps-setting">
        <input className="cv-input" value={folder} onChange={(e) => setFolder(e.target.value)} placeholder={`${library.paths[0] ?? "/photos"}/Uploads`} aria-label="Uploads folder" />
        <button className="cv-btn cv-btn--small" onClick={save}>
          Save
        </button>
        {note ? <span className="cv-caption">{note}</span> : null}
      </div>
    </Row>
  );
}

/** The kinds of library with a "Recently released" row (release dates);
 *  catalog.HasReleasedRow on the server. */
export function hasReleasedRow(kind: string | undefined): boolean {
  return ["movie", "tv", "musicvideo", "music", "audiobook", "book", "comic", "adult_movie"].includes(kind ?? "");
}

/** How far back Recommended's "Recently released" reaches (default 30
 *  days). Saved on its own. */
function ReleasedRow({ library }: { library: Library }) {
  const [days, setDays] = useState(String(library.released_days || 30));
  const [note, setNote] = useState("");
  const [bad, setBad] = useState(false);
  const save = async () => {
    const n = Math.round(Number(days));
    if (!Number.isFinite(n) || n < 1 || n > 3650) {
      setBad(true);
      setNote("1 to 3650 days.");
      return;
    }
    try {
      await api.updateLibrary(library.id, { released_days: n === 30 ? 0 : n });
      setBad(false);
      setNote(`Saved: released in the last ${n} ${n === 1 ? "day" : "days"}.`);
    } catch (e) {
      setBad(true);
      setNote((e as Error).message);
    }
  };
  const tv = libraryKind(library) === "tv";
  return (
    <Row
      label={tv ? "Recently aired means" : "Recently released means"}
      note={
        tv
          ? "Recommended's Recently aired row shows shows with an episode you have that aired this recently, newest first. The default is 30 days."
          : "Recommended's Recently released row shows titles released this recently, newest first; only a full release date counts, not a year alone. The default is 30 days."
      }
      problem={bad}
    >
      <div className="maps-setting">
        <input className="cv-input released-days" type="number" min={1} max={3650} value={days} onChange={(e) => setDays(e.target.value)} aria-label="Days" />
        <span>days</span>
        <button className="cv-btn cv-btn--small" onClick={save}>
          Save
        </button>
        {note ? <span className="cv-caption">{note}</span> : null}
      </div>
    </Row>
  );
}
