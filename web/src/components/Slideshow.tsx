import { useCallback, useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { api, type Picture, type Playlist, type Song } from "../api";
import { SLIDESHOW_DEFAULTS, nextSlide, pictureURL, slideOrder, takenLabel, type SlideshowSettings } from "../pictures";
import { songItem } from "../music";
import { useAudio } from "./AudioPlayer";
import { Dialog, portalRoot } from "./Dialog";

const KEY = "cv.slideshow";

function readSettings(): SlideshowSettings {
  try {
    return { ...SLIDESHOW_DEFAULTS, ...(JSON.parse(localStorage.getItem(KEY) ?? "{}") as Partial<SlideshowSettings>) };
  } catch {
    return { ...SLIDESHOW_DEFAULTS };
  }
}

/** Asks how the slideshow should go, then runs it (Pictures spec,
 *  decision 4). load fetches the pictures when it starts (all of a
 *  library's, not only those on screen). */
export function SlideshowLauncher({ what, load, onClose }: { what: string; load: () => Promise<Picture[]>; onClose: () => void }) {
  const [s, setS] = useState<SlideshowSettings>(readSettings);
  const [playlists, setPlaylists] = useState<Playlist[]>([]);
  const [pictures, setPictures] = useState<Picture[] | null>(null);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");
  useEffect(() => {
    api.playlists().then((p) => setPlaylists(p.playlists.filter((x) => x.songs > 0)), () => setPlaylists([]));
  }, []);
  if (pictures) return <Slideshow pictures={pictures} settings={s} onClose={onClose} />;
  const start = async () => {
    setBusy(true);
    try {
      localStorage.setItem(KEY, JSON.stringify(s));
    } catch {
      /* not kept */
    }
    try {
      const ps = await load();
      if (!ps.length) {
        setProblem("No pictures to show.");
        setBusy(false);
        return;
      }
      setPictures(ps);
    } catch (e) {
      setProblem((e as Error).message);
      setBusy(false);
    }
  };
  return (
    <Dialog
      title="Slideshow"
      subtitle={what}
      onClose={onClose}
      footer={
        <>
          <button className="cv-btn" onClick={onClose}>
            Cancel
          </button>
          <button className="cv-btn cv-btn--primary" onClick={start} disabled={busy}>
            {busy ? "Getting the pictures…" : "Start"}
          </button>
        </>
      }
    >
      <div className="cv-settings-group playlist-form">
        <label className="cv-field">
          <span>Each picture for</span>
          <select className="cv-select" value={s.seconds} onChange={(e) => setS({ ...s, seconds: Number(e.target.value) as SlideshowSettings["seconds"] })}>
            {[3, 5, 10, 20].map((n) => (
              <option key={n} value={n}>
                {n} seconds
              </option>
            ))}
          </select>
        </label>
        <label className="remote-choice remote-choice--inline">
          <input type="checkbox" checked={s.shuffle} onChange={(e) => setS({ ...s, shuffle: e.target.checked })} />
          Shuffle
        </label>
        <label className="remote-choice remote-choice--inline">
          <input type="checkbox" checked={s.fade} onChange={(e) => setS({ ...s, fade: e.target.checked })} />
          Fade between pictures
        </label>
        <label className="remote-choice remote-choice--inline">
          <input type="checkbox" checked={s.loop} onChange={(e) => setS({ ...s, loop: e.target.checked })} />
          Start again at the end
        </label>
        <label className="cv-field">
          <span>Music</span>
          <select className="cv-select" value={s.playlistId} onChange={(e) => setS({ ...s, playlistId: Number(e.target.value) })}>
            <option value={0}>None</option>
            {playlists.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name} ({p.songs})
              </option>
            ))}
          </select>
        </label>
        <p className="cv-caption">Space pauses, ← and → move, Escape stops. Videos play through, then it moves on.</p>
        {problem ? <p className="settings-result is-problem">{problem}</p> : null}
      </div>
    </Dialog>
  );
}

/** The slideshow itself, full screen. */
export function Slideshow({ pictures, settings, onClose }: { pictures: Picture[]; settings: SlideshowSettings; onClose: () => void }) {
  const [order] = useState(() => slideOrder(pictures.length, settings.shuffle));
  const [at, setAt] = useState(0);
  const [paused, setPaused] = useState(false);
  const [shown, setShown] = useState(true);
  const audio = useAudio();
  const startedMusic = useRef(false);
  const p = pictures[order[at]];

  const go = useCallback(
    (i: number | null) => {
      if (i === null) return onClose();
      if (!settings.fade) return setAt(i);
      setShown(false);
      window.setTimeout(() => {
        setAt(i);
        setShown(true);
      }, 400);
    },
    [settings.fade, onClose],
  );
  const advance = useCallback(() => go(nextSlide(at, order.length, settings.loop)), [go, at, order.length, settings.loop]);

  // Pictures move on by themselves; videos when they end.
  useEffect(() => {
    if (paused || !p || p.video) return;
    const t = window.setTimeout(advance, settings.seconds * 1000);
    return () => window.clearTimeout(t);
  }, [paused, p, advance, settings.seconds]);

  // The next picture is fetched ahead.
  useEffect(() => {
    const n = pictures[order[(at + 1) % order.length]];
    if (n && !n.video) new Image().src = pictureURL(n, 2048);
  }, [at, order, pictures]);

  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
      else if (e.key === " ") {
        e.preventDefault();
        setPaused((x) => !x);
      } else if (e.key === "ArrowRight") advance();
      else if (e.key === "ArrowLeft") go(at > 0 ? at - 1 : order.length - 1);
    };
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  }, [advance, go, at, order.length, onClose]);

  // Music from a playlist; stopped with the slideshow.
  useEffect(() => {
    if (!settings.playlistId) return;
    let alive = true;
    api.playlist(settings.playlistId).then((v) => {
      if (!alive) return;
      const songs = v.items.map((it) => it.song).filter((x): x is Song => !!x);
      if (songs.length) {
        audio.play(songs.map(songItem), settings.shuffle ? "random" : 0);
        startedMusic.current = true;
      }
    });
    return () => {
      alive = false;
    };
    // Once, when it starts.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  const stopMusic = useRef(() => {});
  stopMusic.current = () => {
    if (startedMusic.current && audio.playing) audio.toggle();
  };
  useEffect(() => () => stopMusic.current(), []);

  // Full screen while it runs, when the browser allows.
  useEffect(() => {
    document.documentElement.requestFullscreen?.().catch(() => {});
    return () => {
      if (document.fullscreenElement) document.exitFullscreen().catch(() => {});
    };
  }, []);

  if (!p) return null;
  return createPortal(
    <div className="slideshow" role="dialog" aria-modal="true" aria-label="Slideshow" onClick={() => setPaused((x) => !x)}>
      <div className={`slideshow__slide${shown ? " is-shown" : ""}${settings.fade ? " has-fade" : ""}`}>
        {p.video ? (
          <video key={p.version_id} src={`/api/versions/${p.version_id}/file`} autoPlay muted={!!settings.playlistId} playsInline onEnded={advance} onError={() => window.setTimeout(advance, 2000)} />
        ) : (
          <img key={p.version_id} src={pictureURL(p, 2048)} alt={p.name} />
        )}
      </div>
      <div className="slideshow__caption">
        <span>{p.place || p.name}</span>
        <span>{takenLabel(p)}</span>
      </div>
      {paused ? <div className="slideshow__paused">Paused · space to go on · Escape to stop</div> : null}
      <button
        type="button"
        className="slideshow__close"
        onClick={(e) => {
          e.stopPropagation();
          onClose();
        }}
        aria-label="Stop the slideshow"
      >
        ×
      </button>
    </div>,
    portalRoot(),
  );
}
