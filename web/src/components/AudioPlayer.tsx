import { createContext, useCallback, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { api } from "../api";
import { chapterAt, formatClock } from "../format";
import {
  REPEAT_NEXT,
  addToQueue as queueAdd,
  clearUpcoming,
  countsAsPlayed,
  keyed,
  moveItem,
  nextIndex,
  playNext as queuePlayNext,
  readPrefs,
  removeAt,
  setShuffle as queueShuffle,
  startQueue,
  storePrefs,
  type PlayerPrefs,
  type QueueSong,
  type QueueState,
  type Repeat,
} from "../music";
import { linkTo } from "../router";
import { useOptionalProfile } from "../pages/AuthGate";
import { QueuePanel } from "./QueuePanel";
import { BookUpNext } from "./BookUpNext";

/** One song or audiobook file to play (the queue gives it a key). */
export type QueueItem = Omit<QueueSong, "key">;

interface AudioApi {
  queue: QueueSong[];
  index: number;
  playing: boolean;
  /** Seconds into the current file. */
  time: number;
  /** Replace the queue and start at item start ("random" for a Shuffle
   *  button, which also turns shuffle on). */
  play: (items: QueueItem[], start?: number | "random") => void;
  playNext: (items: QueueItem[]) => void;
  addToQueue: (items: QueueItem[]) => void;
  toggle: () => void;
  /** Jump within the current file. */
  seek: (seconds: number) => void;
}

const AudioContext = createContext<AudioApi | null>(null);

export function useAudio(): AudioApi {
  const a = useContext(AudioContext);
  if (!a) throw new Error("useAudio needs an AudioProvider");
  return a;
}

const SPEEDS = [1, 1.25, 1.5, 1.75, 2, 0.75];
const SAVE_EVERY_MS = 15_000;
/** The next song starts loading this long before the current one ends. */
const PRELOAD_SECONDS = 30;
const fileUrl = (versionId: number) => `/api/versions/${versionId}/file`;

/**
 * Keeps the app's audio (music and audiobooks) playing while you move
 * between pages, and shows the now-playing bar. Two <audio> elements take
 * turns: the next song loads in the idle one ahead of time and starts the
 * moment the current one ends (near-gapless), or fades in over it
 * (crossfade). For audiobooks it saves the listening position as you go;
 * for songs it counts plays.
 */
export function AudioProvider({ children }: { children: ReactNode }) {
  const who = useOptionalProfile();
  const profileId = who?.profile.id;
  const els = [useRef<HTMLAudioElement>(null), useRef<HTMLAudioElement>(null)];
  const active = useRef(0);
  const [q, setQ] = useState<QueueState>({ items: [], index: 0, shuffle: false });
  const [prefs, setPrefs] = useState<PlayerPrefs>(() => readPrefs(profileId));
  const [playing, setPlaying] = useState(false);
  const [time, setTime] = useState(0);
  const [duration, setDuration] = useState(0);
  const [speed, setSpeed] = useState(1);
  const [error, setError] = useState("");
  const [showQueue, setShowQueue] = useState(false);
  const [showSettings, setShowSettings] = useState(false);
  const lastSave = useRef(0);
  // Play counting for the current song.
  const listened = useRef({ key: "", seconds: 0, last: 0, sent: false });
  // A crossfade under way.
  const fading = useRef<number | null>(null);

  useEffect(() => setPrefs(readPrefs(profileId)), [profileId]);
  const changePrefs = useCallback(
    (p: Partial<PlayerPrefs>) =>
      setPrefs((old) => {
        const next = { ...old, ...p };
        storePrefs(next, profileId);
        return next;
      }),
    [profileId],
  );

  const current = q.items[q.index];
  const book = current?.book;
  const [finished, setFinished] = useState<number | null>(null);
  // Something else started: the up-next offer goes.
  useEffect(() => setFinished(null), [current?.key]);
  const el = () => els[active.current].current;
  const idle = () => els[1 - active.current].current;

  const saveProgress = useCallback(() => {
    const a = els[active.current].current;
    if (!a || !current?.book || !Number.isFinite(a.currentTime)) return;
    lastSave.current = Date.now();
    api.saveProgress(current.book.titleId, current.versionId, a.currentTime);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [current]);

  const stopFade = () => {
    if (fading.current !== null) {
      window.clearInterval(fading.current);
      fading.current = null;
    }
  };

  // Start the current item when it changes: from the idle element when it
  // already holds it (preloaded or fading in), else loaded fresh. A layout
  // effect, so the elements swap before any of their events are handled.
  useLayoutEffect(() => {
    if (!current) return;
    setError("");
    const a = el();
    const b = idle();
    if (!a || !b) return;
    if (b.dataset.key === current.key && b.src) {
      stopFade();
      active.current = 1 - active.current;
      b.volume = 1;
      a.pause();
      a.removeAttribute("src");
      a.dataset.key = "";
      a.load();
      if (b.paused) b.play().catch(() => {});
      setTime(b.currentTime);
      setDuration(b.duration || 0);
    } else if (a.dataset.key !== current.key) {
      stopFade();
      b.pause();
      b.removeAttribute("src");
      b.dataset.key = "";
      setTime(0);
      a.volume = 1;
      a.src = fileUrl(current.versionId);
      a.dataset.key = current.key;
      const start = current.book?.startAt ?? 0;
      if (start > 0) a.addEventListener("loadedmetadata", () => (a.currentTime = start), { once: true });
      a.play().catch(() => {
        /* autoplay refused or file unplayable: the error handler reports the latter */
      });
    }
    el()!.playbackRate = current.book ? speed : 1;
    listened.current = { key: current.key, seconds: 0, last: 0, sent: false };
    // speed is applied separately below; reloading the file for it would restart it
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [current?.key]);

  useEffect(() => {
    const a = el();
    if (a) a.playbackRate = book ? speed : 1;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [speed, book]);

  // Save the position when the page is closed mid-book.
  useEffect(() => {
    window.addEventListener("pagehide", saveProgress);
    return () => window.removeEventListener("pagehide", saveProgress);
  }, [saveProgress]);

  const play = useCallback(
    (items: QueueItem[], start: number | "random" = 0) => {
      saveProgress();
      const shuffle = start === "random" ? true : prefs.shuffle && !items[0]?.book;
      if (start === "random" && !prefs.shuffle) changePrefs({ shuffle: true });
      setQ(startQueue(keyed(items), start, shuffle));
    },
    [saveProgress, prefs.shuffle, changePrefs],
  );
  const playNext = useCallback((items: QueueItem[]) => setQ((old) => queuePlayNext(old, keyed(items))), []);
  const addToQueue = useCallback((items: QueueItem[]) => setQ((old) => queueAdd(old, keyed(items))), []);

  const toggle = useCallback(() => {
    const a = el();
    if (!a) return;
    if (a.paused) a.play().catch(() => {});
    else a.pause();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const seek = useCallback((s: number) => {
    const a = el();
    if (a) a.currentTime = Math.max(0, Math.min(s, a.duration || s));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const goTo = useCallback((i: number | null) => {
    if (i === null) return;
    setQ((old) => {
      if (i === old.index) {
        const a = el();
        if (a) {
          a.currentTime = 0;
          a.play().catch(() => {});
        }
        return old;
      }
      return { ...old, index: i };
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const next = useCallback(() => goTo(nextIndex(q, prefs.repeat, false)), [goTo, q, prefs.repeat]);
  const prev = useCallback(() => {
    const a = el();
    // Like most players: back to the start of the song unless you're in its first seconds.
    if (a && a.currentTime > 3) a.currentTime = 0;
    else goTo(Math.max(0, q.index - 1));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [goTo, q.index]);

  const close = useCallback(() => {
    saveProgress();
    stopFade();
    for (const r of els) {
      const a = r.current;
      if (a) {
        a.pause();
        a.removeAttribute("src");
        a.dataset.key = "";
        a.load();
      }
    }
    setQ({ items: [], index: 0, shuffle: false });
    setShowQueue(false);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [saveProgress]);

  // What comes after the current song, ready in the idle element.
  const upcoming = (() => {
    if (!current || book) return null;
    const i = nextIndex(q, prefs.repeat, true);
    return i === null || i === q.index ? null : q.items[i];
  })();

  const onTime = (a: HTMLAudioElement) => {
    // Only the element holding the current item speaks for it.
    if (a !== el() || !current || a.dataset.key !== current.key) return;
    const t = a.currentTime;
    setTime(t);
    if (book && Date.now() - lastSave.current > SAVE_EVERY_MS) saveProgress();
    if (book || !current) return;
    // Count the play (seeks don't count as listening).
    const l = listened.current;
    if (l.key === current.key) {
      const d = t - l.last;
      if (d > 0 && d < 2) l.seconds += d;
      l.last = t;
      if (!l.sent && countsAsPlayed(l.seconds, a.duration)) {
        l.sent = true;
        api.songPlayed(current.versionId, l.seconds).catch(() => {});
      }
    }
    const left = (a.duration || 0) - t;
    const b = idle();
    if (!upcoming || !b || !Number.isFinite(left)) return;
    if (left < PRELOAD_SECONDS && b.dataset.key !== upcoming.key) {
      b.src = fileUrl(upcoming.versionId);
      b.dataset.key = upcoming.key;
      b.preload = "auto";
      b.volume = 1;
      b.load();
    }
    // Crossfade: the next song fades in over the end of this one.
    const fade = prefs.crossfade;
    if (fade > 0 && left <= fade && fading.current === null && b.dataset.key === upcoming.key && !a.paused) {
      const steps = Math.max(1, Math.round((Math.min(fade, left) * 1000) / 100));
      let n = 0;
      b.currentTime = 0;
      b.volume = 0;
      b.play().catch(() => {});
      fading.current = window.setInterval(() => {
        n += 1;
        const f = Math.min(1, n / steps);
        a.volume = Math.max(0, 1 - f);
        b.volume = f;
        if (f >= 1) {
          stopFade();
          const key = upcoming.key;
          setQ((old) => {
            const i = old.items.findIndex((x) => x.key === key);
            return i < 0 ? old : { ...old, index: i };
          });
        }
      }, 100);
    }
  };

  const onEnded = (a: HTMLAudioElement) => {
    if (a !== el() || !current || a.dataset.key !== current.key) return;
    if (fading.current !== null) return; // the crossfade moves on
    const i = nextIndex(q, book ? "off" : prefs.repeat, true);
    if (i === null) {
      setPlaying(false);
      // An audiobook ended: offer the next in its series.
      if (book) setFinished(book.titleId);
    } else goTo(i);
  };

  // The operating system's media keys and lock-screen controls.
  useEffect(() => {
    const ms = navigator.mediaSession;
    if (!ms || !current) return;
    ms.metadata = new MediaMetadata({
      title: current.title,
      artist: current.artist,
      album: current.album,
      artwork: current.coverUrl ? [{ src: current.coverUrl }] : [],
    });
    ms.setActionHandler("play", toggle);
    ms.setActionHandler("pause", toggle);
    ms.setActionHandler("nexttrack", nextIndex(q, prefs.repeat, false) !== null ? next : null);
    ms.setActionHandler("previoustrack", prev);
    ms.setActionHandler("seekbackward", current.book ? () => seek((el()?.currentTime ?? 0) - 30) : null);
    ms.setActionHandler("seekforward", current.book ? () => seek((el()?.currentTime ?? 0) + 30) : null);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [current, q, prefs.repeat, next, prev, toggle, seek]);

  const value = useMemo(
    () => ({ queue: q.items, index: q.index, playing, time, play, playNext, addToQueue, toggle, seek }),
    [q.items, q.index, playing, time, play, playNext, addToQueue, toggle, seek],
  );
  const chapter = book ? chapterAt(book.chapters, time) : undefined;
  const audioProps = (i: number) => ({
    ref: els[i],
    preload: "auto" as const,
    onPlay: (e: React.SyntheticEvent<HTMLAudioElement>) => e.currentTarget === el() && setPlaying(true),
    onPause: (e: React.SyntheticEvent<HTMLAudioElement>) => {
      if (e.currentTarget !== el()) return;
      setPlaying(false);
      saveProgress();
    },
    onTimeUpdate: (e: React.SyntheticEvent<HTMLAudioElement>) => onTime(e.currentTarget),
    onDurationChange: (e: React.SyntheticEvent<HTMLAudioElement>) => e.currentTarget === el() && setDuration(e.currentTarget.duration),
    onEnded: (e: React.SyntheticEvent<HTMLAudioElement>) => onEnded(e.currentTarget),
    onError: (e: React.SyntheticEvent<HTMLAudioElement>) => {
      if (e.currentTarget === el() && current && e.currentTarget.dataset.key) setError("This browser can't play this file's format.");
    },
  });
  const hasNext = nextIndex(q, prefs.repeat, false) !== null;
  const repeatLabel: Record<Repeat, string> = { off: "Repeat is off", all: "Repeating the queue", one: "Repeating this song" };

  return (
    <AudioContext.Provider value={value}>
      {children}
      <audio {...audioProps(0)} />
      <audio {...audioProps(1)} />
      {current && showQueue ? (
        <QueuePanel
          state={q}
          onJump={(i) => goTo(i)}
          onRemove={(i) => setQ((old) => removeAt(old, i))}
          onMove={(from, to) => setQ((old) => moveItem(old, from, to))}
          onClear={() => setQ((old) => clearUpcoming(old))}
          onClose={() => setShowQueue(false)}
        />
      ) : null}
      {current ? (
        <div className={`nowplaying${book ? " nowplaying-book" : ""}`} role="region" aria-label="Now playing">
          {finished !== null ? (
            <BookUpNext
              key={finished}
              finishedId={finished}
              onPlay={(items) => {
                setFinished(null);
                play(items, 0);
              }}
              onClose={() => setFinished(null)}
            />
          ) : null}
          <div className="np-song">
            {current.coverUrl ? (
              <img className="np-cover" src={current.coverUrl} alt="" onError={(e) => (e.currentTarget.style.visibility = "hidden")} />
            ) : (
              <span className="np-cover np-cover-blank" aria-hidden="true" />
            )}
            <div className="np-text">
              <p className="np-title">{current.href ? <a {...linkTo(current.href)}>{current.title}</a> : current.title}</p>
              <p className="np-sub">
                {error ||
                  (chapter ? (
                    chapter.name
                  ) : (
                    <>
                      {current.artistHref ? <a {...linkTo(current.artistHref)}>{current.artist}</a> : current.artist}
                      {current.album ? ` · ${current.album}` : ""}
                    </>
                  ))}
              </p>
            </div>
          </div>

          <div className="np-controls">
            {book ? (
              <button className="np-btn np-skip" onClick={() => seek(time - 30)} aria-label="Back 30 seconds">
                <Icon d="M12 5V1L7 6l5 5V7a6 6 0 1 1-6 6H4a8 8 0 1 0 8-8z" />
                <span aria-hidden="true">30</span>
              </button>
            ) : (
              <>
                <button
                  className={`np-btn np-toggle${q.shuffle ? " is-on" : ""}`}
                  onClick={() => {
                    changePrefs({ shuffle: !q.shuffle });
                    setQ((old) => queueShuffle(old, !old.shuffle));
                  }}
                  aria-pressed={q.shuffle}
                  aria-label="Shuffle"
                  title={q.shuffle ? "Shuffle is on" : "Shuffle is off"}
                >
                  <Icon d="M10.6 9.2 5.4 4 4 5.4l5.2 5.2 1.4-1.4zM14.5 4l2 2L4 18.6 5.4 20 18 7.5l2 2V4h-5.5zm.3 9.4-1.4 1.4 3.1 3.1-2 2H20v-5.5l-2 2-3.2-3z" />
                </button>
                <button className="np-btn" onClick={prev} aria-label="Previous song">
                  <Icon d="M6 5h2v14H6zM20 5v14L9 12z" />
                </button>
              </>
            )}
            <button className="np-btn np-play" onClick={toggle} aria-label={playing ? "Pause" : "Play"}>
              {playing ? <Icon d="M6 5h4v14H6zM14 5h4v14h-4z" /> : <Icon d="M7 4v16l13-8z" />}
            </button>
            {book ? (
              <button className="np-btn np-skip" onClick={() => seek(time + 30)} aria-label="Forward 30 seconds">
                <Icon d="M12 5V1l5 5-5 5V7a6 6 0 1 0 6 6h2a8 8 0 1 1-8-8z" />
                <span aria-hidden="true">30</span>
              </button>
            ) : (
              <>
                <button className="np-btn" onClick={next} disabled={!hasNext} aria-label="Next song">
                  <Icon d="M16 5h2v14h-2zM4 5v14l11-7z" />
                </button>
                <button
                  className={`np-btn np-toggle${prefs.repeat !== "off" ? " is-on" : ""}`}
                  onClick={() => changePrefs({ repeat: REPEAT_NEXT[prefs.repeat] })}
                  aria-label={`${repeatLabel[prefs.repeat]}; change`}
                  title={repeatLabel[prefs.repeat]}
                >
                  <Icon d="M7 7h10v3l4-4-4-4v3H5v6h2V7zm10 10H7v-3l-4 4 4 4v-3h12v-6h-2v4z" />
                  {prefs.repeat === "one" ? <span className="np-one" aria-hidden="true">1</span> : null}
                </button>
              </>
            )}
          </div>

          <div className="np-seek">
            <span className="np-time">{formatClock(time)}</span>
            <input
              type="range"
              min={0}
              max={duration || 0}
              step={1}
              value={Math.min(time, duration || 0)}
              onChange={(e) => seek(Number(e.target.value))}
              aria-label={book ? "Position in book" : "Position in song"}
              aria-valuetext={`${formatClock(time)} of ${formatClock(duration)}`}
            />
            <span className="np-time">{book ? `-${formatClock(Math.max(0, duration - time))}` : formatClock(duration)}</span>
          </div>

          <div className="np-end">
            {book ? (
              <button
                className="np-speed"
                onClick={() => setSpeed(SPEEDS[(SPEEDS.indexOf(speed) + 1) % SPEEDS.length])}
                aria-label={`Playback speed ${speed} times; change`}
              >
                {speed}×
              </button>
            ) : (
              <>
                <button
                  className={`np-btn np-toggle${showQueue ? " is-on" : ""}`}
                  onClick={() => setShowQueue((v) => !v)}
                  aria-pressed={showQueue}
                  aria-label={`Queue: ${q.index + 1} of ${q.items.length}`}
                  title="Queue"
                >
                  <Icon d="M3 6h12v2H3zm0 5h12v2H3zm0 5h8v2H3zm14-5v6.2a3 3 0 1 0 2 2.8V13h3v-2h-5z" />
                  <span className="np-count">
                    {q.index + 1}/{q.items.length}
                  </span>
                </button>
                <div className="np-settings">
                  <button
                    className={`np-btn np-toggle${prefs.crossfade ? " is-on" : ""}`}
                    onClick={() => setShowSettings((v) => !v)}
                    aria-expanded={showSettings}
                    aria-label="Crossfade"
                    title={prefs.crossfade ? `Crossfade ${prefs.crossfade} s` : "Crossfade is off"}
                  >
                    <Icon d="M4 18c5 0 7-12 16-12v2C13 8 11 20 4 20zm0-12v2c3.2 0 5 2.3 6.4 5l1.2-1.6C10 8.6 7.7 6 4 6zm16 12c-2.2 0-3.8-1-5-2.5l-1.2 1.6C15.3 19 17.4 20 20 20z" />
                  </button>
                  {showSettings ? (
                    <div className="np-popover" role="dialog" aria-label="Crossfade">
                      <label>
                        <span>
                          Crossfade: <strong>{prefs.crossfade ? `${prefs.crossfade} s` : "off"}</strong>
                        </span>
                        <input
                          type="range"
                          min={0}
                          max={12}
                          step={1}
                          value={prefs.crossfade}
                          onChange={(e) => changePrefs({ crossfade: Number(e.target.value) })}
                          aria-label="Crossfade seconds"
                        />
                      </label>
                      <p className="cv-caption">Off: the next song starts the moment this one ends.</p>
                    </div>
                  ) : null}
                </div>
              </>
            )}
            <button className="np-btn" onClick={close} aria-label="Stop and close the player">
              <Icon d="M6.4 5 5 6.4 10.6 12 5 17.6 6.4 19l5.6-5.6 5.6 5.6 1.4-1.4-5.6-5.6L19 6.4 17.6 5 12 10.6z" />
            </button>
          </div>
        </div>
      ) : null}
    </AudioContext.Provider>
  );
}

function Icon({ d }: { d: string }) {
  return (
    <svg viewBox="0 0 24 24" width="20" height="20" aria-hidden="true" focusable="false">
      <path d={d} fill="currentColor" />
    </svg>
  );
}
