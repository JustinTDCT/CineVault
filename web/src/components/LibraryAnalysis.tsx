import { useState } from "react";
import { api, type AnalysisTask, type Library } from "../api";
import { TASK_TEXT, taskLabel, tasksFor } from "../analysis";
import { Dialog } from "./Dialog";

/** A library's own choices on Settings → Analysis: each task follows the
 *  server, or is on or off for this library. */
export function LibraryAnalysis({
  library,
  tasks,
  onClose,
  onSaved,
}: {
  library: Library;
  tasks: AnalysisTask[];
  onClose: () => void;
  onSaved: (lib: Library) => void;
}) {
  const [own, setOwn] = useState<Record<string, boolean>>({ ...(library.analysis ?? {}) });
  const [problem, setProblem] = useState("");
  const [saving, setSaving] = useState(false);
  const shown = tasksFor(tasks, library.media_type);

  async function save() {
    const change: Record<string, boolean | null> = {};
    for (const t of shown.filter((t) => t.built)) {
      const before = library.analysis?.[t.id];
      const after = own[t.id];
      if (before !== after) change[t.id] = after ?? null;
    }
    if (Object.keys(change).length === 0) {
      onClose();
      return;
    }
    setSaving(true);
    setProblem("");
    try {
      onSaved(await api.updateLibrary(library.id, { analysis: change }));
      onClose();
    } catch (e) {
      setProblem((e as Error).message);
    } finally {
      setSaving(false);
    }
  }

  return (
    <Dialog
      title={`Analysis for ${library.name}`}
      subtitle="Each task follows the server's setting (Settings → Analysis) unless this library chooses for itself."
      onClose={onClose}
      footer={
        <>
          <button className="cv-btn" onClick={onClose}>
            Cancel
          </button>
          <button className="cv-btn cv-btn--primary" onClick={save} disabled={saving}>
            {saving ? "Saving…" : "Save"}
          </button>
        </>
      }
    >
      <div className="cv-settings-group">
        {shown.map((t) => {
          const value = own[t.id] === undefined ? "" : own[t.id] ? "on" : "off";
          return (
            <div key={t.id} className="cv-setting">
              <div className="cv-setting__text">
                <div className="cv-setting__label">
                  {taskLabel(t.id)} {t.built ? null : <span className="cv-chip cv-chip--info">Coming later</span>}
                </div>
                <div className="cv-setting__note">{TASK_TEXT[t.id]?.off ?? TASK_TEXT[t.id]?.note}</div>
              </div>
              <div className="cv-setting__control">
                <select
                  className="cv-select"
                  aria-label={`${taskLabel(t.id)} in ${library.name}`}
                  value={value}
                  disabled={!t.built}
                  onChange={(e) =>
                    setOwn((x) => {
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
              </div>
            </div>
          );
        })}
        {problem ? <p className="settings-result is-problem">{problem}</p> : null}
      </div>
    </Dialog>
  );
}
