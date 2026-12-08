import { useState } from "react";
import type { QueueState } from "../music";
import { formatClock } from "../format";
import { NewPlaylistDialog } from "./PlaylistDialogs";

/** The play queue (Music spec, decision 6): what's played, playing and
 *  next; drag to reorder, remove, clear, save as a playlist. */
export function QueuePanel({
  state,
  onJump,
  onRemove,
  onMove,
  onClear,
  onClose,
}: {
  state: QueueState;
  onJump: (i: number) => void;
  onRemove: (i: number) => void;
  onMove: (from: number, to: number) => void;
  onClear: () => void;
  onClose: () => void;
}) {
  const [drag, setDrag] = useState<number | null>(null);
  const [over, setOver] = useState<number | null>(null);
  const [saving, setSaving] = useState(false);
  const trackIds = state.items.map((x) => x.trackId).filter((x): x is number => !!x);
  const upcoming = state.items.length - state.index - 1;

  return (
    <aside className="queue-panel" aria-label="Queue">
      <header className="queue-panel__head">
        <h2>Queue</h2>
        <span className="cv-caption">
          {upcoming > 0 ? `${upcoming} up next` : "Nothing up next"}
          {state.shuffle ? " · shuffled" : ""}
        </span>
        <div className="queue-panel__actions">
          <button type="button" className="cv-btn cv-btn--small" disabled={!trackIds.length} onClick={() => setSaving(true)}>
            Save as playlist
          </button>
          <button type="button" className="cv-btn cv-btn--small" disabled={upcoming <= 0} onClick={onClear}>
            Clear
          </button>
          <button type="button" className="cv-btn cv-btn--small" onClick={onClose} aria-label="Close the queue">
            Close
          </button>
        </div>
      </header>
      <ol className="queue-list">
        {state.items.map((it, i) => (
          <li
            key={it.key}
            className={`queue-row${i === state.index ? " is-current" : ""}${i < state.index ? " is-played" : ""}${over === i && drag !== null ? " is-over" : ""}`}
            draggable
            onDragStart={(e) => {
              setDrag(i);
              e.dataTransfer.effectAllowed = "move";
              e.dataTransfer.setData("text/plain", String(i));
            }}
            onDragOver={(e) => {
              if (drag === null) return;
              e.preventDefault();
              setOver(i);
            }}
            onDragEnd={() => {
              setDrag(null);
              setOver(null);
            }}
            onDrop={(e) => {
              e.preventDefault();
              if (drag !== null) onMove(drag, i);
              setDrag(null);
              setOver(null);
            }}
          >
            <span className="queue-grip" aria-hidden="true">
              ⋮⋮
            </span>
            <button type="button" className="queue-song" onClick={() => onJump(i)} aria-current={i === state.index ? "true" : undefined}>
              <span className="queue-title">{it.title}</span>
              <span className="queue-sub">{[it.artist, it.album].filter(Boolean).join(" · ")}</span>
            </button>
            <span className="queue-time">{it.seconds ? formatClock(it.seconds) : ""}</span>
            <span className="queue-moves">
              <button type="button" className="queue-icon" disabled={i === 0} onClick={() => onMove(i, i - 1)} aria-label={`Move ${it.title} up`}>
                ↑
              </button>
              <button type="button" className="queue-icon" disabled={i === state.items.length - 1} onClick={() => onMove(i, i + 1)} aria-label={`Move ${it.title} down`}>
                ↓
              </button>
              <button type="button" className="queue-icon" onClick={() => onRemove(i)} aria-label={`Remove ${it.title} from the queue`} disabled={i === state.index && state.items.length === 1}>
                ×
              </button>
            </span>
          </li>
        ))}
      </ol>
      {saving ? <NewPlaylistDialog trackIds={trackIds} what={`${trackIds.length} songs from the queue`} onClose={() => setSaving(false)} /> : null}
    </aside>
  );
}
