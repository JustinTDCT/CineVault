import { useCallback, useEffect, useState } from "react";
import { api, type AnalysisSettings, type AnalysisTask, type Library, type LibraryKind } from "../api";
import {
  OPTION_TEXT,
  TASK_TEXT,
  fingerprintCounts,
  kindOn,
  kindsWithChoices,
  needsOff,
  overrideNote,
  phashCounts,
  phashNow,
  serverOn,
  taskLabel,
} from "../analysis";
import { KINDS } from "../kinds";
import { Row, Switch } from "./SettingRow";
import { toast } from "./Toast";

// Settings → Analysis. Gather tasks collect data in the background after
// files are added; features use it. Every task has an Auto switch, and
// built ones a Run now button that works whether Auto is on or not. Below,
// each kind of library can choose differently from the server, and each
// library can too (Settings → Libraries → a library's Settings…).

const KIND_LABEL: Record<string, string> = Object.fromEntries(KINDS.map((k) => [k.type, k.label]));

export function AnalysisSettingsSection({ libraries }: { libraries: Library[] | null }) {
  const [settings, setSettings] = useState<AnalysisSettings | null>(null);
  const [problem, setProblem] = useState("");
  const load = useCallback(() => {
    api.analysis().then(
      (s) => (setSettings(s), setProblem("")),
      (e) => setProblem((e as Error).message),
    );
  }, []);
  useEffect(load, [load]);
  // Keep the counts moving while files are being fingerprinted.
  const busy = !!settings?.phash?.worker?.current || (settings?.phash?.files?.waiting ?? 0) > 0;
  useEffect(() => {
    if (!busy) return;
    const t = window.setInterval(load, 10000);
    return () => window.clearInterval(t);
  }, [busy, load]);
  if (!settings) return problem ? <p className="settings-notice">{problem}</p> : <p className="cv-caption">Loading…</p>;

  async function set(id: string, on: boolean) {
    setProblem("");
    try {
      setSettings(await api.setAnalysis({ [id]: on }));
    } catch (e) {
      setProblem((e as Error).message);
      load();
    }
  }
  async function setKind(kind: LibraryKind, id: string, value: boolean | null) {
    setProblem("");
    try {
      setSettings(await api.setAnalysisKind(kind, { [id]: value }));
    } catch (e) {
      setProblem((e as Error).message);
    }
  }

  const gather = settings.tasks.filter((t) => t.gather);
  const features = settings.tasks.filter((t) => t.needs);
  const audio = settings.tasks.filter((t) => !t.gather && !t.needs);
  return (
    <div className="cv-settings-group analysis-settings">
      {problem ? <p className="settings-notice">{problem}</p> : null}
      <h3 className="analysis-settings__heading">Gather in the background</h3>
      <p className="cv-caption settings-blurb">
        Runs after files are added, one at a time and never while a scan runs, so what's been added is ready to use straight away. Turn Auto off to
        gather only when you press Run now.
      </p>
      {gather.map((t) => (
        <TaskRow key={t.id} task={t} settings={settings} libraries={libraries} onSet={set} onRan={load} />
      ))}
      <h3 className="analysis-settings__heading">Features</h3>
      <p className="cv-caption settings-blurb">Each uses what's gathered above. While its gather task is off, a feature runs only when you start it.</p>
      {features.map((t) => (
        <TaskRow key={t.id} task={t} settings={settings} libraries={libraries} onSet={set} onRan={load} />
      ))}
      <h3 className="analysis-settings__heading">Sound</h3>
      {audio.map((t) => (
        <TaskRow key={t.id} task={t} settings={settings} libraries={libraries} onSet={set} onRan={load} />
      ))}
      <KindChoices settings={settings} onSet={setKind} />
    </div>
  );
}

function TaskRow({
  task: t,
  settings,
  libraries,
  onSet,
  onRan,
}: {
  task: AnalysisTask;
  settings: AnalysisSettings;
  libraries: Library[] | null;
  onSet: (id: string, on: boolean) => void;
  onRan: () => void;
}) {
  const text = TASK_TEXT[t.id];
  const others = overrideNote(t, libraries ?? [], settings.types, KIND_LABEL);
  const missing = needsOff(t, settings.tasks);
  const prints = settings.fingerprints;
  const ph = settings.phash;
  let status = "";
  let now = "";
  let waiting = "";
  let lastError = "";
  if (t.id === "fingerprint" && prints) {
    status = fingerprintCounts(prints.files);
    waiting = prints.waiting && prints.waiting !== "turned off" ? prints.waiting : "";
    lastError = prints.worker?.last_error ?? "";
  }
  if (t.id === "phash" && ph) {
    status = phashCounts(ph.files);
    now = phashNow(ph.worker);
    lastError = ph.worker?.last_error ?? "";
  }
  return (
    <div className={`analysis-task${t.built ? "" : " is-later"}`}>
      <Row
        label={
          <>
            {taskLabel(t.id)} {t.built ? null : <span className="cv-chip cv-chip--info">Coming later</span>}
          </>
        }
        problem={!!waiting || !!lastError}
        note={
          <>
            {text?.note}
            {missing ? (
              <span className="settings-result">
                Needs {taskLabel(missing.id)}, which is off: runs only when you start it.
              </span>
            ) : null}
            {others ? <span className="settings-result">{others}.</span> : null}
            {status ? <span className="settings-result">{status}</span> : null}
            {now ? <span className="settings-result">{now}</span> : null}
            {waiting ? <span className="settings-result is-problem">Waiting: {waiting}.</span> : null}
            {lastError ? <span className="settings-result is-problem">Last problem: {lastError}</span> : null}
          </>
        }
      >
        <label className="analysis-task__auto">
          <span>Auto</span>
          <Switch on={t.on} label={`${taskLabel(t.id)}: automatically`} disabled={!t.built} onChange={(v) => onSet(t.id, v)} />
        </label>
      </Row>
      {text?.offList ? (
        <div className="analysis-task__off">
          <strong>When it's off:</strong>
          <ul>
            {text.offList.map((l) => (
              <li key={l}>{l}</li>
            ))}
          </ul>
        </div>
      ) : null}
      {t.options?.map((o) => (
        <label key={o.id} className="analysis-task__option">
          <input type="checkbox" checked={o.on} disabled={!t.built} onChange={(e) => onSet(o.id, e.target.checked)} />
          <span>
            <strong>{OPTION_TEXT[o.id]?.label ?? o.id}</strong>
            <span className="cv-caption"> {OPTION_TEXT[o.id]?.note}</span>
          </span>
        </label>
      ))}
      {t.built && t.id === "phash" ? <RunNow task={t} deep={serverOn(settings.tasks, "phash_deep")} onRan={onRan} /> : null}
    </div>
  );
}

/** Run now: every library this task applies to, whether Auto is on or not. */
export function RunNow({ task, deep, libraryId, onRan }: { task: AnalysisTask; deep: boolean; libraryId?: number; onRan?: () => void }) {
  const [busy, setBusy] = useState(false);
  const run = async () => {
    setBusy(true);
    try {
      const r = await api.runAnalysis({ task: task.id, library_id: libraryId, deep });
      toast(
        r.queued === 0
          ? "Nothing to do: every video is already fingerprinted."
          : `${r.queued.toLocaleString()} ${r.queued === 1 ? "video" : "videos"} queued${deep ? " with a deep scan" : ""}. It runs in the background.`,
      );
      onRan?.();
    } catch (e) {
      toast((e as Error).message, true);
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="analysis-task__run">
      <button type="button" className="cv-btn cv-btn--small" disabled={busy} onClick={run}>
        Run now{deep ? " (with deep scan)" : ""}
      </button>
      <span className="cv-caption">
        Fingerprints the videos {libraryId ? "in this library" : "in every library"} that aren't yet, whether Auto is on or not.
      </span>
    </div>
  );
}

/** Each kind of library's own choices: Server setting, On or Off. */
function KindChoices({ settings, onSet }: { settings: AnalysisSettings; onSet: (kind: LibraryKind, id: string, value: boolean | null) => void }) {
  const kinds = kindsWithChoices(settings.tasks, KINDS);
  const built = settings.tasks.filter((t) => t.built);
  return (
    <>
      <h3 className="analysis-settings__heading">By kind of library</h3>
      <p className="cv-caption settings-blurb">
        A kind of library can choose differently from the server, and each library can choose for itself (Settings → Libraries → a library's
        Settings…). The closest choice wins.
      </p>
      <div className="analysis-kinds">
        {kinds.map((kind) => {
          const choices = built
            .filter((t) => t.media_types.includes(kind))
            .flatMap((t) => [{ id: t.id, label: `${taskLabel(t.id)} (Auto)` }, ...(t.options ?? []).map((o) => ({ id: o.id, label: taskLabel(o.id) }))]);
          return (
            <div key={kind} className="analysis-kinds__kind">
              <h4>{KIND_LABEL[kind] ?? kind}</h4>
              {choices.map((c) => {
                const own = settings.types?.[kind]?.[c.id];
                return (
                  <label key={c.id} className="analysis-kinds__choice">
                    <span>{c.label}</span>
                    <select
                      className="cv-select"
                      aria-label={`${KIND_LABEL[kind] ?? kind}: ${c.label}`}
                      value={own === undefined ? "" : own ? "on" : "off"}
                      onChange={(e) => onSet(kind, c.id, e.target.value === "" ? null : e.target.value === "on")}
                    >
                      <option value="">Server setting ({serverOn(settings.tasks, c.id) ? "on" : "off"})</option>
                      <option value="on">On</option>
                      <option value="off">Off</option>
                    </select>
                  </label>
                );
              })}
              <p className="cv-caption">
                Now: {choices.map((c) => `${c.label.replace(" (Auto)", "")} ${kindOn(settings, kind, c.id) ? "on" : "off"}`).join(" · ")}
              </p>
            </div>
          );
        })}
      </div>
    </>
  );
}
