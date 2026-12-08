import { useCallback, useEffect, useState } from "react";
import { api, type Title, type VideoEvent } from "../api";
import { Player } from "../components/Player";
import { PosterCard } from "../components/PosterCard";
import { VideoEditDialog } from "../components/VideoEditDialog";
import { eventDates, eventHref, videoCount } from "../homevideos";
import { linkTo } from "../router";
import { canEditLibrary, useOptionalProfile } from "./AuthGate";

/** An event's tile on the Events tab and the Events row: a still from its
 *  first video, its name, its parent folders, how many videos and when. */
export function EventTile({ libraryId, event: e }: { libraryId: number; event: VideoEvent }) {
  const href = eventHref(libraryId, e.folder);
  const when = eventDates(e);
  return (
    <article className="cv-card event-tile">
      <a className="cv-card__art cv-card__art--still" {...linkTo(href)} aria-label={e.name}>
        {e.poster_url ? (
          <img className="poster poster-card poster-wide" src={e.poster_url} alt="" loading="lazy" decoding="async" />
        ) : (
          <div className="poster poster-card poster-blank poster-wide" aria-hidden="true">
            <span>{e.name}</span>
          </div>
        )}
        <span className="event-tile__count">{videoCount(e.count)}</span>
      </a>
      <h3 className="cv-card__title">
        <a {...linkTo(href)}>{e.name}</a>
      </h3>
      <p className="cv-card__meta">{[when, e.parent].filter(Boolean).join(" · ")}</p>
    </article>
  );
}

/** The first file of a title that's there to play. */
function firstVersion(t: Title): number | undefined {
  for (const e of t.editions) {
    const v = e.versions.find((x) => !x.missing);
    if (v) return v.id;
  }
  return undefined;
}

/** An event's page (Home videos spec, decision 3): its videos oldest first,
 *  Play all one after another, and Select to fix several dates at once. */
export function EventPage({ libraryId, folder }: { libraryId: number; folder: string }) {
  const [videos, setVideos] = useState<Title[] | null>(null);
  const [problem, setProblem] = useState("");
  const [playing, setPlaying] = useState<number | null>(null);
  const [selecting, setSelecting] = useState(false);
  const [picked, setPicked] = useState<Set<number>>(new Set());
  const [editing, setEditing] = useState(false);
  const who = useOptionalProfile();
  const canEdit = canEditLibrary(who, libraryId);
  const name = folder.split("/").pop() || folder;
  const parent = folder.includes("/") ? folder.split("/").slice(0, -1).join(" › ") : "";

  const load = useCallback(() => {
    api.eventVideos(libraryId, folder).then(setVideos, (e: Error) => setProblem(e.message));
  }, [libraryId, folder]);
  useEffect(load, [load]);

  if (problem) {
    return (
      <div className="cv-notice cv-notice--error" role="alert">
        <p>{problem}</p>
        <a className="cv-btn" {...linkTo(`/libraries/${libraryId}?tab=events`)}>
          Back to the events
        </a>
      </div>
    );
  }
  if (!videos) return <p className="cv-sub">Loading…</p>;

  const dates = (() => {
    const at = videos.map((v) => v.home_video?.recorded_at).filter(Boolean).sort() as string[];
    return at.length ? eventDates({ first: at[0], last: at[at.length - 1] }) : "";
  })();
  const playable = videos.filter((v) => firstVersion(v) !== undefined);
  const current = playing !== null ? playable[playing] : null;
  const next = playing !== null ? playable[playing + 1] : undefined;
  const toggle = (id: number) => {
    const s = new Set(picked);
    if (s.has(id)) s.delete(id);
    else s.add(id);
    setPicked(s);
  };

  return (
    <section className="event-page">
      <div className="cv-page-head">
        <div>
          <p className="cv-caption">
            <a {...linkTo(`/libraries/${libraryId}?tab=events`)}>Events</a>
            {parent ? ` · ${parent}` : ""}
          </p>
          <h1 className="cv-page-title">{name}</h1>
          <p className="cv-sub">{[videoCount(videos.length), dates].filter(Boolean).join(" · ")}</p>
        </div>
        <div className="cv-actions">
          {selecting ? (
            <>
              <span className="cv-caption">{picked.size} chosen</span>
              <button className="cv-btn" onClick={() => setPicked(picked.size === videos.length ? new Set() : new Set(videos.map((v) => v.id)))}>
                {picked.size === videos.length ? "Choose none" : "Choose all"}
              </button>
              <button className="cv-btn cv-btn--primary" disabled={!picked.size} onClick={() => setEditing(true)}>
                {videos[0]?.library_kind === "personal" ? "Edit date and place…" : "Edit date…"}
              </button>
              <button
                className="cv-btn"
                onClick={() => {
                  setSelecting(false);
                  setPicked(new Set());
                }}
              >
                Done
              </button>
            </>
          ) : (
            <>
              {canEdit && videos.length ? (
                <button className="cv-btn" onClick={() => setSelecting(true)}>
                  Select
                </button>
              ) : null}
              <button className="cv-btn cv-btn--primary" disabled={!playable.length} onClick={() => setPlaying(0)}>
                Play all
              </button>
            </>
          )}
        </div>
      </div>
      {!videos.length ? <p className="cv-caption">No videos here for you.</p> : null}
      <div className="cv-grid cv-grid--wide">
        {videos.map((v) =>
          selecting ? (
            <div key={v.id} className={`event-pick${picked.has(v.id) ? " is-picked" : ""}`}>
              <label className="event-pick__box">
                <input type="checkbox" checked={picked.has(v.id)} onChange={() => toggle(v.id)} aria-label={`Choose ${v.name}`} />
              </label>
              <div onClickCapture={(e) => {
                e.preventDefault();
                e.stopPropagation();
                toggle(v.id);
              }}>
                <PosterCard title={v} />
              </div>
            </div>
          ) : (
            <PosterCard key={v.id} title={v} onChanged={load} />
          ),
        )}
      </div>
      {editing ? (
        <VideoEditDialog
          titles={videos.filter((v) => picked.has(v.id))}
          onClose={() => setEditing(false)}
          onSaved={() => {
            setPicked(new Set());
            setSelecting(false);
            load();
          }}
        />
      ) : null}
      {current ? (
        <Player
          key={current.id}
          target={{ versionId: firstVersion(current)!, titleId: current.id, heading: `${name} · ${current.name}` }}
          onClose={() => setPlaying(null)}
          upNext={next ? next.name : undefined}
          onEnded={() => setPlaying(next ? playing! + 1 : null)}
        />
      ) : null}
    </section>
  );
}
