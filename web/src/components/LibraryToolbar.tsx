import { useState } from "react";
import type { Facets } from "../api";
import { SORTS, filtering, ratingOrder, toggle, withSort, type BrowseSort, type BrowseView } from "../browse";

/** Sort and filter a library: a sort menu with its direction, and a filter
 *  panel with the library's genres, age ratings and years. */
export function LibraryToolbar({
  view,
  facets,
  onChange,
  showRatings,
}: {
  view: BrowseView;
  facets?: Facets;
  onChange: (v: BrowseView) => void;
  /** Age ratings only apply to films and shows. */
  showRatings: boolean;
}) {
  const [open, setOpen] = useState(false);
  const active = filtering(view);
  const count = view.genres.length + view.ratings.length + (view.yearFrom || view.yearTo ? 1 : 0);
  const ratings = [...(facets?.ratings ?? [])].sort((a, b) => ratingOrder(a.value, b.value));
  // A filter value the library no longer has stays listed while it's on.
  const genres = [...(facets?.genres ?? [])];
  for (const g of view.genres) if (!genres.some((x) => x.value === g)) genres.push({ value: g, count: 0 });
  const year = (v: string) => {
    const n = Number(v);
    return Number.isInteger(n) && n >= 1800 && n <= 2200 ? n : 0;
  };

  return (
    <div className="library-toolbar">
      <div className="library-toolbar__row">
        <label className="library-toolbar__sort">
          <span className="cv-caption">Sort by</span>
          <select className="cv-select" value={view.sort} onChange={(e) => onChange(withSort(view, e.target.value as BrowseSort))}>
            {SORTS.map((s) => (
              <option key={s.id} value={s.id}>
                {s.label}
              </option>
            ))}
          </select>
        </label>
        <button
          type="button"
          className="cv-btn cv-btn--small"
          aria-label={view.desc ? "Descending; switch to ascending" : "Ascending; switch to descending"}
          title={view.desc ? "Descending" : "Ascending"}
          onClick={() => onChange({ ...view, desc: !view.desc, from: "" })}
        >
          {view.desc ? "↓ Descending" : "↑ Ascending"}
        </button>
        <button
          type="button"
          className={`cv-btn cv-btn--small${active ? " is-on" : ""}`}
          aria-expanded={open}
          onClick={() => setOpen(!open)}
        >
          Filters{count ? ` (${count})` : ""}
        </button>
        {active ? (
          <button type="button" className="cv-linkish" onClick={() => onChange({ ...view, genres: [], ratings: [], yearFrom: 0, yearTo: 0 })}>
            Clear filters
          </button>
        ) : null}
      </div>

      {open ? (
        <div className="library-toolbar__panel cv-panel" role="region" aria-label="Filters">
          {genres.length ? (
            <fieldset className="library-toolbar__group">
              <legend className="cv-caption">Genre (any of)</legend>
              <div className="library-toolbar__chips">
                {genres.map((g) => (
                  <button
                    key={g.value}
                    type="button"
                    className={`cv-chip${view.genres.includes(g.value) ? " cv-chip--accent" : ""}`}
                    aria-pressed={view.genres.includes(g.value)}
                    onClick={() => onChange({ ...view, genres: toggle(view.genres, g.value) })}
                  >
                    {g.value} <span className="library-toolbar__n">{g.count}</span>
                  </button>
                ))}
              </div>
            </fieldset>
          ) : null}
          {showRatings && (ratings.length || view.ratings.length) ? (
            <fieldset className="library-toolbar__group">
              <legend className="cv-caption">Age rating</legend>
              <div className="library-toolbar__chips">
                {ratings.map((r) => (
                  <button
                    key={r.value}
                    type="button"
                    className={`cv-chip${view.ratings.includes(r.value) ? " cv-chip--accent" : ""}`}
                    aria-pressed={view.ratings.includes(r.value)}
                    onClick={() => onChange({ ...view, ratings: toggle(view.ratings, r.value) })}
                  >
                    {r.value} <span className="library-toolbar__n">{r.count}</span>
                  </button>
                ))}
              </div>
            </fieldset>
          ) : null}
          {facets?.year_min ? (
            <fieldset className="library-toolbar__group">
              <legend className="cv-caption">
                Year ({facets.year_min}–{facets.year_max})
              </legend>
              <div className="library-toolbar__years">
                <input
                  className="cv-input"
                  type="number"
                  aria-label="From year"
                  placeholder={String(facets.year_min)}
                  min={1800}
                  max={2200}
                  defaultValue={view.yearFrom || ""}
                  onBlur={(e) => onChange({ ...view, yearFrom: year(e.target.value) })}
                  onKeyDown={(e) => e.key === "Enter" && onChange({ ...view, yearFrom: year((e.target as HTMLInputElement).value) })}
                />
                <span>to</span>
                <input
                  className="cv-input"
                  type="number"
                  aria-label="To year"
                  placeholder={String(facets.year_max)}
                  min={1800}
                  max={2200}
                  defaultValue={view.yearTo || ""}
                  onBlur={(e) => onChange({ ...view, yearTo: year(e.target.value) })}
                  onKeyDown={(e) => e.key === "Enter" && onChange({ ...view, yearTo: year((e.target as HTMLInputElement).value) })}
                />
              </div>
            </fieldset>
          ) : null}
          {!genres.length && !(showRatings && ratings.length) && !facets?.year_min ? (
            <p className="cv-caption">Nothing to filter by yet: titles get genres, years and age ratings when they're matched.</p>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}
