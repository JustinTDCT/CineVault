import { useEffect, useState } from "react";
import { api, type Title } from "../api";
import { PosterCard } from "../components/PosterCard";
import { episodesWatched } from "../watching";

/** The Watchlist page: everything the person put on it, newest first. Taking a
 *  title off (from its menu) drops it from the page. */
export function WatchlistPage() {
  const [titles, setTitles] = useState<Title[] | null>(null);
  const [problem, setProblem] = useState("");
  useEffect(() => {
    api.myWatchlist().then(
      (r) => setTitles(r.titles),
      (e: Error) => setProblem(e.message),
    );
  }, []);
  const changed = (t: Title) => setTitles((cur) => cur && (t.on_watchlist ? cur.map((x) => (x.id === t.id ? t : x)) : cur.filter((x) => x.id !== t.id)));
  return (
    <section aria-label="Watchlist">
      <header className="cv-page-head">
        <div>
          <h1 className="cv-page-title">Watchlist</h1>
          <p className="cv-sub">What you mean to watch. A film leaves once you've watched it; a show stays until you take it off.</p>
        </div>
      </header>
      {problem ? <p className="cv-notice cv-notice--error">{problem}</p> : null}
      {!titles && !problem ? <p className="cv-caption">Loading…</p> : null}
      {titles?.length === 0 ? <p className="cv-sub">Nothing here yet. Choose Add to watchlist from any title's ⋯ menu.</p> : null}
      {titles?.length ? (
        <div className="cv-grid">
          {titles.map((t) => (
            <PosterCard key={t.id} title={t} caption={episodesWatched(t) || undefined} onChanged={changed} />
          ))}
        </div>
      ) : null}
    </section>
  );
}
