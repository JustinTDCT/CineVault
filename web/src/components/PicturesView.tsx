import { useCallback, useEffect, useRef, useState } from "react";
import { api, type Library, type Picture, type PictureSort, type Title } from "../api";
import { formatSize } from "../format";
import { PICTURE_SORTS, groupPictures, mapLink, pictureURL, sizeLabel, takenLabel, takenNote } from "../pictures";
import { isActive, jobFor } from "../jobs";
import { useOptionalProfile } from "../pages/AuthGate";
import { AddToCollectionDialog } from "./CollectionDialogs";
import { Icon } from "./Icon";
import { JobProgress, useJobs } from "./Jobs";

// A Pictures library: every picture, read from its file, sorted and grouped
// by when or where it was taken, its type, folder or name. Pictures with no
// date inside are marked. Clicking one opens it full screen, with what the
// file says about it; collections work as albums.

const PAGE = 200;

export function PicturesView({ library }: { library: Library }) {
  const [sort, setSort] = useState<PictureSort>(() => (sessionStorageGet(`pictures-sort-${library.id}`) as PictureSort) || "taken");
  const [asc, setAsc] = useState(false);
  const [items, setItems] = useState<Picture[]>([]);
  const [total, setTotal] = useState<number | null>(null);
  const [problem, setProblem] = useState("");
  const [open, setOpen] = useState<number | null>(null);
  const loading = useRef(false);
  const gen = useRef(0);

  const load = useCallback(
    async (reset: boolean) => {
      if (loading.current && !reset) return;
      const g = ++gen.current;
      loading.current = true;
      try {
        const page = await api.pictures(library.id, sort, asc, reset ? 0 : items.length, PAGE);
        if (g !== gen.current) return;
        setItems((x) => (reset ? page.items : [...x, ...page.items]));
        setTotal(page.total);
        setProblem("");
      } catch (e) {
        if (g === gen.current) setProblem((e as Error).message);
      } finally {
        if (g === gen.current) loading.current = false;
      }
    },
    [library.id, sort, asc, items.length],
  );
  useEffect(() => {
    void load(true);
    // Only when the sort changes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [library.id, sort, asc]);

  // Scanning, as on other library pages: a library just added scans
  // straight away, pictures appear while it runs (the first page is fetched
  // again every few seconds) and the page loads again when it ends.
  const who = useOptionalProfile();
  const admin = !who || who.profile.is_admin;
  const { jobs, start } = useJobs();
  const job = jobFor(jobs, library.id);
  const busy = !!job && isActive(job);
  const watched = useRef(0);
  const scan = useCallback(async () => {
    try {
      watched.current = (await start(() => api.scan(library.id))).id;
    } catch (e) {
      setProblem((e as Error).message);
    }
  }, [library.id, start]);
  useEffect(() => {
    if (new URLSearchParams(location.search).get("scan") === "1") {
      history.replaceState(null, "", location.pathname);
      void scan();
    }
    // Only when the page opens.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  useEffect(() => {
    if (!job) return;
    if (isActive(job)) {
      watched.current = job.id;
      return;
    }
    if (job.id === watched.current) {
      watched.current = 0;
      void load(true);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [job]);
  const shown = useRef(0);
  shown.current = items.length;
  useEffect(() => {
    if (!busy) return;
    const t = window.setInterval(() => {
      if (shown.current <= PAGE) void load(true);
    }, 4000);
    return () => window.clearInterval(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [busy]);

  // Load more as the end comes into view.
  const end = useRef<HTMLDivElement>(null);
  const more = total !== null && items.length < total;
  useEffect(() => {
    const el = end.current;
    if (!el || !more) return;
    const io = new IntersectionObserver((es) => es.some((e) => e.isIntersecting) && void load(false), { rootMargin: "800px" });
    io.observe(el);
    return () => io.disconnect();
  }, [more, load]);

  const choose = (s: PictureSort) => {
    setSort(s);
    sessionStorageSet(`pictures-sort-${library.id}`, s);
  };
  const dated = sort === "taken" || sort === "type" || sort === "place";
  return (
    <div className="pictures">
      <header className="pictures__head">
        <div>
          <h1 className="cv-page-title">{library.name}</h1>
          <p className="cv-caption">{total === null ? "Loading…" : `${total.toLocaleString()} ${total === 1 ? "picture" : "pictures"}`}</p>
        </div>
        <div className="pictures__tools">
          <label>
            <span className="cv-caption">Sort by</span>
            <select className="cv-select" value={sort} onChange={(e) => choose(e.target.value as PictureSort)}>
              {PICTURE_SORTS.map((s) => (
                <option key={s.id} value={s.id}>
                  {s.label}
                </option>
              ))}
            </select>
          </label>
          {dated ? (
            <button type="button" className="cv-btn cv-btn--small" onClick={() => setAsc((a) => !a)} aria-pressed={asc}>
              {asc ? "Oldest first" : "Newest first"}
            </button>
          ) : null}
          {admin ? (
            <button type="button" className="cv-btn cv-btn--primary" onClick={() => void scan()} disabled={busy}>
              {busy ? "Scanning…" : "Scan library"}
            </button>
          ) : null}
        </div>
      </header>
      {job && busy ? <JobProgress job={job} /> : null}
      {problem ? <p className="settings-notice">{problem}</p> : null}
      {total === 0 ? <p className="cv-caption">No pictures yet. Scan the library to read its folders.</p> : null}
      {groupPictures(items).map((g, gi) => (
        <section key={`${g.group}-${gi}`} className="pictures__group">
          <h2 className="pictures__heading">{g.group}</h2>
          <div className="pictures__grid">
            {g.items.map((p) => (
              <button
                key={p.version_id}
                type="button"
                className="pictures__tile"
                title={`${p.name} · ${takenLabel(p)}`}
                onClick={() => setOpen(items.indexOf(p))}
              >
                <img src={pictureURL(p, 400)} alt={p.name} loading="lazy" decoding="async" />
                {p.taken_from_file ? (
                  <span className="pictures__flag" title={takenNote(p)}>
                    No date
                  </span>
                ) : null}
              </button>
            ))}
          </div>
        </section>
      ))}
      <div ref={end} />
      {open !== null && items[open] ? (
        <PictureViewer
          items={items}
          index={open}
          onIndex={(i) => {
            setOpen(i);
            if (i >= items.length - 5 && more) void load(false);
          }}
          onClose={() => setOpen(null)}
        />
      ) : null}
    </div>
  );
}

/** One picture full screen, with ← and → for the others and what its file says. */
function PictureViewer({ items, index, onIndex, onClose }: { items: Picture[]; index: number; onIndex: (i: number) => void; onClose: () => void }) {
  const p = items[index];
  const [info, setInfo] = useState(true);
  const [album, setAlbum] = useState(false);
  const [broken, setBroken] = useState(false);
  useEffect(() => setBroken(false), [p.version_id]);
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if (album) return;
      if (e.key === "Escape") onClose();
      else if (e.key === "ArrowRight" && index < items.length - 1) onIndex(index + 1);
      else if (e.key === "ArrowLeft" && index > 0) onIndex(index - 1);
      else if (e.key === "i") setInfo((x) => !x);
    };
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  }, [index, items.length, onClose, onIndex, album]);
  // Fetch the next one ahead.
  useEffect(() => {
    if (items[index + 1]) new Image().src = pictureURL(items[index + 1], 2048);
  }, [index, items]);
  const map = mapLink(p);
  return (
    <div className="picture-viewer" role="dialog" aria-modal="true" aria-label={p.name}>
      <div className="picture-viewer__stage" onClick={onClose}>
        {broken ? (
          <p className="picture-viewer__broken">
            This picture can't be shown here: this server's ffmpeg can't read {p.format} files. The file itself is untouched.
          </p>
        ) : (
          <img key={p.version_id} src={pictureURL(p, 2048)} alt={p.name} onClick={(e) => e.stopPropagation()} onError={() => setBroken(true)} />
        )}
      </div>
      <div className="picture-viewer__bar">
        <button type="button" className="cv-btn cv-btn--small" onClick={onClose} aria-label="Close">
          <Icon name="close" /> Close
        </button>
        <span className="cv-caption">
          {index + 1} of {items.length}
        </span>
        <button type="button" className="cv-btn cv-btn--small" disabled={index === 0} onClick={() => onIndex(index - 1)} aria-label="Previous">
          ←
        </button>
        <button type="button" className="cv-btn cv-btn--small" disabled={index >= items.length - 1} onClick={() => onIndex(index + 1)} aria-label="Next">
          →
        </button>
        <button type="button" className="cv-btn cv-btn--small" onClick={() => setInfo((x) => !x)} aria-pressed={info}>
          Details
        </button>
        <button type="button" className="cv-btn cv-btn--small" onClick={() => setAlbum(true)}>
          Add to collection…
        </button>
        <a className="cv-btn cv-btn--small" href={pictureURL(p)} target="_blank" rel="noreferrer">
          Full size
        </a>
      </div>
      {info ? (
        <aside className="picture-viewer__info">
          <h2>{p.name}</h2>
          <dl>
            <dt>Taken</dt>
            <dd>
              {takenLabel(p)}
              {p.taken_from_file ? <span className="picture-viewer__warn">{takenNote(p)}</span> : null}
            </dd>
            {p.place || map ? (
              <>
                <dt>Where</dt>
                <dd>
                  {p.place || "Away from any town"}
                  {map ? (
                    <>
                      {" "}
                      ·{" "}
                      <a href={map} target="_blank" rel="noreferrer">
                        Map
                      </a>
                    </>
                  ) : null}
                </dd>
              </>
            ) : null}
            {p.camera ? (
              <>
                <dt>Camera</dt>
                <dd>{p.camera}</dd>
              </>
            ) : null}
            <dt>File</dt>
            <dd>{[p.format, sizeLabel(p), formatSize(p.size_bytes)].filter(Boolean).join(" · ")}</dd>
            <dt>Folder</dt>
            <dd>{p.folder || "Top folder"}</dd>
          </dl>
        </aside>
      ) : null}
      {album ? <AddToCollectionDialog title={{ id: p.title_id, name: p.name } as Title} onClose={() => setAlbum(false)} /> : null}
    </div>
  );
}

function sessionStorageGet(k: string): string {
  try {
    return sessionStorage.getItem(k) ?? "";
  } catch {
    return "";
  }
}

function sessionStorageSet(k: string, v: string) {
  try {
    sessionStorage.setItem(k, v);
  } catch {
    /* not kept */
  }
}
