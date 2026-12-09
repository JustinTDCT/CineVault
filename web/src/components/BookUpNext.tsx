import { useEffect, useState } from "react";
import { api, type Title } from "../api";
import { bookNumber, nextInSeries } from "../books";
import { coverUrl, trackFile } from "../format";
import { linkTo } from "../router";
import type { QueueItem } from "./AudioPlayer";

/** An audiobook's files as queue items, from the start. */
export async function bookQueue(title: Title): Promise<QueueItem[]> {
  const eds = await api.tracks(title.id);
  const parts = eds[0]?.tracks.filter((t) => trackFile(t)) ?? [];
  return parts.map((t) => {
    const f = trackFile(t)!;
    return {
      versionId: f.id,
      title: title.name,
      artist: title.artist ?? "",
      album: parts.length > 1 ? t.name : "",
      coverUrl: title.poster_url ?? coverUrl(title),
      href: `/libraries/${title.library_id}/titles/${title.id}`,
      book: { titleId: title.id, chapters: f.chapters ?? [], startAt: 0 },
    };
  });
}

/** How long the up-next offer waits before starting the next book. */
export const UP_NEXT_SECONDS = 10;

/** When an audiobook ends, the next book in its series (Book series spec,
 *  decision 4): it starts by itself after a 10-second countdown on the Play
 *  button, unless Not now, Open or × stops it. */
export function BookUpNext({ finishedId, onPlay, onClose }: { finishedId: number; onPlay: (items: QueueItem[]) => void; onClose: () => void }) {
  const [next, setNext] = useState<{ book: Title; series: string } | null>(null);
  // Seconds until the next book starts by itself (owner, 9 Dec); null: stopped.
  const [secs, setSecs] = useState<number | null>(UP_NEXT_SECONDS);
  const [starting, setStarting] = useState(false);
  const start = () => {
    if (!next || starting) return;
    setStarting(true);
    setSecs(null);
    bookQueue(next.book).then(
      (items) => (items.length ? onPlay(items) : setStarting(false)),
      () => setStarting(false),
    );
  };
  useEffect(() => {
    if (!next || secs === null) return;
    if (secs <= 0) {
      start();
      return;
    }
    const t = window.setTimeout(() => setSecs((s) => (s === null ? null : s - 1)), 1000);
    return () => window.clearTimeout(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [next, secs]);
  useEffect(() => {
    let live = true;
    (async () => {
      const done = await api.title(finishedId);
      if (!done.series || !done.series_index) return;
      const page = await api.seriesBooks(done.library_id, done.series);
      const n = nextInSeries(page.books, done);
      if (live && n) setNext({ book: n as Title, series: page.name });
    })().catch(() => {});
    return () => {
      live = false;
    };
  }, [finishedId]);
  if (!next) return null;
  const b = next.book;
  return (
    <div className="np-upnext" role="status">
      <span className="np-upnext__text">
        Up next in {next.series}: <strong>{[bookNumber(b.series_index), b.name].filter(Boolean).join(" · ")}</strong>
      </span>
      <button className="cv-btn cv-btn--primary np-upnext__play" onClick={start} disabled={starting} aria-label={secs !== null ? `Play now (starts in ${secs} seconds)` : "Play"}>
        {secs !== null ? (
          <>
            <span className="np-upnext__ring" style={{ ["--left" as string]: `${(secs / UP_NEXT_SECONDS) * 100}%` }} aria-hidden="true" />
            Play in {secs}
          </>
        ) : (
          "Play"
        )}
      </button>
      {secs !== null ? (
        <button className="cv-btn" onClick={() => setSecs(null)}>
          Not now
        </button>
      ) : null}
      <a className="cv-btn" {...linkTo(`/libraries/${b.library_id}/titles/${b.id}`)} onClick={onClose}>
        Open
      </a>
      <button className="cv-icon-btn" aria-label="Close" onClick={onClose}>
        ×
      </button>
    </div>
  );
}
