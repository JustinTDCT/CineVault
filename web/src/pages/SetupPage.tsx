import { useEffect, useState, type FormEvent } from "react";
import { api, type AnalysisTask, type CacheSettings, type Library } from "../api";
import { FolderPicker } from "../components/FolderPicker";
import { LibraryFields, defaultName, newForm, ownTasks, showsOnHome, type LibraryForm } from "../components/LibraryFields";
import { offHomeByDefault } from "../kinds";
import { matchSource } from "../format";

export { KINDS } from "../kinds";

/** What Add a library sends: the form, with an empty name taking the
 *  kind's and only the settings that differ from a new library's. */
export function createRequest(f: LibraryForm, tasks: AnalysisTask[]): Parameters<typeof api.createLibrary> {
  const more: Parameters<typeof api.createLibrary>[3] = {};
  if (f.preferLocal) more.prefer_local_metadata = true;
  if (matchSource(f.kind) && f.retry !== 7) more.retry_not_found_days = f.retry;
  if (f.unrated !== null) more.unrated_min_age = f.unrated;
  if (showsOnHome(f) === offHomeByDefault(f.kind)) more.on_home = showsOnHome(f);
  if (f.subtitleLanguages !== null) more.subtitle_languages = f.subtitleLanguages;
  const own = ownTasks(f, tasks);
  if (Object.keys(own).length) more.analysis = own;
  return [f.name.trim() || defaultName(f.kind), f.kind, f.paths, more];
}

/** Add a library: the same fields as a library's settings popup, with what's
 *  in it chosen first. */
export function SetupPage({ hasLibraries, onCreated }: { hasLibraries: boolean; onCreated: (lib: Library) => void }) {
  const [form, setForm] = useState<LibraryForm>(() => newForm());
  const [tasks, setTasks] = useState<AnalysisTask[]>([]);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  // The first library is when to mention sharing with the CineVault Cache.
  const [cache, setCache] = useState<CacheSettings | null>(null);
  const [share, setShare] = useState(true);
  const [picking, setPicking] = useState<{ start?: string } | null>(null);

  useEffect(() => {
    api.analysis().then(
      (a) => setTasks(a.tasks),
      () => setTasks([]),
    );
    if (hasLibraries) return;
    api
      .cache()
      .then((s) => {
        setCache(s.settings);
        setShare(s.settings.share);
      })
      .catch(() => setCache(null));
  }, [hasLibraries]);

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (form.paths.length === 0) {
      setError("Add at least one folder: browse to it, or type its full path and press Add.");
      return;
    }
    setBusy(true);
    setError("");
    try {
      if (cache && share !== cache.share) await api.saveCacheSettings({ ...cache, share });
      onCreated(await api.createLibrary(...createRequest(form, tasks)));
    } catch (err) {
      setError((err as Error).message);
      setBusy(false);
    }
  }

  const source = matchSource(form.kind);
  return (
    <section className="setup">
      <h1 className="cv-page-title">{hasLibraries ? "Add a library" : "Add your first library"}</h1>
      <p className="cv-sub">
        Point CineVault at folders on this server. It works out each title from the file and folder names
        {source ? `, and fetches details and pictures from ${source}` : ""}. Everything here can be changed later in Settings → Libraries, except
        what's in it.
      </p>
      <form onSubmit={submit}>
        <div className="cv-settings-group library-editor">
          <LibraryFields
            form={form}
            onChange={(f) => {
              setForm(f);
              setError("");
            }}
            tasks={tasks}
            onBrowse={(start) => setPicking({ start })}
          />
        </div>
        {picking ? (
          <FolderPicker
            start={picking.start}
            onClose={() => setPicking(null)}
            onPick={(p) => {
              setForm((f) => (f.paths.includes(p) ? f : { ...f, paths: [...f.paths, p], name: f.name || (p !== "/" && f.paths.length === 0 ? p.split("/").pop() ?? "" : "") }));
              setError("");
              setPicking(null);
            }}
          />
        ) : null}
        {cache && (form.kind === "movie" || form.kind === "tv") ? (
          <label className="settings-toggle setup-share">
            <input type="checkbox" checked={share} onChange={(e) => setShare(e.target.checked)} />
            <span>
              <span className="settings-label">Help build the CineVault Cache</span>
              <span className="settings-note">
                Once a day, CineVault sends which movies and shows you have, their editions and runtimes, so the cache can work out every edition of them.
                No file names, folders or anything that identifies you. You can change this in Settings.
              </span>
            </span>
          </label>
        ) : null}
        {error ? (
          <p className="form-error" role="alert">
            {error}
          </p>
        ) : null}
        <div className="setup-actions">
          <button className="cv-btn cv-btn--primary" type="submit" disabled={busy}>
            {busy ? "Adding…" : "Add and scan"}
          </button>
        </div>
      </form>
    </section>
  );
}
