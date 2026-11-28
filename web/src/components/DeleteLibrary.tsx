import { useState } from "react";
import { api, type Deleted, type Keep, type Kept, type Library } from "../api";
import { itemNoun } from "../format";
import { Dialog } from "./Dialog";

/** Nothing is kept unless the person ticks it. */
export const KEEP_NOTHING: Keep = { details: false, art: false, progress: false, overlays: false };

/** The tick boxes, in order. */
export const KEEP_OPTIONS: { id: keyof Keep; label: string; note: string }[] = [
  {
    id: "details",
    label: "Matches and details",
    note: "What each title was matched to, its details, and your edits and locks. Nothing needs looking up again.",
  },
  { id: "art", label: "Posters and backgrounds you chose", note: "Including ones you uploaded." },
  { id: "progress", label: "Watch and reading progress", note: "Where you stopped in each title." },
  { id: "overlays", label: "Poster overlay layout", note: "The next new library of this kind starts with it." },
];

/** What a finished delete says. */
export function deletedSummary(d: Deleted, lib: Library): string {
  const parts = [`Deleted ${lib.name} and its ${d.titles} ${itemNoun(lib.media_type, d.titles)}.`];
  if (d.kept > 0) {
    parts.push(
      `Kept what you ticked for ${d.kept} ${d.kept === 1 ? "title" : "titles"}: it comes back when a scan finds the same files, in any folder.`,
    );
  }
  if (d.kept_overlays) parts.push("Its overlay layout waits for the next new library of its kind.");
  return parts.join(" ");
}

/** What deleted libraries left waiting, or "" for nothing. */
export function keptSummary(k: Kept): string {
  const parts: string[] = [];
  if (k.titles > 0) {
    parts.push(
      `${k.titles} ${k.titles === 1 ? "title" : "titles"} from deleted libraries ${k.titles === 1 ? "is" : "are"} waiting for ${k.titles === 1 ? "its" : "their"} files. A scan that finds the same files gives back what was kept.`,
    );
  }
  if (k.overlays.length > 0) {
    const names = k.overlays.map((o) => o.library_name).join(", ");
    parts.push(`Overlay layouts waiting for a new library: ${names}.`);
  }
  return parts.join(" ");
}

/** Confirms deleting a library and asks what to keep. */
export function DeleteLibrary({
  library,
  onClose,
  onDeleted,
}: {
  library: Library;
  onClose: () => void;
  onDeleted: (d: Deleted) => void;
}) {
  const [keep, setKeep] = useState<Keep>(KEEP_NOTHING);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");
  const noLayout = !library.poster_overlays;

  async function remove() {
    setBusy(true);
    setProblem("");
    try {
      onDeleted(await api.deleteLibrary(library.id, keep));
    } catch (e) {
      setProblem((e as Error).message);
      setBusy(false);
    }
  }

  return (
    <Dialog
      title={`Delete ${library.name}?`}
      subtitle="The library goes from CineVault with everything it knows about its titles. Your files aren't touched."
      onClose={onClose}
      footer={
        <>
          {problem ? <span className="settings-result is-problem">{problem}</span> : null}
          <button className="cv-btn" onClick={onClose} disabled={busy}>
            Cancel
          </button>
          <button className="cv-btn cv-btn--danger" onClick={remove} disabled={busy}>
            {busy ? "Deleting…" : `Delete ${library.name}`}
          </button>
        </>
      }
    >
      <p className="delete-lib__intro">
          Rebuilding it over the same files, say from a network share? Tick what to keep. Titles get it back when a scan finds their files,
          even in a different folder or under new names.
      </p>
      <div className="edit__fields">
        {KEEP_OPTIONS.map((o) => {
          const off = o.id === "overlays" && noLayout;
          return (
            <label key={o.id} className={`edit-switch${off ? " is-off" : ""}`}>
              <input
                type="checkbox"
                checked={keep[o.id] && !off}
                disabled={off || busy}
                onChange={(e) => setKeep((k) => ({ ...k, [o.id]: e.target.checked }))}
              />
              <span>
                <strong>{o.label}</strong>
                <span className="cv-caption">{off ? "This library uses the default layout, so there's nothing to keep." : o.note}</span>
              </span>
            </label>
          );
        })}
      </div>
    </Dialog>
  );
}
