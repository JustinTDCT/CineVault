import { useEffect, useSyncExternalStore } from "react";

// Short messages after an action ("Matched to TMDb"), at the bottom of the
// window, one at a time. Screen readers hear them through role="status".

/** A button on a message, such as Undo. */
export type ToastAction = { label: string; run: () => void };

type ToastMessage = { id: number; text: string; problem?: boolean; action?: ToastAction };

let current: ToastMessage | null = null;
let nextId = 1;
const listeners = new Set<() => void>();

/** Shows a message for a few seconds (longer with a button). */
export function toast(text: string, problem = false, action?: ToastAction) {
  current = { id: nextId++, text, problem, action };
  listeners.forEach((l) => l());
}

function subscribe(l: () => void) {
  listeners.add(l);
  return () => listeners.delete(l);
}

export function Toaster() {
  const msg = useSyncExternalStore(subscribe, () => current);
  useEffect(() => {
    if (!msg) return;
    const t = window.setTimeout(() => {
      if (current?.id === msg.id) {
        current = null;
        listeners.forEach((l) => l());
      }
    }, msg.problem || msg.action ? 10000 : 4000);
    return () => window.clearTimeout(t);
  }, [msg]);
  return (
    <div className="cv-toast-area" role="status" aria-live="polite">
      {msg ? (
        <div key={msg.id} className={`cv-toast${msg.problem ? " is-problem" : ""}`}>
          {msg.text}
          {msg.action ? (
            <button
              type="button"
              className="cv-toast__action"
              onClick={() => {
                const run = msg.action!.run;
                current = null;
                listeners.forEach((l) => l());
                run();
              }}
            >
              {msg.action.label}
            </button>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}
