import { useCallback, useEffect, useState } from "react";
import { api, type Channel, type ChannelEntry, type TitleCredits } from "../api";
import { channelLabel, clock, entryTitle, neighbours, useChannels } from "../channels";
import { Player } from "./Player";
import { toast } from "./Toast";

type Mode = "live" | "ondemand";

/**
 * Watching a channel: Live plays what's on now from where it's got to, the
 * same for everyone, and goes straight on to the next item; On demand plays
 * the person's own shuffle from where they left it. Up and down change
 * channel. Nothing is marked watched; plays go to History only when the
 * channel keeps them (decision 6).
 */
export function ChannelPlayer({
  channel,
  mode: startMode,
  onClose,
  onSwitch,
}: {
  channel: Channel;
  mode: Mode;
  onClose: () => void;
  /** Change to another channel (up and down). */
  onSwitch: (c: Channel, mode: Mode) => void;
}) {
  const [mode, setMode] = useState<Mode>(startMode);
  const [entry, setEntry] = useState<ChannelEntry | null>(null);
  const [startAt, setStartAt] = useState(0);
  const [next, setNext] = useState<ChannelEntry[]>([]);
  const [problem, setProblem] = useState("");
  const [loads, setLoads] = useState(0);
  // A music video's MTV-style credits: the cache's, else what the
  // library knows (song, artist, album, year).
  const [credits, setCredits] = useState<{ version: number; credits?: TitleCredits } | null>(null);
  useEffect(() => {
    if (!entry || entry.media_type !== "musicvideo") return;
    let live = true;
    const own: TitleCredits = { song: entry.title, artist: entry.artist ?? "", album: entry.album || undefined, year: entry.year || undefined };
    api.title(entry.title_id).then(
      (t) => live && setCredits({ version: entry.version_id, credits: t.credits?.song ? t.credits : own }),
      () => live && setCredits({ version: entry.version_id, credits: own }),
    );
    return () => {
      live = false;
    };
  }, [entry]);
  const { list } = useChannels();
  const around = neighbours(list?.channels ?? [], channel.id);

  const load = useCallback(
    async (action?: "next" | "fresh") => {
      setProblem("");
      try {
        if (mode === "live") {
          const n = await api.channelNow(channel.id);
          if (!n.now) {
            setEntry(null);
            setProblem(n.empty || "Nothing is on right now.");
            return;
          }
          setEntry(n.now);
          setStartAt(n.offset_seconds);
          setNext(n.next);
        } else {
          const p = await api.channelOnDemand(channel.id, action);
          setEntry(p.entry);
          setStartAt(p.position_seconds);
          setNext([]);
        }
        setLoads((k) => k + 1);
      } catch (e) {
        setEntry(null);
        setProblem((e as Error).message);
      }
    },
    [channel.id, mode],
  );
  useEffect(() => {
    load();
  }, [load]);

  // Up and down (and Page Up/Down) change channel.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const el = e.target as HTMLElement | null;
      if (el && (el.tagName === "INPUT" || el.tagName === "SELECT" || el.tagName === "TEXTAREA")) return;
      const to = e.key === "ArrowUp" || e.key === "PageUp" ? around.up : e.key === "ArrowDown" || e.key === "PageDown" ? around.down : undefined;
      if (to) {
        e.preventDefault();
        onSwitch(to, mode);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [around.up, around.down, mode, onSwitch]);

  const tick = (seconds: number) => {
    if (!entry) return;
    if (mode === "ondemand") api.channelOnDemand(channel.id, "save", seconds).catch(() => {});
    if (channel.record_history) api.channelPlayed(channel.id, entry.version_id).catch(() => {});
  };
  const ended = () => {
    if (entry && channel.record_history) api.channelPlayed(channel.id, entry.version_id).catch(() => {});
    load(mode === "ondemand" ? "next" : undefined);
  };

  const actions = (
    <>
      {around.down ? (
        <button type="button" className="cv-btn cv-btn--small" title={`Channel down: ${channelLabel(around.down)}`} onClick={() => onSwitch(around.down!, mode)}>
          ▼ {around.down.number}
        </button>
      ) : null}
      {around.up ? (
        <button type="button" className="cv-btn cv-btn--small" title={`Channel up: ${channelLabel(around.up)}`} onClick={() => onSwitch(around.up!, mode)}>
          ▲ {around.up.number}
        </button>
      ) : null}
      <div className="channel-mode" role="group" aria-label="Live or on demand">
        <button type="button" className={`cv-btn cv-btn--small${mode === "live" ? " is-on" : ""}`} aria-pressed={mode === "live"} onClick={() => setMode("live")}>
          Live
        </button>
        <button type="button" className={`cv-btn cv-btn--small${mode === "ondemand" ? " is-on" : ""}`} aria-pressed={mode === "ondemand"} onClick={() => setMode("ondemand")}>
          On demand
        </button>
      </div>
      {mode === "ondemand" ? (
        <>
          <button type="button" className="cv-btn cv-btn--small" onClick={() => load("next")}>
            Skip
          </button>
          <button
            type="button"
            className="cv-btn cv-btn--small"
            onClick={() => {
              load("fresh");
              toast("A fresh shuffle, just for you.");
            }}
          >
            Start fresh
          </button>
        </>
      ) : null}
    </>
  );

  if (!entry) {
    return (
      <div className="player" role="dialog" aria-modal="true" aria-label={`Channel ${channelLabel(channel)}`}>
        <div className="player-bar">
          <div className="player-meta">
            <p className="player-title">{channelLabel(channel)}</p>
            <p className="player-status">{problem || "Tuning in…"}</p>
          </div>
          <div className="player-actions">
            {actions}
            <button className="cv-btn" onClick={onClose} autoFocus>
              Close
            </button>
          </div>
        </div>
      </div>
    );
  }

  // Wait for a music video's credits so the player starts with them.
  if (entry.media_type === "musicvideo" && credits?.version !== entry.version_id) {
    return (
      <div className="player" role="dialog" aria-modal="true" aria-label={`Channel ${channelLabel(channel)}`}>
        <div className="player-bar">
          <div className="player-meta">
            <p className="player-title">{channelLabel(channel)}</p>
            <p className="player-status">Tuning in…</p>
          </div>
        </div>
      </div>
    );
  }
  const song = entry.media_type === "music";
  const following = next[0];
  return (
    <Player
      key={`${mode}-${entry.version_id}-${entry.start}-${loads}`}
      target={{
        versionId: entry.version_id,
        heading: `${channelLabel(channel)} — ${entryTitle(entry)}`,
        startAt,
        audioOnly: song,
        credits: entry.media_type === "musicvideo" ? credits?.credits : undefined,
        creditsOnJoin: mode === "live" && startAt > 1,
        poster: song ? `/api/versions/${entry.version_id}/cover` : undefined,
      }}
      onClose={onClose}
      onEnded={ended}
      onTick={tick}
      actions={actions}
      overlay={
        <div className="channel-overlay">
          {song ? (
            <div className="channel-song">
              <strong>{entry.song || entry.title}</strong>
              {entry.artist ? <span>{entry.artist}</span> : null}
              {entry.album ? <span className="cv-caption">{entry.album}</span> : null}
            </div>
          ) : null}
          {mode === "live" && following ? (
            <p className="channel-next">
              Next at {clock(following.start)}: {entryTitle(following)}
            </p>
          ) : null}
        </div>
      }
    />
  );
}
