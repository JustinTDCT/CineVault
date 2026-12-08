import { Suspense, lazy, useCallback, useEffect, useRef, useState } from "react";
import { api, type Library, type MapSettings, type Picture, type PicturePoint, type PictureSort, type Title } from "../api";
import { formatSize } from "../format";
import { PICTURE_SORTS, alsoLabel, clipLength, groupPictures, mapLink, pictureURL, sizeLabel, takenLabel, takenNote } from "../pictures";
import { isActive, jobFor } from "../jobs";
import { canEditLibrary, useOptionalProfile } from "../pages/AuthGate";
import { PictureEditDialog } from "./PictureEditDialog";
import { SlideshowLauncher } from "./Slideshow";
import { Player } from "./Player";
import { toast } from "./Toast";
import { RecommendedView } from "./RecommendedView";

// The map (Leaflet) loads only when it's opened.
const PictureMap = lazy(() => import("./PictureMap").then((m) => ({ default: m.PictureMap })));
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
  // The open picture, by title, so it stays open when an edit re-sorts the list.
  const [open, setOpen] = useState<number | null>(null);
  const lastOpen = useRef<Picture | null>(null);
  // Phase 2: selecting several, editing, slideshows, the map.
  const [selecting, setSelecting] = useState(false);
  const [picked, setPicked] = useState<Set<number>>(new Set());
  const [editing, setEditing] = useState<Picture[] | null>(null);
  const [show, setShow] = useState<{
    what: string;
    load: () => Promise<Picture[]>;
  } | null>(null);
  // Recommended | Pictures | Map, remembered per library like other libraries' tabs.
  const [view, setViewState] = useState<"recommended" | "grid" | "map">(() => {
    try {
      const t = localStorage.getItem(`cv.libtab.${library.id}`);
      return t === "grid" || t === "map" ? t : t === "library" ? "grid" : "recommended";
    } catch {
      return "recommended";
    }
  });
  const setView = (v: "recommended" | "grid" | "map") => {
    setViewState(v);
    try {
      localStorage.setItem(`cv.libtab.${library.id}`, v);
    } catch {
      // not remembered
    }
  };
  // A picture opened from a Recommended row, with its row as the list.
  const [fromRow, setFromRow] = useState<{
    items: Picture[];
    index: number;
  } | null>(null);
  const [maps, setMaps] = useState<MapSettings>({ tiles: "off" });
  const [single, setSingle] = useState<Picture | null>(null);
  useEffect(() => {
    api.maps().then(setMaps, () => setMaps({ tiles: "off" }));
  }, []);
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
  const canEdit = canEditLibrary(who, library.id);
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
  // Every picture, for a slideshow of the whole library.
  const everything = useCallback(async () => {
    const all: Picture[] = [];
    for (let offset = 0; offset < 20000; offset += 500) {
      const page = await api.pictures(library.id, sort, asc, offset, 500);
      all.push(...page.items);
      if (all.length >= page.total || !page.items.length) break;
    }
    return all;
  }, [library.id, sort, asc]);
  const reload = () => void load(true);
  const pickedPictures = items.filter((p) => picked.has(p.title_id));
  const toggle = (p: Picture) =>
    setPicked((old) => {
      const n = new Set(old);
      if (n.has(p.title_id)) n.delete(p.title_id);
      else n.add(p.title_id);
      return n;
    });
  // A picture from the map, opened on its own.
  const fromPoint = (pt: PicturePoint): Picture =>
    items.find((x) => x.version_id === pt.version_id) ?? {
      title_id: pt.title_id,
      version_id: pt.version_id,
      name: pt.name,
      folder: "",
      format: "",
      size_bytes: 0,
      taken_at: pt.taken_at,
      group: "",
      video: pt.video,
      rotate: pt.rotate,
      latitude: pt.lat,
      longitude: pt.lon,
    };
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
          <div className="library-tabs pictures__views" role="tablist" aria-label="Show">
            <button type="button" role="tab" aria-selected={view === "recommended"} className={`library-tab${view === "recommended" ? " is-on" : ""}`} onClick={() => setView("recommended")}>
              Recommended
            </button>
            <button type="button" role="tab" aria-selected={view === "grid"} className={`library-tab${view === "grid" ? " is-on" : ""}`} onClick={() => setView("grid")}>
              Pictures
            </button>
            {maps.tiles !== "off" || admin ? (
              <button type="button" role="tab" aria-selected={view === "map"} className={`library-tab${view === "map" ? " is-on" : ""}`} onClick={() => setView("map")}>
                Map
              </button>
            ) : null}
          </div>
          <button type="button" className="cv-btn cv-btn--small" disabled={!total} onClick={() => setShow({ what: `All of ${library.name}`, load: everything })}>
            Slideshow
          </button>
          <button
            type="button"
            className={`cv-btn cv-btn--small${selecting ? " is-on" : ""}`}
            aria-pressed={selecting}
            onClick={() => {
              setSelecting((x) => !x);
              setPicked(new Set());
            }}
          >
            {selecting ? "Done" : "Select"}
          </button>
          {admin ? (
            <button type="button" className="cv-btn cv-btn--primary" onClick={() => void scan()} disabled={busy}>
              {busy ? "Scanning…" : "Scan library"}
            </button>
          ) : null}
        </div>
      </header>
      {job && busy ? <JobProgress job={job} /> : null}
      {selecting ? (
        <div className="pictures__selection" role="region" aria-label="Selected pictures">
          <span>{picked.size} selected</span>
          <button type="button" className="cv-btn cv-btn--small" onClick={() => setPicked(new Set(items.map((p) => p.title_id)))}>
            Select all shown
          </button>
          <button type="button" className="cv-btn cv-btn--small" disabled={!picked.size} onClick={() => setPicked(new Set())}>
            Clear
          </button>
          {canEdit ? (
            <button type="button" className="cv-btn cv-btn--small" disabled={!picked.size} onClick={() => setEditing(pickedPictures)}>
              Edit date and place…
            </button>
          ) : null}
          {canEdit ? (
            <button
              type="button"
              className="cv-btn cv-btn--small"
              disabled={!picked.size}
              onClick={async () => {
                try {
                  await api.editPictures({
                    title_ids: [...picked],
                    rotate: 90,
                  });
                  reload();
                } catch (e) {
                  toast((e as Error).message, true);
                }
              }}
            >
              Rotate ↻
            </button>
          ) : null}
          <button
            type="button"
            className="cv-btn cv-btn--small"
            disabled={!picked.size}
            onClick={() =>
              setShow({
                what: `${picked.size} selected`,
                load: async () => pickedPictures,
              })
            }
          >
            Slideshow
          </button>
        </div>
      ) : null}
      {view === "map" ? (
        maps.tiles === "off" ? (
          <div className="cv-notice">
            <p>The map is off. Its map pictures (tiles) come from outside this server, so an admin turns it on in Settings → General → Maps: OpenStreetMap's, or a tile server you run.</p>
          </div>
        ) : (
          <Suspense fallback={<p className="cv-caption">Loading the map…</p>}>
            <PictureMap libraryId={library.id} maps={maps} onOpen={(pt) => setSingle(fromPoint(pt))} />
          </Suspense>
        )
      ) : null}
      {problem ? <p className="settings-notice">{problem}</p> : null}
      {view === "recommended" ? <RecommendedView library={library} admin={admin} accounts={!!who} onPicture={(items, index) => setFromRow({ items, index })} /> : null}
      {fromRow ? (
        <PictureViewer items={fromRow.items} index={fromRow.index} onIndex={(i) => setFromRow({ ...fromRow, index: i })} onClose={() => setFromRow(null)} canEdit={canEdit} onChanged={reload} />
      ) : null}
      {total === 0 && view === "grid" ? <p className="cv-caption">No pictures yet. Scan the library to read its folders.</p> : null}
      {view === "grid" &&
        groupPictures(items).map((g, gi) => (
          <section key={`${g.group}-${gi}`} className="pictures__group">
            <h2 className="pictures__heading">
              {g.group}
              <button type="button" className="pictures__group-show" onClick={() => setShow({ what: g.group, load: async () => g.items })} aria-label={`Slideshow of ${g.group}`}>
                ▷ Slideshow
              </button>
            </h2>
            <div className="pictures__grid">
              {g.items.map((p) => (
                <button
                  key={p.version_id}
                  type="button"
                  className={`pictures__tile${selecting && picked.has(p.title_id) ? " is-picked" : ""}`}
                  title={`${p.name} · ${takenLabel(p)}`}
                  aria-pressed={selecting ? picked.has(p.title_id) : undefined}
                  onClick={() => (selecting ? toggle(p) : setOpen(p.title_id))}
                >
                  <img src={pictureURL(p, 400)} alt={p.name} loading="lazy" decoding="async" />
                  {selecting ? (
                    <span className="pictures__check" aria-hidden="true">
                      {picked.has(p.title_id) ? "✓" : ""}
                    </span>
                  ) : null}
                  {p.video ? <span className="pictures__clip">▶ {clipLength(p.duration_seconds)}</span> : null}
                  {p.files?.length && !p.video ? (
                    <span className="pictures__pair" title={alsoLabel(p)}>
                      +{p.files[0].video ? "LIVE" : "RAW"}
                    </span>
                  ) : null}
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
      {editing ? <PictureEditDialog pictures={editing} onClose={() => setEditing(null)} onSaved={reload} /> : null}
      {show ? <SlideshowLauncher what={show.what} load={show.load} onClose={() => setShow(null)} /> : null}
      {single ? (
        <PictureViewer items={[items.find((x) => x.title_id === single.title_id) ?? single]} index={0} onIndex={() => {}} onClose={() => setSingle(null)} canEdit={canEdit} onChanged={reload} />
      ) : null}
      {open !== null
        ? (() => {
            const at = items.findIndex((x) => x.title_id === open);
            if (at >= 0) lastOpen.current = items[at];
            // While the list reloads, or if the picture moved past what's loaded, keep showing it on its own.
            const list = at >= 0 ? items : lastOpen.current ? [lastOpen.current] : [];
            if (!list.length) return null;
            return (
              <PictureViewer
                items={list}
                index={Math.max(at, 0)}
                canEdit={canEdit}
                onChanged={reload}
                onIndex={(i) => {
                  setOpen(list[i].title_id);
                  if (i >= list.length - 5 && more) void load(false);
                }}
                onClose={() => setOpen(null)}
              />
            );
          })()
        : null}
    </div>
  );
}

/** One picture full screen, with ← and → for the others and what its file says. */
function PictureViewer({
  items,
  index,
  onIndex,
  onClose,
  canEdit,
  onChanged,
}: {
  items: Picture[];
  index: number;
  onIndex: (i: number) => void;
  onClose: () => void;
  canEdit: boolean;
  onChanged: () => void;
}) {
  const p = items[index];
  const [playing, setPlaying] = useState(false);
  // Drawn inside the viewer, so it sits above the picture.
  const [editHere, setEditHere] = useState(false);
  const [turn, setTurn] = useState(0); // turns made here, until the list reloads
  useEffect(() => {
    setPlaying(false);
    setTurn(0);
  }, [p.version_id]);
  const shown = {
    ...p,
    rotate: ((((p.rotate ?? 0) + turn) % 360) + 360) % 360,
  };
  const rotate = async (deg: number) => {
    try {
      await api.editPictures({ title_ids: [p.title_id], rotate: deg });
      setTurn((t) => t + deg);
      onChanged();
    } catch (e) {
      toast((e as Error).message, true);
    }
  };
  const [info, setInfo] = useState(true);
  const [album, setAlbum] = useState(false);
  const [broken, setBroken] = useState(false);
  useEffect(() => setBroken(false), [p.version_id]);
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if (album || playing || editHere) return;
      if (e.key === "Escape") onClose();
      else if (e.key === "ArrowRight" && index < items.length - 1) onIndex(index + 1);
      else if (e.key === "ArrowLeft" && index > 0) onIndex(index - 1);
      else if (e.key === "i") setInfo((x) => !x);
    };
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  }, [index, items.length, onClose, onIndex, album, playing, editHere]);
  // Fetch the next one ahead.
  useEffect(() => {
    if (items[index + 1]) new Image().src = pictureURL(items[index + 1], 2048);
  }, [index, items]);
  const map = mapLink(p);
  return (
    <div className="picture-viewer" role="dialog" aria-modal="true" aria-label={p.name}>
      <div className="picture-viewer__stage" onClick={onClose}>
        {broken ? (
          <p className="picture-viewer__broken">This picture can't be shown here: this server's ffmpeg can't read {p.format} files. The file itself is untouched.</p>
        ) : (
          <>
            <img key={`${p.version_id}-${shown.rotate}`} src={pictureURL(shown, 2048)} alt={p.name} onClick={(e) => e.stopPropagation()} onError={() => setBroken(true)} />
            {p.video ? (
              <button
                type="button"
                className="picture-viewer__play"
                onClick={(e) => {
                  e.stopPropagation();
                  setPlaying(true);
                }}
                aria-label={`Play ${p.name}`}
              >
                ▶
              </button>
            ) : null}
          </>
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
        {canEdit ? (
          <>
            <button type="button" className="cv-btn cv-btn--small" onClick={() => rotate(-90)} aria-label="Rotate left">
              ↺
            </button>
            <button type="button" className="cv-btn cv-btn--small" onClick={() => rotate(90)} aria-label="Rotate right">
              ↻
            </button>
            <button type="button" className="cv-btn cv-btn--small" onClick={() => setEditHere(true)}>
              Edit…
            </button>
          </>
        ) : null}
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
            <dd>
              {[p.format, p.video ? clipLength(p.duration_seconds) : sizeLabel(p), p.size_bytes ? formatSize(p.size_bytes) : ""].filter(Boolean).join(" · ")}
              {alsoLabel(p) ? <span className="picture-viewer__also">{alsoLabel(p)}</span> : null}
            </dd>
            {p.edited ? (
              <>
                <dt>Changed</dt>
                <dd>By hand in CineVault (the file is as it was)</dd>
              </>
            ) : null}
            <dt>Folder</dt>
            <dd>{p.folder || "Top folder"}</dd>
          </dl>
        </aside>
      ) : null}
      {playing ? <Player target={{ versionId: p.version_id, heading: p.name }} onClose={() => setPlaying(false)} /> : null}
      {editHere ? <PictureEditDialog pictures={[p]} onClose={() => setEditHere(false)} onSaved={onChanged} /> : null}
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
