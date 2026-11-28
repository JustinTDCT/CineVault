import { useState } from "react";
import { api, type Title } from "../api";
import { fieldLabel } from "../format";
import { EditTitleDialog } from "./EditTitle";

export { editFromDraft } from "./EditTitle";

/** Edit and Lock under a title's description, and what's kept as edited. */
export function TitleEditor({ title, onChanged }: { title: Title; onChanged: () => void }) {
  const [editing, setEditing] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  async function setLocks(locked: boolean, fieldsLocked: string[]) {
    setBusy(true);
    setError("");
    try {
      await api.setLocks(title.id, { locked, fields: fieldsLocked });
      onChanged();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  const locked = !!title.locked;
  const lockedFields = title.locked_fields ?? [];

  return (
    <div className="title-locks">
      <button className="cv-btn cv-btn--small" onClick={() => setEditing(true)}>
        Edit…
      </button>
      <button
        className={`cv-btn cv-btn--small${locked ? " is-active" : ""}`}
        aria-pressed={locked}
        disabled={busy}
        onClick={() => setLocks(!locked, lockedFields)}
        title={locked ? "Let lookups and the CineVault Cache update this title again" : "Stop lookups and the CineVault Cache from changing this title"}
      >
        {locked ? "Locked" : "Lock"}
      </button>
      {locked ? <span className="cv-caption">Nothing changes this title automatically.</span> : null}
      {!locked && lockedFields.length ? (
        <span className="cv-caption">
          Kept as set:{" "}
          {lockedFields.map((f, i) => (
            <span key={f}>
              {i ? ", " : ""}
              {f === "backdrop" ? "Background" : fieldLabel(f, title.media_type)}{" "}
              <button
                type="button"
                className="link-button"
                disabled={busy}
                onClick={() => setLocks(false, lockedFields.filter((x) => x !== f))}
                title={`Let the next lookup change the ${fieldLabel(f, title.media_type).toLowerCase()}`}
              >
                (unlock)
              </button>
            </span>
          ))}
        </span>
      ) : null}
      {error ? <span className="cv-hint is-problem">{error}</span> : null}
      {editing ? <EditTitleDialog title={title} onClose={() => setEditing(false)} onSaved={onChanged} /> : null}
    </div>
  );
}
