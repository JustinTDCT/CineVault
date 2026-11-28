import { useCallback, useEffect, useState } from "react";
import { api, type FolderList } from "../api";
import { Dialog } from "./Dialog";
import { Icon } from "./Icon";

/** The steps of a path, for the clickable trail: "/mnt/a" → ["/", "/mnt", "/mnt/a"]. */
export function pathSteps(path: string): { label: string; path: string }[] {
  const steps = [{ label: "/", path: "/" }];
  let at = "";
  for (const part of path.split("/").filter(Boolean)) {
    at += "/" + part;
    steps.push({ label: part, path: at });
  }
  return steps;
}

/** Picks a folder on the server by walking its folders. */
export function FolderPicker({ start, onPick, onClose }: { start?: string; onPick: (path: string) => void; onClose: () => void }) {
  const [list, setList] = useState<FolderList | null>(null);
  const [problem, setProblem] = useState("");
  const open = useCallback((path?: string) => {
    setProblem("");
    api.folders(path).then(setList, (e) => setProblem((e as Error).message));
  }, []);
  useEffect(() => {
    // Start where the field points, or at the server's default when that fails.
    const first = start?.trim();
    if (!first) return open();
    api.folders(first).then(setList, () => open());
  }, [start, open]);

  return (
    <Dialog
      title="Choose a folder"
      subtitle="Folders on the CineVault server. Shares mounted on it (like /mnt) are here too."
      onClose={onClose}
      footer={
        <>
          <span className="folder-picker__chosen" title={list?.path}>
            {list?.path ?? ""}
          </span>
          <button className="cv-btn" onClick={onClose}>
            Cancel
          </button>
          <button className="cv-btn cv-btn--primary" disabled={!list} onClick={() => list && onPick(list.path)}>
            Use this folder
          </button>
        </>
      }
    >
      {list && list.places.length > 1 ? (
        <div className="folder-picker__places">
          {list.places.map((p) => (
            <button key={p} className={`cv-btn cv-btn--small${list.path === p ? " is-on" : ""}`} onClick={() => open(p)}>
              {p}
            </button>
          ))}
        </div>
      ) : null}
      {list ? (
        <nav className="folder-picker__trail" aria-label="Path">
          {pathSteps(list.path).map((s, i, all) => (
            <span key={s.path}>
              {i > 0 && i < all.length ? <Icon name="chevron" /> : null}
              {i === all.length - 1 ? (
                <strong>{s.label}</strong>
              ) : (
                <button className="folder-picker__step" onClick={() => open(s.path)}>
                  {s.label}
                </button>
              )}
            </span>
          ))}
        </nav>
      ) : null}
      {problem ? <p className="settings-result is-problem">{problem}</p> : null}
      <ul className="folder-picker__list">
        {list?.parent ? (
          <li>
            <button onClick={() => open(list.parent)}>
              <Icon name="up" /> Up to {list.parent}
            </button>
          </li>
        ) : null}
        {list?.folders.map((f) => (
          <li key={f}>
            <button onClick={() => open(list.path === "/" ? "/" + f : `${list.path}/${f}`)}>
              <Icon name="folders" /> {f}
            </button>
          </li>
        ))}
        {list && list.folders.length === 0 ? <li className="cv-caption folder-picker__empty">No folders in here.</li> : null}
        {list?.more ? <li className="cv-caption folder-picker__empty">More folders than can be listed; type the path instead.</li> : null}
        {!list && !problem ? <li className="cv-caption folder-picker__empty">Loading…</li> : null}
      </ul>
    </Dialog>
  );
}
