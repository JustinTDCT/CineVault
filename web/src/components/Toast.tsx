import { useEffect, useSyncExternalStore } from "react";

// Short messages after an action ("Matched to TMDb"), at the bottom of the
// window, one at a time. Screen readers hear them through role="status".

type ToastMessage = { id: number; text: string; problem?: boolean };

let current: ToastMessage | null = null;
let nextId = 1;
const listeners = new Set<() => void>();

/** Shows a message for a few seconds. */
export function toast(text: string, problem = false) {
  current = { id: nextId++, text, problem };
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
    }, msg.problem ? 8000 : 4000);
    return () => window.clearTimeout(t);
  }, [msg]);
  return (
    <div className="cv-toast-area" role="status" aria-live="polite">
      {msg ? (
        <div key={msg.id} className={`cv-toast${msg.problem ? " is-problem" : ""}`}>
          {msg.text}
        </div>
      ) : null}
    </div>
  );
}
