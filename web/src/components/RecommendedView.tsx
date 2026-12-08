import { useEffect, useRef, useState } from "react";
import { api, type Library, type Picture, type RecLayoutRow, type RecRowView, type Title } from "../api";
import { progressCaption, progressFraction, isInProgress } from "../home";
import { pictureURL } from "../pictures";
import { EventTile } from "../pages/EventPage";
import { linkTo } from "../router";
import { PlaylistCard } from "../pages/PlaylistsPage";
import { Dialog } from "./Dialog";
import { PosterCard } from "./PosterCard";
import { toast } from "./Toast";

/** A library's Recommended tab (Library recommendations spec): rows like
 *  Plex's Recommended and Jellyfin's Suggestions, chosen for the kind of
 *  library. A "Top in" heading opens the library filtered by its genre. */
export function RecommendedView({
  library,
  admin,
  accounts,
  onGenre,
  onArtist,
  onPicture,
}: {
  library: Library;
  admin: boolean;
  /** Music videos: an artist opens the library filtered by them. */
  onArtist?: (name: string) => void;
  /** Whether the server has accounts (each person can keep their own rows). */
  accounts: boolean;
  onGenre?: (genre: string) => void;
  /** Pictures libraries: open a picture (the rows it came from as the list). */
  onPicture?: (list: Picture[], index: number) => void;
}) {
  const [rows, setRows] = useState<RecRowView[] | null>(null);
  const [problem, setProblem] = useState("");
  const [customizing, setCustomizing] = useState(false);
  const [version, setVersion] = useState(0);
  useEffect(() => {
    let live = true;
    api.recommended(library.id).then(
      (p) => live && (setRows(p.rows), setProblem("")),
      (e) => live && setProblem((e as Error).message),
    );
    return () => {
      live = false;
    };
  }, [library.id, version]);
  const changed = (t: Title) =>
    setRows((old) => old?.map((r) => ({ ...r, titles: r.titles?.map((x) => (x.id === t.id ? t : x)) })) ?? null);
  const stills = library.media_type === "musicvideo";
  return (
    <div className="recommended">
      {problem ? (
        <div className="cv-notice cv-notice--error" role="alert">
          <p>{problem}</p>
        </div>
      ) : rows === null ? (
        <p className="cv-sub">Loading…</p>
      ) : rows.length === 0 ? (
        <div className="cv-notice">
          <p>Nothing to suggest yet. Rows fill in as things are added, played and watched.</p>
        </div>
      ) : (
        rows.map((row) => (
          <Row key={row.id} row={row} library={library} stills={stills} onChanged={changed} onGenre={onGenre} onArtist={onArtist} onPicture={onPicture} />
        ))
      )}
      {(accounts || admin) && rows !== null ? (
        <div className="home-customize">
          <button type="button" className="cv-btn cv-btn--small" onClick={() => setCustomizing(true)}>
            Customize rows…
          </button>
        </div>
      ) : null}
      {customizing ? (
        <CustomizeRows
          library={library}
          admin={admin}
          accounts={accounts}
          onClose={() => setCustomizing(false)}
          onSaved={() => {
            setCustomizing(false);
            setVersion((v) => v + 1);
          }}
        />
      ) : null}
    </div>
  );
}

function Row({
  row,
  library,
  stills,
  onChanged,
  onGenre,
  onArtist,
  onPicture,
}: {
  row: RecRowView;
  library: Library;
  stills: boolean;
  onChanged: (t: Title) => void;
  onGenre?: (genre: string) => void;
  onArtist?: (name: string) => void;
  onPicture?: (list: Picture[], index: number) => void;
}) {
  const strip = useRef<HTMLDivElement>(null);
  const titles = (row.titles ?? []).filter((t) => (row.id === "continue" ? isInProgress(t) : true));
  let body: React.ReactNode = null;
  if (row.kind === "titles") {
    if (!titles.length) return null;
    body = (
      <div className={stills ? "cv-row cv-row--stills" : "cv-row cv-row--posters"}>
        {titles.map((t) =>
          row.id === "continue" ? (
            <PosterCard
              key={t.id}
              title={t}
              progress={progressFraction(t)}
              caption={progressCaption(t)}
              href={`/libraries/${t.library_id}/titles/${t.id}${t.media_type === "movie" || t.media_type === "tv" ? "?play=1" : ""}`}
              onChanged={onChanged}
            />
          ) : (
            <PosterCard key={t.id} title={t} onChanged={onChanged} />
          ),
        )}
      </div>
    );
  } else if (row.kind === "artists") {
    body = (
      <div className="cv-row rec-artists">
        {(row.artists ?? []).map((a) => (
          <a
            key={a.name}
            className="rec-artist"
            {...(library.media_type === "music" || !onArtist
              ? linkTo(`/libraries/${library.id}/artists/${encodeURIComponent(a.name)}`)
              : {
                  href: `/libraries/${library.id}?artist=${encodeURIComponent(a.name)}`,
                  onClick: (e: React.MouseEvent) => {
                    e.preventDefault();
                    onArtist(a.name);
                  },
                })}
          >
            <span className="rec-artist__art">
              {a.poster_url ? <img src={a.poster_url} alt="" loading="lazy" onError={(e) => (e.currentTarget.style.visibility = "hidden")} /> : null}
            </span>
            <span className="rec-artist__name">{a.name}</span>
            <span className="cv-caption">
              {a.plays} {a.plays === 1 ? "play" : "plays"}
            </span>
          </a>
        ))}
      </div>
    );
  } else if (row.kind === "playlists") {
    body = (
      <div className="cv-row rec-playlists">
        {(row.playlists ?? []).map((p) => (
          <PlaylistCard key={p.id} p={p} />
        ))}
      </div>
    );
  } else if (row.kind === "events") {
    body = (
      <div className={stills ? "cv-row cv-row--stills" : "cv-row cv-row--posters"}>
        {(row.events ?? []).map((e) => (
          <EventTile key={e.folder} libraryId={library.id} event={e} />
        ))}
      </div>
    );
  } else if (row.kind === "pictures") {
    const ps = row.pictures ?? [];
    body = (
      <div className="cv-row rec-pictures">
        {ps.map((p, i) => (
          <button key={p.version_id} type="button" className="pictures__tile" title={p.name} onClick={() => onPicture?.(ps, i)}>
            <img src={pictureURL(p, 400)} alt={p.name} loading="lazy" decoding="async" />
            {p.taken_at && row.id === "on_this_day" ? <span className="pictures__flag rec-year">{new Date(p.taken_at).getFullYear()}</span> : null}
          </button>
        ))}
      </div>
    );
  }
  return (
    <section className="cv-section rec-row" aria-label={row.label}>
      <div className="cv-section-head">
        <h2 className="cv-section-title">{row.label}</h2>
        <ScrollButtons target={strip} />
        {row.genre && onGenre ? (
          <button type="button" className="cv-link cv-linkish" onClick={() => onGenre(row.genre!)}>
            See all
          </button>
        ) : row.kind === "events" ? (
          <a className="cv-link" {...linkTo(`/libraries/${library.id}?tab=events`)}>
            See all
          </a>
        ) : row.kind === "playlists" ? (
          <a className="cv-link" {...linkTo("/playlists")}>
            See all
          </a>
        ) : null}
      </div>
      <div ref={strip} className="rec-strip">
        {body}
      </div>
    </section>
  );
}

/** ‹ › for a row wider than the page: a page of it at a time. Hidden while
 *  the whole row fits. */
function ScrollButtons({ target }: { target: React.RefObject<HTMLDivElement | null> }) {
  const [edges, setEdges] = useState({ start: true, end: true });
  useEffect(() => {
    const el = target.current?.firstElementChild as HTMLElement | null;
    if (!el) return;
    const update = () => setEdges({ start: el.scrollLeft <= 2, end: el.scrollLeft + el.clientWidth >= el.scrollWidth - 2 });
    update();
    el.addEventListener("scroll", update, { passive: true });
    const ro = typeof ResizeObserver !== "undefined" ? new ResizeObserver(update) : null;
    ro?.observe(el);
    return () => {
      el.removeEventListener("scroll", update);
      ro?.disconnect();
    };
  }, [target]);
  if (edges.start && edges.end) return null;
  const go = (dir: number) => {
    const el = target.current?.firstElementChild as HTMLElement | null;
    el?.scrollBy({ left: dir * el.clientWidth * 0.9, behavior: "smooth" });
  };
  return (
    <span className="rec-arrows">
      <button type="button" className="rec-arrow" onClick={() => go(-1)} disabled={edges.start} aria-label="Scroll back">
        ‹
      </button>
      <button type="button" className="rec-arrow" onClick={() => go(1)} disabled={edges.end} aria-label="Scroll on">
        ›
      </button>
    </span>
  );
}

/** Which rows a library's Recommended tab shows, and in what order: the
 *  person's own, or (admins) the library's default for everyone. */
function CustomizeRows({
  library,
  admin,
  accounts,
  onClose,
  onSaved,
}: {
  library: Library;
  admin: boolean;
  accounts: boolean;
  onClose: () => void;
  onSaved: () => void;
}) {
  // Admins choose whose rows: everyone's default, or their own.
  const [scope, setScope] = useState<"mine" | "default">(accounts ? "mine" : "default");
  const [rows, setRows] = useState<RecLayoutRow[] | null>(null);
  const [own, setOwn] = useState(false);
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    setRows(null);
    api.recLayout(library.id, scope === "default").then(
      (l) => {
        setRows(l.rows);
        setOwn(l.own);
      },
      (e) => toast((e as Error).message, true),
    );
  }, [library.id, scope]);
  const move = (i: number, by: number) =>
    setRows((old) => {
      if (!old) return old;
      const j = i + by;
      if (j < 0 || j >= old.length) return old;
      const next = [...old];
      [next[i], next[j]] = [next[j], next[i]];
      return next;
    });
  const save = async (reset = false) => {
    if (!rows) return;
    setBusy(true);
    try {
      if (scope === "default") await api.saveRecDefault(library.id, rows);
      else await api.saveRecMine(library.id, reset ? null : rows);
      onSaved();
    } catch (e) {
      toast((e as Error).message, true);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Dialog
      title="Customize rows"
      subtitle={`${library.name}: which rows Recommended shows, in this order.`}
      onClose={onClose}
      footer={
        <>
          {scope === "mine" && own ? (
            <button className="cv-btn" onClick={() => save(true)} disabled={busy}>
              Use the library's rows
            </button>
          ) : null}
          <button className="cv-btn" onClick={onClose}>
            Cancel
          </button>
          <button className="cv-btn cv-btn--primary" onClick={() => save()} disabled={busy || !rows}>
            Save
          </button>
        </>
      }
    >
      {admin && accounts ? (
        <div className="library-tabs rec-scope" role="tablist" aria-label="Whose rows">
          <button type="button" role="tab" aria-selected={scope === "mine"} className={`library-tab${scope === "mine" ? " is-on" : ""}`} onClick={() => setScope("mine")}>
            Just for me
          </button>
          <button type="button" role="tab" aria-selected={scope === "default"} className={`library-tab${scope === "default" ? " is-on" : ""}`} onClick={() => setScope("default")}>
            For everyone (the library's default)
          </button>
        </div>
      ) : null}
      {scope === "default" ? (
        <p className="cv-caption">Everyone sees these unless they've chosen their own.</p>
      ) : (
        <p className="cv-caption">{own ? "Your own rows for this library." : "The library's rows; saving makes them your own."}</p>
      )}
      {rows === null ? (
        <p className="cv-caption">Loading…</p>
      ) : (
        <ol className="rec-layout">
          {rows.map((r, i) => (
            <li key={r.id} className={r.on ? "" : "is-off"}>
              <label>
                <input type="checkbox" checked={r.on} onChange={(e) => setRows(rows.map((x) => (x.id === r.id ? { ...x, on: e.target.checked } : x)))} />
                {r.label ?? r.id}
              </label>
              <span className="rec-layout__moves">
                <button type="button" className="cv-btn cv-btn--small" onClick={() => move(i, -1)} disabled={i === 0} aria-label={`Move ${r.label} up`}>
                  ↑
                </button>
                <button type="button" className="cv-btn cv-btn--small" onClick={() => move(i, 1)} disabled={i === rows.length - 1} aria-label={`Move ${r.label} down`}>
                  ↓
                </button>
              </span>
            </li>
          ))}
        </ol>
      )}
    </Dialog>
  );
}
