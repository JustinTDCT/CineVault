import type { ReactNode } from "react";

/** One setting: a label and note on the left, its control on the right. */
export function Row({ label, note, children, problem }: { label: ReactNode; note?: ReactNode; children?: ReactNode; problem?: boolean }) {
  return (
    <div className="cv-setting">
      <div className="cv-setting__text">
        <div className="cv-setting__label">{label}</div>
        {note ? <div className={`cv-setting__note${problem ? " is-problem" : ""}`}>{note}</div> : null}
      </div>
      {children ? <div className="cv-setting__control">{children}</div> : null}
    </div>
  );
}

/** An on/off switch. */
export function Switch({ on, onChange, label, disabled }: { on: boolean; onChange: (on: boolean) => void; label: string; disabled?: boolean }) {
  return (
    <button type="button" role="switch" aria-checked={on} aria-label={label} className="cv-switch" disabled={disabled} onClick={() => onChange(!on)}>
      <span className="cv-switch__thumb" />
    </button>
  );
}
