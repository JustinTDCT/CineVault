import { useEffect, useState } from "react";
import { api, type HomeData, type HomeLayout, type HomeRow, type Library, type Title } from "../api";
import { PosterCard } from "../components/PosterCard";
import { Icon } from "../components/Icon";
import { linkTo } from "../router";
import { isUnowned, itemNoun, libraryKind, ownedEditions } from "../format";
import { isInProgress, progressCaption, progressFraction } from "../home";
import { episodesWatched } from "../watching";
import { Dialog } from "../components/Dialog";
import { useOptionalProfile } from "./AuthGate";

/** How long each spotlight title shows before the next. */
const SPOTLIGHT_MS = 9000;

/** Home: the rows the server picks (spotlight, Continue, Watchlist, Recently added, a row per
 *  library, a tile per library), in the order chosen with Customize Home. Each row
 *  arrives filled and only as long as it's shown, so Home never loads whole libraries. */
export function HomePage({ libraries }: { libraries: Library[] | null }) {
  // Adding libraries is for admins (accounts off: everyone); everyone but a child
  // arranges their own Home.
  const who = useOptionalProfile();
  const admin = !who || who.profile.is_admin;
  const canCustomize = !who || who.profile.kind !== "child";
  const [home, setHome] = useState<HomeData | null>(null);
  const [error, setError] = useState("");
  const [customizing, setCustomizing] = useState(false);
  const [version, setVersion] = useState(0);

  useEffect(() => {
    if (!libraries) return;
    let stale = false;
    api.home().then(
      (h) => !stale && (setHome(h), setError("")),
      (e: Error) => !stale && setError(e.message),
    );
    return () => {
      stale = true;
    };
  }, [libraries, version]);

  // A change from a card's menu updates that title in every row.
  const changed = (t: Title) =>
    setHome((cur) => cur && { ...cur, rows: cur.rows.map((r) => ({ ...r, titles: r.titles?.map((x) => (x.id === t.id ? t : x)) })) });

  if (!libraries) return <p className="cv-page cv-sub">Loading…</p>;

  return (
    <div className="home">
      {error ? (
        <div className="content-error">
          <div className="cv-notice cv-notice--error" role="alert">
            <p>{error}</p>
          </div>
        </div>
      ) : null}
      {(home?.rows ?? []).map((row) => (
        <HomeRowView key={row.id} row={row} libraries={libraries} counts={home!.counts} onChanged={changed} admin={admin} />
      ))}
      {home && !home.rows.some((r) => r.id !== "libraries" && (r.titles?.length ?? 0) > 0) && !admin ? (
        <div className="cv-notice home-empty">
          <p>Nothing to show here yet. When something is shared with you, it appears on Home and in the side bar.</p>
        </div>
      ) : null}
      {home && canCustomize ? (
        <div className="home-customize">
          <button type="button" className="cv-btn cv-btn--small" onClick={() => setCustomizing(true)}>
            Customize Home…
          </button>
        </div>
      ) : null}
      {customizing ? (
        <CustomizeHome
          accounts={!!who}
          admin={admin}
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

function HomeRowView({
  row,
  libraries,
  counts,
  onChanged,
  admin,
}: {
  row: HomeRow;
  libraries: Library[];
  counts: HomeData["counts"];
  onChanged: (t: Title) => void;
  admin: boolean;
}) {
  // A title removed from Continue, finished, or taken off the watchlist
  // from its menu leaves the row at once.
  const titles = (row.titles ?? []).filter((t) =>
    row.id === "continue" ? isInProgress(t) : row.id === "watchlist" ? t.on_watchlist : true,
  );
  if (row.id === "spotlight") return titles.length ? <Spotlight titles={titles} /> : null;
  if (row.id === "continue" || row.id === "recent" || row.id === "watchlist") {
    if (!titles.length) return null;
    const label = row.id === "continue" ? "Continue" : row.id === "watchlist" ? "Watchlist" : "Recently added";
    return (
      <section className="cv-section" aria-label={label}>
        <div className="cv-section-head">
          <h2 className="cv-section-title">{label}</h2>
          {row.id === "watchlist" ? (
            <a className="cv-link" {...linkTo("/watchlist")}>
              See all
            </a>
          ) : null}
        </div>
        <div className="cv-row cv-row--posters">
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
            ) : row.id === "watchlist" ? (
              <PosterCard key={t.id} title={t} caption={episodesWatched(t) || libraryName(libraries, t.library_id)} onChanged={onChanged} />
            ) : (
              <PosterCard key={t.id} title={t} caption={libraryName(libraries, t.library_id)} onChanged={onChanged} />
            ),
          )}
        </div>
      </section>
    );
  }
  if (row.id === "libraries") {
    if (!libraries.length) return null;
    return (
      <section className="cv-section" aria-label="Your libraries">
        <div className="cv-section-head">
          <h2 className="cv-section-title">Your libraries</h2>
          {admin ? (
            <a className="cv-link" {...linkTo("/setup")}>
              Add a library
            </a>
          ) : null}
        </div>
        <div className="cv-row" style={{ ["--cols" as string]: Math.min(4, Math.max(1, libraries.length)) }}>
          {libraries.map((l) => {
            const c = counts[String(l.id)] ?? { titles: 0, multi_edition: 0 };
            return (
              <a key={l.id} className="cv-tile" {...linkTo(`/libraries/${l.id}`)}>
                <div className="library-tile-name">
                  <Icon name={l.media_type} /> {l.name}
                </div>
                <div className="cv-caption">
                  {`${c.titles} ${itemNoun(libraryKind(l), c.titles)}`}
                  {c.multi_edition && (l.media_type === "movie" || l.media_type === "tv") ? ` · ${c.multi_edition} with more than one edition` : ""}
                </div>
              </a>
            );
          })}
        </div>
      </section>
    );
  }
  const l = libraries.find((x) => x.id === row.library_id);
  if (!l || !titles.length) return null;
  return (
    <section className="cv-section" aria-label={l.name}>
      <div className="cv-section-head">
        <h2 className="cv-section-title">{l.name}</h2>
        <a className="cv-link" {...linkTo(`/libraries/${l.id}`)}>
          See all {row.total}
        </a>
      </div>
      <div className={l.media_type === "musicvideo" ? "cv-row cv-row--stills" : "cv-row cv-row--posters"}>
        {titles.map((t) => (
          <PosterCard key={t.id} title={t} onChanged={onChanged} />
        ))}
      </div>
    </section>
  );
}

/** Which rows Home shows, and in what order. */
function CustomizeHome({
  accounts,
  admin,
  onClose,
  onSaved,
}: {
  accounts: boolean;
  admin: boolean;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [layout, setLayout] = useState<HomeLayout | null>(null);
  const [problem, setProblem] = useState("");
  const [saving, setSaving] = useState(false);
  const [asDefault, setAsDefault] = useState(false);
  useEffect(() => {
    (accounts ? api.myHome() : api.homeLayout()).then(setLayout, (e: Error) => setProblem(e.message));
  }, [accounts]);
  const move = (i: number, by: number) =>
    setLayout((l) => {
      if (!l) return l;
      const rows = [...l.rows];
      const j = i + by;
      if (j < 0 || j >= rows.length) return l;
      [rows[i], rows[j]] = [rows[j], rows[i]];
      return { rows };
    });
  const toggle = (i: number) => setLayout((l) => l && { rows: l.rows.map((r, k) => (k === i ? { ...r, on: !r.on } : r)) });
  async function save() {
    if (!layout) return;
    setSaving(true);
    setProblem("");
    try {
      if (accounts) {
        await api.setMyHome(layout);
        if (admin && asDefault) await api.setHomeLayout(layout);
      } else {
        await api.setHomeLayout(layout);
      }
      onSaved();
    } catch (e) {
      setProblem((e as Error).message);
      setSaving(false);
    }
  }
  async function backToDefault() {
    setSaving(true);
    setProblem("");
    try {
      await api.resetMyHome();
      onSaved();
    } catch (e) {
      setProblem((e as Error).message);
      setSaving(false);
    }
  }
  return (
    <Dialog
      title="Customize Home"
      subtitle={
        accounts
          ? layout?.own
            ? "Choose which rows your Home shows and their order. This is just for you."
            : "Choose which rows your Home shows and their order. You're on this server's default Home; saving gives you your own."
          : "Choose which rows Home shows and their order, for everyone on this server."
      }
      onClose={onClose}
      footer={
        <>
          {accounts && layout?.own ? (
            <button type="button" className="cv-btn home-rows__reset" onClick={backToDefault} disabled={saving}>
              Use the default
            </button>
          ) : null}
          <button type="button" className="cv-btn" onClick={onClose}>
            Cancel
          </button>
          <button type="button" className="cv-btn cv-btn--primary" onClick={save} disabled={!layout || saving}>
            {saving ? "Saving…" : "Save"}
          </button>
        </>
      }
    >
      {problem ? (
        <div className="cv-notice cv-notice--error" role="alert">
          <p>{problem}</p>
        </div>
      ) : null}
      {layout ? (
        <ol className="home-rows">
          {layout.rows.map((r, i) => (
            <li key={r.id} className={r.on ? undefined : "is-off"}>
              <label className="home-rows__name">
                <input type="checkbox" checked={r.on} onChange={() => toggle(i)} /> {r.label || r.id}
              </label>
              <span className="home-rows__move">
                <button type="button" className="cv-btn cv-btn--small" aria-label={`Move ${r.label} up`} disabled={i === 0} onClick={() => move(i, -1)}>
                  ↑
                </button>
                <button
                  type="button"
                  className="cv-btn cv-btn--small"
                  aria-label={`Move ${r.label} down`}
                  disabled={i === layout.rows.length - 1}
                  onClick={() => move(i, 1)}
                >
                  ↓
                </button>
              </span>
            </li>
          ))}
        </ol>
      ) : !problem ? (
        <p className="cv-caption">Loading…</p>
      ) : null}
      {layout && accounts && admin ? (
        <label className="home-rows__default">
          <input type="checkbox" checked={asDefault} onChange={(e) => setAsDefault(e.target.checked)} /> Also make this the
          default, for everyone who hasn't arranged their own Home
        </label>
      ) : null}
    </Dialog>
  );
}

function libraryName(libraries: Library[], id: number): string {
  return libraries.find((l) => l.id === id)?.name ?? "";
}

function spotlightLine(t: Title): string {
  const owned = ownedEditions(t);
  const missing = t.editions.filter(isUnowned);
  if (missing.length) {
    return `${owned.length} ${owned.length === 1 ? "edition" : "editions"} in your library · ${missing.map((e) => e.cache?.display_name || e.display_name).join(", ")} also known`;
  }
  if (owned.length > 1) return `${owned.length} editions in your library: ${owned.map((e) => e.display_name).join(", ")}`;
  return [t.year, t.genres.slice(0, 2).join(", ")].filter(Boolean).join(" · ");
}

/** The spotlight: a few titles in turn, with dots to pick one. It pauses while the
 *  pointer or keyboard focus is on it, and doesn't move for people who ask for less motion. */
function Spotlight({ titles }: { titles: Title[] }) {
  const [index, setIndex] = useState(0);
  const [paused, setPaused] = useState(false);
  const still = typeof matchMedia === "function" && matchMedia("(prefers-reduced-motion: reduce)").matches;

  useEffect(() => {
    if (paused || still || titles.length < 2) return;
    const id = window.setInterval(() => setIndex((i) => (i + 1) % titles.length), SPOTLIGHT_MS);
    return () => window.clearInterval(id);
  }, [paused, still, titles.length]);

  const title = titles[index % titles.length];
  const href = `/libraries/${title.library_id}/titles/${title.id}`;
  const eyebrow = title.editions.some(isUnowned)
    ? "Another cut known"
    : ownedEditions(title).length > 1
      ? "Several cuts in your library"
      : title.collection_name || "From your library";
  return (
    <div className="home-spotlight" onMouseEnter={() => setPaused(true)} onMouseLeave={() => setPaused(false)} onFocus={() => setPaused(true)} onBlur={() => setPaused(false)}>
      <section className="cv-spotlight" style={{ backgroundImage: `url(${title.backdrop_url})` }} aria-roledescription="carousel" aria-label="Spotlight">
        <div className="cv-spotlight__content" key={title.id}>
          <div className="cv-eyebrow">{eyebrow}</div>
          <h1 className="cv-hero-title">{title.name}</h1>
          <p className="spotlight-line">{spotlightLine(title)}</p>
          <div className="cv-actions">
            <a className="cv-btn cv-btn--primary" {...linkTo(`${href}?play=1`)}>
              <Icon name="play" filled />
              Play
            </a>
            <a className="cv-btn cv-btn--on-art" {...linkTo(href)}>
              More info
            </a>
          </div>
        </div>
        {titles.length > 1 ? (
          <div className="cv-spotlight__dots">
            {titles.map((t, i) => (
              <button
                key={t.id}
                className={i === index ? "is-current" : undefined}
                aria-label={`Show ${t.name}`}
                aria-current={i === index ? "true" : undefined}
                onClick={() => setIndex(i)}
              />
            ))}
          </div>
        ) : null}
      </section>
    </div>
  );
}
