import { useEffect, useState } from "react";
import { api, type AuthorPageData, type BookSeries, type SeriesPageData, type Title } from "../api";
import { PosterCard } from "../components/PosterCard";
import { authorHref, bookNumber, groupBySeries, seriesHref } from "../books";
import { linkTo } from "../router";

function count(n: number, media?: string): string {
  const noun = media === "audiobook" ? "audiobook" : "book";
  return `${n} ${noun}${n === 1 ? "" : "s"}`;
}

/** A series on the Series tab: its first book's cover, name, author and
 *  how many books. */
export function SeriesTile({ libraryId, series: s }: { libraryId: number; series: BookSeries }) {
  const href = seriesHref(libraryId, s.name);
  const square = s.first?.media_type === "audiobook";
  return (
    <article className="cv-card series-tile">
      <a className={`cv-card__art${square ? " cv-card__art--square" : ""}`} {...linkTo(href)} aria-label={s.name}>
        {s.first?.poster_url ? (
          <img className={`poster poster-card${square ? " poster-square" : ""}`} src={s.first.poster_url} alt="" loading="lazy" decoding="async" />
        ) : (
          <div className="poster poster-card poster-blank" aria-hidden="true">
            <span>{s.name}</span>
          </div>
        )}
        <span className="event-tile__count">{count(s.count, s.first?.media_type)}</span>
      </a>
      <h3 className="cv-card__title">
        <a {...linkTo(href)}>{s.name}</a>
      </h3>
      <p className="cv-card__meta">{s.author ?? ""}</p>
    </article>
  );
}

/** A book or audiobook library's Series tab, A–Z. */
export function SeriesTab({ libraryId }: { libraryId: number }) {
  const [list, setList] = useState<BookSeries[] | null>(null);
  const [problem, setProblem] = useState("");
  useEffect(() => {
    api.bookSeries(libraryId).then(setList, (e: Error) => {
      setProblem(e.message);
      setList([]);
    });
  }, [libraryId]);
  if (list === null) return <p className="cv-sub">Loading…</p>;
  if (problem) return <p className="cv-caption">{problem}</p>;
  if (!list.length) return <p className="cv-caption">No series yet. Books show here when their files or their match say which series they're in.</p>;
  return (
    <div className="cv-grid">
      {list.map((s) => (
        <SeriesTile key={s.name.toLowerCase()} libraryId={libraryId} series={s} />
      ))}
    </div>
  );
}

function Problem({ libraryId, message }: { libraryId: number; message: string }) {
  return (
    <div className="cv-notice cv-notice--error" role="alert">
      <p>{message}</p>
      <a className="cv-btn" {...linkTo(`/libraries/${libraryId}`)}>
        Back to the library
      </a>
    </div>
  );
}

/** A series' page (Book series spec, decision 1): its books in order,
 *  Continue the series, and the numbers the library doesn't have. */
export function SeriesPage({ libraryId, name }: { libraryId: number; name: string }) {
  const [page, setPage] = useState<SeriesPageData | null>(null);
  const [problem, setProblem] = useState("");
  const load = () => api.seriesBooks(libraryId, name).then(setPage, (e: Error) => setProblem(e.message));
  // eslint-disable-next-line react-hooks/exhaustive-deps
  useEffect(() => void load(), [libraryId, name]);
  if (problem) return <Problem libraryId={libraryId} message={problem} />;
  if (!page) return <p className="cv-sub">Loading…</p>;

  const next = page.books.find((b) => b.id === page.next_id);
  const media = page.books[0]?.media_type;
  const verb = media === "audiobook" ? "listening" : "reading";
  // The books in order, with a placeholder where a number is missing.
  type Cell = { book: Title } | { gap: number };
  const cells: Cell[] = [];
  const gaps = [...page.missing];
  for (const b of page.books) {
    while (gaps.length && b.series_index && gaps[0] < b.series_index) cells.push({ gap: gaps.shift()! });
    cells.push({ book: b });
  }
  return (
    <section className="series-page">
      <div className="cv-page-head">
        <div>
          <p className="cv-caption">
            <a {...linkTo(`/libraries/${libraryId}?tab=series`)}>Series</a>
          </p>
          <h1 className="cv-page-title">{page.name}</h1>
          <p className="cv-sub">
            {page.author ? (
              <>
                <a className="cv-link" {...linkTo(authorHref(libraryId, page.author))}>
                  {page.author}
                </a>
                {" · "}
              </>
            ) : null}
            {count(page.books.length, media)}
            {page.missing.length ? ` · ${page.missing.length} missing` : ""}
          </p>
        </div>
        <div className="cv-actions">
          {next ? (
            <a className="cv-btn cv-btn--primary" {...linkTo(`/libraries/${libraryId}/titles/${next.id}`)}>
              {next.id === page.books[0].id && !next.watched && !next.progress ? `Start ${verb}` : "Continue the series"}: {[bookNumber(next.series_index), next.name].filter(Boolean).join(" · ")}
            </a>
          ) : (
            <span className="cv-caption">You've finished every book here.</span>
          )}
        </div>
      </div>
      <div className="cv-grid">
        {cells.map((c) =>
          "book" in c ? (
            <PosterCard key={c.book.id} title={c.book} onChanged={() => void load()} />
          ) : (
            <article key={`gap-${c.gap}`} className="cv-card series-gap is-missing" aria-label={`Book ${c.gap} isn't in your library`}>
              <div className={`cv-card__art cv-card__art--missing${media === "audiobook" ? " cv-card__art--square" : ""}`}>
                <div className="series-gap__art" aria-hidden="true">
                  <span className="series-gap__num">{c.gap}</span>
                </div>
              </div>
              <h3 className="cv-card__title">Book {c.gap}</h3>
              <p className="cv-card__meta">Not in your library</p>
            </article>
          ),
        )}
      </div>
    </section>
  );
}

/** An author's page (Book series spec, decision 3): their books by series,
 *  in order, then the rest. */
export function AuthorPage({ libraryId, name }: { libraryId: number; name: string }) {
  const [page, setPage] = useState<AuthorPageData | null>(null);
  const [problem, setProblem] = useState("");
  const load = () => api.authorBooks(libraryId, name).then(setPage, (e: Error) => setProblem(e.message));
  // eslint-disable-next-line react-hooks/exhaustive-deps
  useEffect(() => void load(), [libraryId, name]);
  if (problem) return <Problem libraryId={libraryId} message={problem} />;
  if (!page) return <p className="cv-sub">Loading…</p>;
  const groups = groupBySeries(page.books);
  const series = groups.filter((g) => g.series).length;
  return (
    <section className="author-page">
      <div className="cv-page-head">
        <div>
          <p className="cv-caption">
            <a {...linkTo(`/libraries/${libraryId}`)}>Library</a>
          </p>
          <h1 className="cv-page-title">{page.name}</h1>
          <p className="cv-sub">
            {[count(page.books.length, page.books[0]?.media_type), series ? `${series} ${series === 1 ? "series" : "series"}` : ""].filter(Boolean).join(" · ")}
          </p>
        </div>
      </div>
      {groups.map((g) => (
        <section key={g.series || "-"} className="cv-section">
          <div className="cv-section__head">
            <h2 className="cv-section__title">
              {g.series ? (
                <a {...linkTo(seriesHref(libraryId, g.series))}>{g.series}</a>
              ) : series ? (
                "Other books"
              ) : (
                "Books"
              )}
            </h2>
          </div>
          <div className="cv-grid">
            {g.books.map((b) => (
              <PosterCard key={b.id} title={b} onChanged={() => void load()} />
            ))}
          </div>
        </section>
      ))}
    </section>
  );
}
