import { useEffect, useState } from "react";
import { api } from "../api";
import { languageNames, type SubtitleLanguage } from "../subtitleDownloads";
import { LanguagePicker } from "./SubtitleSettings";
import type { AnalysisTask, Library, LibraryKind } from "../api";
import { OPTION_TEXT, TASK_TEXT, serverOn, taskLabel, tasksFor } from "../analysis";
import { RunNow } from "./AnalysisSettings";
import { matchSource } from "../format";
import { KINDS, offHomeByDefault } from "../kinds";
import { RETRY_CHOICES } from "../retry";
import { AGE_BANDS } from "./RateTitles";
import { Icon } from "./Icon";
import { Row, Switch } from "./SettingRow";

/** What Add a library and a library's settings popup edit. */
export interface LibraryForm {
  kind: LibraryKind;
  name: string;
  paths: string[];
  preferLocal: boolean;
  retry: number;
  unrated: number | null;
  /** Tasks it chooses itself; the rest follow the server. */
  analysis: Record<string, boolean>;
  /** Shown in Home's Spotlight and Recently added; null: the kind's default. */
  onHome: boolean | null;
  /** Subtitle languages; null: the server's (Settings → Subtitles). */
  subtitleLanguages: string[] | null;
  /** Personal videos and adult clips: folders as events, recorded-on dates. */
  videoEvents: boolean;
  videoDates: boolean;
  /** Books and audiobooks: the Series tab. */
  bookSeries: boolean;
}

/** Kinds subtitles are downloaded for: films and shows, not private ones. */
export const subtitleKind = (k: LibraryKind) => k === "movie" || k === "tv";

/** Whether the form's library shows on Home, its own choice or its kind's. */
export const showsOnHome = (f: LibraryForm) => f.onHome ?? !offHomeByDefault(f.kind);

export function formFor(lib: Library): LibraryForm {
  return {
    kind: (lib.kind ?? lib.media_type) as LibraryKind,
    name: lib.name,
    paths: lib.paths,
    preferLocal: lib.prefer_local_metadata,
    retry: lib.retry_not_found_days ?? 7,
    unrated: lib.unrated_min_age ?? null,
    analysis: { ...(lib.analysis ?? {}) },
    onHome: lib.on_home ?? null,
    subtitleLanguages: lib.subtitle_languages ?? null,
    videoEvents: lib.video_events ?? true,
    videoDates: lib.video_dates ?? true,
    bookSeries: lib.book_series ?? true,
  };
}

export function newForm(kind: LibraryKind = "movie"): LibraryForm {
  return { kind, name: "", paths: [], preferLocal: false, retry: 7, unrated: null, analysis: {}, onHome: null, subtitleLanguages: null, videoEvents: true, videoDates: true, bookSeries: true };
}

/** The name a new library gets when none is typed: the kind's. */
export function defaultName(kind: LibraryKind): string {
  return KINDS.find((k) => k.type === kind)?.name ?? "";
}

/** A typed folder, as it'd be added: trailing slashes off. "" when it
 *  isn't a full path. */
export function cleanFolder(typed: string): string {
  const p = typed.trim().replace(/\/+$/, "");
  if (typed.trim() === "/") return "/";
  return p.startsWith("/") ? p : "";
}

/** A library's fields, for Add a library (no existing) and the settings
 *  popup (existing): kind (new only), name, folders, how titles are looked
 *  up and rated, and analysis. */
export function LibraryFields({
  form,
  onChange,
  tasks,
  existing,
  onBrowse,
}: {
  form: LibraryForm;
  onChange: (f: LibraryForm) => void;
  tasks: AnalysisTask[];
  existing?: Library;
  /** Open the folder picker; it calls back with the folder chosen. */
  onBrowse: (start: string | undefined) => void;
}) {
  const [typed, setTyped] = useState("");
  const set = (patch: Partial<LibraryForm>) => onChange({ ...form, ...patch });
  const kind = KINDS.find((k) => k.type === form.kind) ?? KINDS[0];
  const source = matchSource(form.kind);
  const shownTasks = tasksFor(tasks, form.kind);
  const removed = existing ? existing.paths.filter((p) => !form.paths.includes(p)) : [];
  const foldersChanged = !!existing && form.paths.join("\n") !== existing.paths.join("\n");
  const typedFolder = cleanFolder(typed);

  function addTyped() {
    if (!typedFolder) return;
    if (!form.paths.includes(typedFolder)) set({ paths: [...form.paths, typedFolder] });
    setTyped("");
  }

  return (
    <>
      {existing ? null : (
        <Row label="What's in it" note={`${kind.note ? `${kind.note} ` : ""}Decides how files are read and where details come from. It can't be changed later.`}>
          <select className="cv-select" aria-label="What's in the library" value={form.kind} onChange={(e) => set({ kind: e.target.value as LibraryKind })}>
            {KINDS.map((k) => (
              <option key={k.type} value={k.type}>
                {k.label}
              </option>
            ))}
          </select>
        </Row>
      )}
      <Row label="Name" note={existing ? undefined : `Left empty, it's called ${defaultName(form.kind)}.`}>
        <input
          className="cv-input"
          aria-label="Library name"
          value={form.name}
          placeholder={existing ? undefined : defaultName(form.kind)}
          onChange={(e) => set({ name: e.target.value })}
          maxLength={80}
        />
      </Row>
      <div className="cv-setting library-editor__folders">
        <div className="cv-setting__text">
          <div className="cv-setting__label">Folders</div>
          <div className="cv-setting__note">
            Everything in these folders on the server is in this library, on as many drives or shares as you like. A folder can't be in two libraries.
            {existing ? null : (
              <>
                {" "}
                Files named like <code>{kind.naming}</code> work best.
              </>
            )}
            {foldersChanged ? " Saving scans the library." : null}
            {removed.length ? (
              <span className="settings-result">
                Titles only in {removed.length === 1 ? "the folder" : "the folders"} you take away show as missing after the scan. They keep their
                details and progress, in case the files come back.
              </span>
            ) : null}
          </div>
          {form.paths.length ? (
            <ul className="library-editor__paths">
              {form.paths.map((p) => (
                <li key={p}>
                  <Icon name="folders" />
                  <code title={p}>{p}</code>
                  <button
                    type="button"
                    className="cv-btn cv-btn--small"
                    onClick={() => set({ paths: form.paths.filter((q) => q !== p) })}
                    disabled={!!existing && form.paths.length === 1}
                    title={existing && form.paths.length === 1 ? "A library needs at least one folder" : undefined}
                    aria-label={`Take away ${p}`}
                  >
                    Take away
                  </button>
                </li>
              ))}
            </ul>
          ) : (
            <p className="library-editor__empty">No folders yet. Browse to one, or type its full path.</p>
          )}
          <div className="library-editor__add">
            <input
              className="cv-input"
              aria-label="Folder to add"
              placeholder={form.paths.length ? "/media/more" : kind.folder}
              value={typed}
              onChange={(e) => setTyped(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter") {
                  e.preventDefault();
                  addTyped();
                }
              }}
              autoComplete="off"
              spellCheck={false}
            />
            <button type="button" className="cv-btn cv-btn--small" onClick={addTyped} disabled={!typedFolder}>
              <Icon name="plus" /> Add
            </button>
            <button type="button" className="cv-btn cv-btn--small" onClick={() => onBrowse(typedFolder || form.paths[form.paths.length - 1])}>
              <Icon name="folders" /> Browse…
            </button>
          </div>
        </div>
      </div>
      <Row
        label="Prefer what the files say"
        note={
          form.preferLocal
            ? `Tags, embedded details and file names win${source ? `; ${source} only fills in what's missing` : ""}.`
            : `${source || "Looked-up details"} win${source ? "s" : ""} over the files. Fields you edit by hand are always kept.`
        }
      >
        <Switch on={form.preferLocal} label="Prefer what the files say" onChange={(v) => set({ preferLocal: v })} />
      </Row>
      <Row
        label="Show on Home"
        note={
          showsOnHome(form)
            ? "Its row and titles can show on Home: Spotlight, Continue, Recently added (each person still sees only what they're allowed)."
            : `Nothing from it shows on Home: no row of its own, nothing in Spotlight, Continue or Recently added${offHomeByDefault(form.kind) ? ". That's the default for this kind of library" : ""}. It's still in the side menu.`
        }
      >
        <Switch on={showsOnHome(form)} label="Show on Home" onChange={(v) => set({ onHome: v })} />
      </Row>
      {existing && (form.kind === "book" || form.kind === "audiobook") ? (
        <Row
          label="Show a Series tab"
          note={
            form.bookSeries
              ? "Each series is on the Series tab with its books in order; series and author pages work either way."
              : "No Series tab; series and author pages still open from a book's page."
          }
        >
          <Switch on={form.bookSeries} label="Show a Series tab" onChange={(v) => set({ bookSeries: v })} />
        </Row>
      ) : null}
      {existing && (form.kind === "personal" || form.kind === "adult_clip") ? (
        <>
          <Row
            label="Show folders as events"
            note={
              form.videoEvents
                ? "Each folder of videos is an event on the Events tab and Recommended, named after the folder, with Play all."
                : "No Events tab or row; the videos are still in the library."
            }
          >
            <Switch on={form.videoEvents} label="Show folders as events" onChange={(v) => set({ videoEvents: v })} />
          </Row>
          <Row
            label="Read recorded-on dates"
            note={
              form.videoDates
                ? `When each video was recorded, from the video itself or a date in its file name: shown on cards, Sort by Date recorded, On this day.${form.kind === "personal" ? " Camera file names (IMG_1234) are named by their date." : ""}`
                : "No recorded dates shown or sorted by. Dates you set by hand are kept for if you turn this on again."
            }
          >
            <Switch on={form.videoDates} label="Read recorded-on dates" onChange={(v) => set({ videoDates: v })} />
          </Row>
        </>
      ) : null}
      {subtitleKind(form.kind) ? <SubtitleLanguagesRow value={form.subtitleLanguages} onChange={(subtitleLanguages) => set({ subtitleLanguages })} /> : null}
      {source ? (
        <Row label="Look up titles not found again" note={`${source} adds titles all the time, so titles it didn't have are looked up again on this schedule.`}>
          <select className="cv-select" aria-label="How often titles not found are looked up again" value={form.retry} onChange={(e) => set({ retry: Number(e.target.value) })}>
            {RETRY_CHOICES.map(([days, label]) => (
              <option key={days} value={days}>
                {label}
              </option>
            ))}
          </select>
        </Row>
      ) : null}
      {form.kind === "adult_clip" || form.kind === "adult_movie" ? null : (
        <Row
          label="Titles with no rating count as"
          note={`For accounts with an age limit. Titles rated by hand, by their files or by a source keep their own rating; this is for the rest. "Hidden" keeps them from anyone with a limit until they're rated.`}
        >
          <select
            className="cv-select"
            aria-label="What titles with no rating count as"
            value={String(form.unrated ?? "")}
            onChange={(e) => set({ unrated: e.target.value === "" ? null : Number(e.target.value) })}
          >
            <option value="">Hidden</option>
            {AGE_BANDS.map((b) => (
              <option key={b.age} value={b.age}>
                {b.label}
              </option>
            ))}
          </select>
        </Row>
      )}
      {shownTasks.length ? (
        <>
          <h3 className="library-editor__heading">Analysis</h3>
          <p className="cv-caption library-editor__lead">Each task follows the server's setting (Settings → Analysis) unless this library chooses for itself. Run now works whether it's on automatically or not.</p>
          {shownTasks.flatMap((t) =>
            [{ id: t.id, option: false }, ...(t.options ?? []).map((o) => ({ id: o.id, option: true }))].map((c) => {
              const above = serverOn(tasks, c.id);
              const own = form.analysis[c.id];
              const deepOn = form.analysis.phash_deep ?? serverOn(tasks, "phash_deep");
              return (
                <div key={c.id} className={c.option ? "library-editor__option" : undefined}>
                  <Row
                    label={
                      <>
                        {taskLabel(c.id)} {t.built ? null : <span className="cv-chip cv-chip--info">Coming later</span>}
                      </>
                    }
                    note={c.option ? OPTION_TEXT[c.id]?.note : (TASK_TEXT[c.id]?.off ?? TASK_TEXT[c.id]?.note)}
                  >
                    <select
                      className="cv-select"
                      aria-label={taskLabel(c.id)}
                      value={own === undefined ? "" : own ? "on" : "off"}
                      disabled={!t.built}
                      onChange={(e) => {
                        const next = { ...form.analysis };
                        if (e.target.value === "") delete next[c.id];
                        else next[c.id] = e.target.value === "on";
                        set({ analysis: next });
                      }}
                    >
                      <option value="">
                        Server setting ({above ? "on" : "off"})
                      </option>
                      <option value="on">On</option>
                      <option value="off">Off</option>
                    </select>
                  </Row>
                  {existing && t.built && c.id === "phash" ? <RunNow task={t} deep={deepOn} libraryId={existing.id} /> : null}
                </div>
              );
            }),
          )}
        </>
      ) : null}
    </>
  );
}

/** The analysis choices a library of this kind keeps: built tasks for its
 *  kind only. */
export function ownTasks(form: LibraryForm, tasks: AnalysisTask[]): Record<string, boolean> {
  const out: Record<string, boolean> = {};
  for (const t of tasksFor(tasks, form.kind).filter((t) => t.built)) {
    for (const id of [t.id, ...(t.options ?? []).map((o) => o.id)]) {
      if (form.analysis[id] !== undefined) out[id] = form.analysis[id];
    }
  }
  return out;
}

/** A library's subtitle languages: the server's, or its own list. */
function SubtitleLanguagesRow({ value, onChange }: { value: string[] | null; onChange: (v: string[] | null) => void }) {
  const [info, setInfo] = useState<{ server: string[]; all: SubtitleLanguage[]; subscribed: boolean } | null>(null);
  useEffect(() => {
    api.subtitleSettings().then(
      (v) => setInfo({ server: v.settings.languages, all: v.languages, subscribed: v.subscribed }),
      () => {},
    );
  }, []);
  if (!info) return null;
  const own = value !== null;
  return (
    <>
      <Row
        label="Subtitle languages"
        note={
          own
            ? "This library's own languages for downloaded subtitles."
            : `The server's: ${languageNames(info.server, info.all) || "none"} (Settings → Subtitles).${info.subscribed ? "" : " Downloads come with a CineVault Cache subscription."}`
        }
      >
        <select className="cv-select" value={own ? "own" : "server"} onChange={(e) => onChange(e.target.value === "own" ? [...info.server] : null)}>
          <option value="server">The server's</option>
          <option value="own">Its own</option>
        </select>
      </Row>
      {own ? <LanguagePicker value={value} all={info.all} onChange={onChange} /> : null}
    </>
  );
}
