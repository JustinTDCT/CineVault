import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import type Hls from "hls.js";
import { api, type PlayResponse, type TitleCredits } from "../api";
import { MusicVideoCredits, creditsPlacement, creditsShowing } from "./MusicVideoCredits";
import { detectCaps } from "../caps";
import { useOptionalProfile } from "../pages/AuthGate";
import { matchLabel, resultFacts, type ScoredSubtitle, type SubtitleLanguage } from "../subtitleDownloads";
import { SPEEDS, readSpeed, speedKey, speedLabel, stepSpeed, storeSpeed } from "../watching";
import {
  BACKGROUND_LABEL,
  COLOUR_LABEL,
  DEFAULT_STYLE,
  PREF_KEY,
  SIZE_LABEL,
  STYLE_KEY,
  cueCSS,
  offsetLabel,
  pickInitial,
  prefFor,
  readStored,
  store,
  type SubtitlePref,
  type SubtitleStyle,
  type SubtitleTrack,
} from "../subtitles";

export interface PlayTarget {
  versionId: number;
  heading: string; // e.g. "Alien · Director's Cut"
  /** The title the file belongs to; when set, the position is saved for "Continue". */
  titleId?: number;
  /** Where to start, in seconds (resume). */
  startAt?: number;
  /** A music video's credits, shown MTV-style in the corner as it plays. */
  credits?: TitleCredits;
  /** Also show the credits for 10 seconds from startAt (tuning in to a
   *  channel part way through a music video). */
  creditsOnJoin?: boolean;
  /** A song (on a channel): played from the file as it is, with its cover. */
  audioOnly?: boolean;
  poster?: string;
}

/** How often the position is saved while playing. */
const SAVE_EVERY_MS = 10_000;

/** Full-window player. Plays the file directly when the browser supports it,
 *  otherwise streams it converted (HLS) by the server. */
export function Player({
  target,
  onClose,
  upNext,
  onEnded,
  onTick,
  actions,
  overlay,
}: {
  target: PlayTarget;
  onClose: () => void;
  /** Label of what plays next (an episode), shown with a button to skip to it. */
  upNext?: string;
  /** Called when the video finishes, e.g. to play the next episode. */
  onEnded?: () => void;
  /** Called every 30 seconds while playing, with where it's got to (channels). */
  onTick?: (seconds: number) => void;
  /** More buttons for the bar (a channel's). */
  actions?: ReactNode;
  /** Shown over the picture (a song's details on a channel). */
  overlay?: ReactNode;
}) {
  const videoRef = useRef<HTMLVideoElement>(null);
  const [info, setInfo] = useState<PlayResponse | null>(null);
  const [error, setError] = useState("");
  const lastSave = useRef(0);
  const lastTick = useRef(Date.now());
  const frame = useRef<HTMLDivElement>(null);
  const [showCredits, setShowCredits] = useState(false);
  const [creditsPlace, setCreditsPlace] = useState<ReturnType<typeof creditsPlacement>>();

  // Subtitles: text tracks are shown by the browser from WebVTT; a picture
  // track restarts playback converted, with the track drawn in.
  const [tracks, setTracks] = useState<SubtitleTrack[]>([]);
  const [chosen, setChosen] = useState("");
  const [burn, setBurn] = useState("");
  const [subsOpen, setSubsOpen] = useState(false);
  const [subStatus, setSubStatus] = useState("");
  const [offset, setOffset] = useState(0);
  const [cueStyle, setCueStyle] = useState<SubtitleStyle>(() => readStored(STYLE_KEY, DEFAULT_STYLE));
  const resumeAt = useRef<number | undefined>(target.startAt);
  // Every text track is a <track> (only the chosen one loads), so the
  // browser's own ⋮ → Captions menu lists them too, in full screen as well.
  const trackEls = useRef(new Map<string, HTMLTrackElement>());
  const chosenRef = useRef("");
  const originals = useRef(new WeakMap<TextTrackCue, [number, number]>());
  const chosenTrack = tracks.find((t) => t.id === chosen);

  // Speed: the person's own, remembered in this browser between films and
  // shows. The browser's own menu (Chrome's ⋮ → Playback speed) changes it too.
  const who = useOptionalProfile();
  const speedStore = speedKey(who?.profile.id);
  const [speed, setSpeedState] = useState(() => readSpeed(speedStore));
  const setSpeed = useCallback(
    (s: number) => {
      setSpeedState(s);
      storeSpeed(speedStore, s);
    },
    [speedStore],
  );
  useEffect(() => {
    const v = videoRef.current;
    if (!v) return;
    const apply = () => {
      v.defaultPlaybackRate = speed;
      if (v.playbackRate !== speed) v.playbackRate = speed;
    };
    apply();
    // A new source (a converted stream, burned-in subtitles) starts at the default.
    v.addEventListener("loadedmetadata", apply);
    const onRate = () => {
      if (v.playbackRate !== speed && (SPEEDS as readonly number[]).includes(v.playbackRate)) setSpeed(v.playbackRate);
    };
    v.addEventListener("ratechange", onRate);
    return () => {
      v.removeEventListener("loadedmetadata", apply);
      v.removeEventListener("ratechange", onRate);
    };
  }, [speed, setSpeed]);
  // > and < step the speed, as on YouTube.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.ctrlKey || e.metaKey || e.altKey) return;
      const el = e.target as HTMLElement | null;
      if (el && (el.tagName === "INPUT" || el.tagName === "SELECT" || el.tagName === "TEXTAREA")) return;
      if (e.key === ">" || e.key === "<") {
        e.preventDefault();
        setSpeed(stepSpeed(speed, e.key === ">" ? 1 : -1));
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [speed, setSpeed]);

  const choose = useCallback(
    (t: SubtitleTrack | undefined, remember = true) => {
      if (remember) store(PREF_KEY, prefFor(t));
      setChosen(t?.id ?? "");
      const nextBurn = t && !t.text ? t.id : "";
      setBurn((cur) => {
        if (cur !== nextBurn) resumeAt.current = videoRef.current?.currentTime || resumeAt.current;
        return nextBurn;
      });
    },
    [],
  );

  // After Find subtitles… or Remove: list the tracks again, choosing pick.
  const reloadTracks = useCallback(
    async (pickDownload?: number) => {
      const ts = await api.subtitles(target.versionId);
      setTracks(ts);
      if (pickDownload !== undefined) choose(ts.find((t) => t.download_id === pickDownload));
      else if (chosenRef.current && !ts.some((t) => t.id === chosenRef.current)) choose(undefined, false);
    },
    [target.versionId, choose],
  );
  useEffect(() => {
    let live = true;
    setTracks([]);
    api.subtitles(target.versionId).then(
      (ts) => {
        if (!live) return;
        setTracks(ts);
        const pref = readStored<SubtitlePref | null>(PREF_KEY, null);
        const first = pickInitial(ts, pref);
        if (first) choose(first, false);
      },
      () => {},
    );
    return () => {
      live = false;
    };
  }, [target.versionId, choose]);

  // Show the chosen text track, timed by the offset.
  const shift = useCallback((tt: TextTrack | null, by: number) => {
    if (!tt?.cues) return;
    for (const cue of Array.from(tt.cues)) {
      let o = originals.current.get(cue);
      if (!o) {
        o = [cue.startTime, cue.endTime];
        originals.current.set(cue, o);
      }
      cue.startTime = Math.max(0, o[0] + by);
      cue.endTime = Math.max(0, o[1] + by);
    }
  }, []);
  chosenRef.current = chosen;
  useEffect(() => {
    for (const [id, t] of trackEls.current) t.track.mode = id === chosen ? "showing" : "disabled";
    const el = trackEls.current.get(chosen);
    if (!el || !chosenTrack?.text) {
      setSubStatus("");
      return;
    }
    setSubStatus(el.readyState === 2 ? "" : "Loading subtitles…");
    const onLoad = () => {
      setSubStatus("");
      shift(el.track, offsetRef.current);
    };
    const onError = () => setSubStatus("Couldn't load these subtitles.");
    el.addEventListener("load", onLoad);
    el.addEventListener("error", onError);
    return () => {
      el.removeEventListener("load", onLoad);
      el.removeEventListener("error", onError);
    };
  }, [chosenTrack, shift]);
  const offsetRef = useRef(0);
  offsetRef.current = offset;
  useEffect(() => shift(trackEls.current.get(chosen)?.track ?? null, offset), [offset, shift, chosen]);
  // A choice made in the browser's own menu becomes ours.
  useEffect(() => {
    const list = videoRef.current?.textTracks;
    if (!list) return;
    const onChange = () => {
      let showing = "";
      for (const [id, t] of trackEls.current) if (t.track.mode === "showing") showing = id;
      const cur = chosenRef.current;
      const curIsText = !cur || tracks.find((t) => t.id === cur)?.text;
      if (showing !== cur && (showing || curIsText)) choose(tracks.find((t) => t.id === showing));
    };
    list.addEventListener("change", onChange);
    return () => list.removeEventListener("change", onChange);
  }, [tracks, choose]);

  // Keep the credits in the picture's corner as the player resizes, goes
  // full screen or learns the video's size.
  useEffect(() => {
    const v = videoRef.current;
    if (!target.credits || !v) return;
    const place = () => {
      const p = creditsPlacement(v.clientWidth, v.clientHeight, v.videoWidth, v.videoHeight);
      const fr = frame.current;
      if (fr) {
        // The offsets are from the video element; add any gap between it and the frame.
        const fb = fr.getBoundingClientRect();
        const vb = v.getBoundingClientRect();
        p.right += Math.round(fb.right - vb.right);
        p.bottom += Math.round(fb.bottom - vb.bottom);
      }
      setCreditsPlace(p);
    };
    place();
    v.addEventListener("loadedmetadata", place);
    v.addEventListener("resize", place); // the video's own size changed (adaptive streams)
    const ro = typeof ResizeObserver !== "undefined" ? new ResizeObserver(place) : null;
    ro?.observe(v);
    document.addEventListener("fullscreenchange", place);
    return () => {
      v.removeEventListener("loadedmetadata", place);
      v.removeEventListener("resize", place);
      ro?.disconnect();
      document.removeEventListener("fullscreenchange", place);
    };
  }, [target.credits]);

  // The credits sit over the video, so going full screen takes the whole
  // player, not the <video> alone (which nothing can draw over).
  useEffect(() => {
    if (!target.credits) return;
    const onFull = () => {
      const v = videoRef.current;
      if (v && document.fullscreenElement === v && frame.current?.requestFullscreen) {
        document.exitFullscreen().then(() => frame.current?.requestFullscreen()).catch(() => {});
      }
    };
    document.addEventListener("fullscreenchange", onFull);
    return () => document.removeEventListener("fullscreenchange", onFull);
  }, [target.credits]);

  // Save the position now; at the end, save the full length so it counts as finished.
  const save = useCallback(
    (ended = false) => {
      const v = videoRef.current;
      if (!target.titleId || !v || !(v.currentTime > 0)) return;
      lastSave.current = Date.now();
      api.saveProgress(target.titleId, target.versionId, ended && isFinite(v.duration) ? v.duration : v.currentTime);
    },
    [target.titleId, target.versionId],
  );

  useEffect(() => {
    let hls: Hls | null = null;
    let sessionId: string | undefined;
    let cancelled = false;

    (async () => {
      try {
        if (target.audioOnly) {
          // A song: the browser plays the file itself.
          const video = videoRef.current!;
          setInfo({ mode: "direct", url: "", reasons: [] } as unknown as PlayResponse);
          if (resumeAt.current && resumeAt.current > 0) {
            const start = resumeAt.current;
            video.addEventListener("loadedmetadata", () => (video.currentTime = start), { once: true });
          }
          video.src = `/api/versions/${target.versionId}/file`;
          video.play().catch(() => {});
          return;
        }
        const res = await api.play(target.versionId, detectCaps(), burn);
        sessionId = res.session_id;
        if (cancelled) {
          if (sessionId) api.stopPlayback(sessionId);
          return;
        }
        setInfo(res);
        const video = videoRef.current!;
        if (resumeAt.current && resumeAt.current > 0) {
          const start = resumeAt.current;
          video.addEventListener("loadedmetadata", () => (video.currentTime = start), { once: true });
        }
        if (res.mode === "direct") {
          video.src = res.url;
        } else {
          const { default: HlsJs } = await import("hls.js");
          if (HlsJs.isSupported()) {
            hls = new HlsJs({ fragLoadingTimeOut: 90_000, manifestLoadingTimeOut: 20_000, maxBufferLength: 60 });
            hls.on(HlsJs.Events.ERROR, (_e, data) => {
              if (data.fatal) setError(`Playback stopped: ${data.details}. Close the player and try again.`);
            });
            hls.loadSource(res.url);
            hls.attachMedia(video);
          } else if (video.canPlayType("application/vnd.apple.mpegurl")) {
            video.src = res.url; // Safari plays HLS itself
          } else {
            setError("This browser can't play streamed video.");
            return;
          }
        }
        video.play().catch(() => {
          /* autoplay may be blocked; the controls are there */
        });
      } catch (e) {
        if (!cancelled) setError((e as Error).message);
      }
    })();

    const onUnload = () => {
      save();
      if (sessionId) api.stopPlayback(sessionId);
    };
    window.addEventListener("pagehide", onUnload);
    return () => {
      cancelled = true;
      save();
      window.removeEventListener("pagehide", onUnload);
      hls?.destroy();
      if (sessionId) api.stopPlayback(sessionId);
    };
  }, [target.versionId, burn]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

  const status = !info
    ? "Starting…"
    : info.mode === "direct"
      ? "Playing the original file"
      : `Converting on ${info.device ?? "the server"} for this browser${burn ? ", with the subtitles drawn in" : ""}`;

  return (
    <div className="player" role="dialog" aria-modal="true" aria-label={`Playing ${target.heading}`}>
      <div className="player-bar">
        <div className="player-meta">
          <p className="player-title">{target.heading}</p>
          <p className="player-status" title={info?.reasons.join("; ")}>
            {error || status}
            {!error && subStatus ? ` · ${subStatus}` : ""}
          </p>
        </div>
        <div className="player-actions">
          <label className="player-speed" title="Playback speed (or press < and >)">
            <span>Speed</span>
            <select className="cv-select" value={speed} onChange={(e) => setSpeed(Number(e.target.value))} aria-label="Playback speed">
              {SPEEDS.map((x) => (
                <option key={x} value={x}>
                  {speedLabel(x)}
                </option>
              ))}
            </select>
          </label>
          {tracks.length ? (
            <button className="cv-btn" onClick={() => setSubsOpen((o) => !o)} aria-expanded={subsOpen} title="Subtitles">
              Subtitles: {chosenTrack ? chosenTrack.label : "Off"}
            </button>
          ) : null}
          {actions}
          {upNext && onEnded ? (
            <button className="cv-btn" onClick={onEnded} title={`Play ${upNext}`}>
              Next: {upNext}
            </button>
          ) : null}
          <button className="cv-btn" onClick={onClose} autoFocus>
            Close
          </button>
        </div>
      </div>
      {subsOpen ? (
        <SubtitlePanel
          tracks={tracks}
          chosen={chosenTrack}
          onChoose={(t) => choose(t)}
          offset={offset}
          onOffset={setOffset}
          cueStyle={cueStyle}
          onStyle={(s) => {
            setCueStyle(s);
            store(STYLE_KEY, s);
          }}
          status={subStatus}
          onClose={() => setSubsOpen(false)}
          versionId={target.versionId}
          onTracksChanged={reloadTracks}
        />
      ) : null}
      <style>{cueCSS(cueStyle)}</style>
      <div className="player-frame" ref={frame}>
      <video
        ref={videoRef}
        className="player-video"
        controls
        playsInline
        poster={target.poster}
        onTimeUpdate={(e) => {
          if (Date.now() - lastSave.current > SAVE_EVERY_MS) save();
          if (onTick && Date.now() - lastTick.current > 30_000) {
            lastTick.current = Date.now();
            onTick(e.currentTarget.currentTime);
          }
          if (target.credits) {
            const t = e.currentTarget.currentTime;
            const joined = target.creditsOnJoin && target.startAt !== undefined && t >= target.startAt && t < target.startAt + 10;
            setShowCredits(joined || creditsShowing(t, e.currentTarget.duration));
          }
        }}
        onPause={() => save()}
        onEnded={() => {
          save(true);
          onEnded?.();
        }}
      >
        {tracks
          .filter((t) => t.text)
          .map((t) => (
            <track
              key={t.id}
              ref={(el) => {
                if (el) trackEls.current.set(t.id, el);
                else trackEls.current.delete(t.id);
              }}
              kind="subtitles"
              src={api.subtitleURL(target.versionId, t.id)}
              srcLang={t.language?.slice(0, 2) || undefined}
              label={t.external ? `${t.label} (file)` : t.label}
            />
          ))}
      </video>
      {target.credits ? <MusicVideoCredits credits={target.credits} visible={showCredits} place={creditsPlace} /> : null}
      {overlay}
      </div>
    </div>
  );
}

/** The Subtitles panel: the tracks, their timing and how they look. */
function SubtitlePanel({
  tracks,
  chosen,
  onChoose,
  offset,
  onOffset,
  cueStyle,
  onStyle,
  status,
  onClose,
  versionId,
  onTracksChanged,
}: {
  versionId: number;
  onTracksChanged: (pickDownload?: number) => Promise<void>;
  tracks: SubtitleTrack[];
  chosen?: SubtitleTrack;
  onChoose: (t: SubtitleTrack | undefined) => void;
  offset: number;
  onOffset: (s: number) => void;
  cueStyle: SubtitleStyle;
  onStyle: (s: SubtitleStyle) => void;
  status: string;
  onClose: () => void;
}) {
  const who = useOptionalProfile();
  const admin = !who || who.profile.is_admin;
  const [findProblem, setFindProblem] = useState("");
  const pick = <K extends keyof SubtitleStyle>(k: K, labels: Record<SubtitleStyle[K], string>) => (
    <label className="subs-panel__field">
      <span>{k === "size" ? "Size" : k === "colour" ? "Colour" : "Background"}</span>
      <select className="cv-select" value={cueStyle[k]} onChange={(e) => onStyle({ ...cueStyle, [k]: e.target.value })}>
        {(Object.keys(labels) as SubtitleStyle[K][]).map((v) => (
          <option key={v} value={v}>
            {labels[v]}
          </option>
        ))}
      </select>
    </label>
  );
  return (
    <div className="subs-panel" role="dialog" aria-label="Subtitles">
      <div className="subs-panel__head">
        <strong>Subtitles</strong>
        <button type="button" className="cv-btn cv-btn--small" onClick={onClose}>
          Done
        </button>
      </div>
      <div className="subs-panel__tracks" role="radiogroup" aria-label="Subtitle track">
        <label className={`subs-panel__track${!chosen ? " is-on" : ""}`}>
          <input type="radio" name="subtitle" checked={!chosen} onChange={() => onChoose(undefined)} />
          Off
        </label>
        {tracks.map((t) => (
          <label key={t.id} className={`subs-panel__track${chosen?.id === t.id ? " is-on" : ""}`}>
            <input type="radio" name="subtitle" checked={chosen?.id === t.id} onChange={() => onChoose(t)} />
            <span>
              {t.label}
              {!t.text ? <small> · drawn into the picture (converts the video)</small> : null}
              {t.downloaded ? <small> · downloaded</small> : t.external ? <small> · from a file beside the video</small> : null}
            </span>
            {t.download_id && admin ? (
              <button
                type="button"
                className="cv-btn cv-btn--small subs-panel__remove"
                onClick={async (e) => {
                  e.preventDefault();
                  try {
                    await api.removeSubtitle(versionId, t.download_id!);
                    await onTracksChanged();
                  } catch (err) {
                    setFindProblem((err as Error).message);
                  }
                }}
              >
                Remove
              </button>
            ) : null}
          </label>
        ))}
      </div>
      {status ? <p className="cv-caption">{status}</p> : null}
      {chosen?.text ? (
        <>
          <div className="subs-panel__row">
            <span>Timing</span>
            <button type="button" className="cv-btn cv-btn--small" onClick={() => onOffset(Math.round((offset - 0.5) * 10) / 10)} title="Show them earlier">
              −0.5 s
            </button>
            <span className="subs-panel__offset">{offsetLabel(offset)}</span>
            <button type="button" className="cv-btn cv-btn--small" onClick={() => onOffset(Math.round((offset + 0.5) * 10) / 10)} title="Show them later">
              +0.5 s
            </button>
            {offset ? (
              <button type="button" className="cv-btn cv-btn--small" onClick={() => onOffset(0)}>
                Reset
              </button>
            ) : null}
          </div>
          <div className="subs-panel__row">
            {pick("size", SIZE_LABEL)}
            {pick("colour", COLOUR_LABEL)}
            {pick("background", BACKGROUND_LABEL)}
          </div>
        </>
      ) : chosen ? (
        <p className="cv-caption">Subtitles drawn into the picture keep their own timing and look.</p>
      ) : null}
      {admin ? (
        <FindSubtitles
          versionId={versionId}
          onDownloaded={(id) => onTracksChanged(id)}
          problem={findProblem}
          setProblem={setFindProblem}
        />
      ) : null}
    </div>
  );
}

/** Find subtitles…: search the CineVault Cache for this file and download one. */
function FindSubtitles({
  versionId,
  onDownloaded,
  problem,
  setProblem,
}: {
  versionId: number;
  onDownloaded: (downloadId: number) => Promise<void>;
  problem: string;
  setProblem: (s: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const [langs, setLangs] = useState<SubtitleLanguage[]>([]);
  const [lang, setLang] = useState("");
  const [results, setResults] = useState<ScoredSubtitle[] | null>(null);
  const [busy, setBusy] = useState("");
  useEffect(() => {
    if (!open || langs.length) return;
    api.subtitleSettings().then(
      (v) => {
        setLangs(v.languages);
        if (!v.subscribed) setProblem("Subtitle downloads come with a CineVault Cache subscription.");
      },
      () => {},
    );
  }, [open, langs.length, setProblem]);
  async function search() {
    setBusy("search");
    setProblem("");
    setResults(null);
    try {
      setResults((await api.findSubtitles(versionId, lang ? [lang] : [])).results);
    } catch (e) {
      setProblem((e as Error).message);
    } finally {
      setBusy("");
    }
  }
  if (!open) {
    return (
      <div className="subs-panel__row">
        <button type="button" className="cv-btn" onClick={() => setOpen(true)}>
          Find subtitles…
        </button>
        {problem ? <span className="cv-caption">{problem}</span> : null}
      </div>
    );
  }
  return (
    <div className="subs-find">
      <div className="subs-panel__row">
        <select className="cv-select" value={lang} onChange={(e) => setLang(e.target.value)} aria-label="Language">
          <option value="">The languages this library wants</option>
          {langs.map((l) => (
            <option key={l.code} value={l.code}>
              {l.name}
            </option>
          ))}
        </select>
        <button type="button" className="cv-btn cv-btn--primary" onClick={search} disabled={busy !== ""}>
          {busy === "search" ? "Searching…" : "Search"}
        </button>
      </div>
      {problem ? <p className="cv-caption subs-find__problem">{problem}</p> : null}
      {results && !results.length ? <p className="cv-caption">Nothing found.</p> : null}
      {results?.length ? (
        <ul className="subs-find__results">
          {results.map((r) => (
            <li key={r.id} className="subs-find__result">
              <div className="subs-find__text">
                <strong>
                  {matchLabel(r)} · {langs.find((l) => l.code === r.language)?.name ?? r.language}
                </strong>
                <span className="subs-find__release" title={r.release}>
                  {r.release || "No release name"}
                </span>
                <small title={r.reasons.join(" · ")}>{[r.reasons.join(" · "), resultFacts(r)].filter(Boolean).join(" — ")}</small>
              </div>
              <button
                type="button"
                className="cv-btn cv-btn--small"
                disabled={busy !== ""}
                onClick={async () => {
                  setBusy(r.id);
                  setProblem("");
                  try {
                    const d = await api.downloadSubtitle(versionId, r);
                    await onDownloaded(d.id);
                    setResults(null);
                    setOpen(false);
                  } catch (e) {
                    setProblem((e as Error).message);
                  } finally {
                    setBusy("");
                  }
                }}
              >
                {busy === r.id ? "Downloading…" : "Download"}
              </button>
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  );
}
