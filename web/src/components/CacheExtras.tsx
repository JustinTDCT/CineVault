import type { ArtImage, CacheExtra, Score } from "../api";

/** Rating sites as people know them, in the order shown. */
const SITES: Record<string, string> = {
  imdb: "IMDb",
  rotten_tomatoes: "Rotten Tomatoes",
  rotten_tomatoes_audience: "RT audience",
  metacritic: "Metacritic",
  metacritic_user: "Metacritic users",
  letterboxd: "Letterboxd",
  trakt: "Trakt",
  tmdb: "TMDb",
  rogerebert: "RogerEbert.com",
  myanimelist: "MyAnimeList",
};

/** "IMDb 8.4", "Rotten Tomatoes 97%", "Letterboxd 4.1/5". */
export function scoreLabel(s: Score): string {
  const site = SITES[s.source] ?? s.source;
  if (s.max === 100) return `${site} ${Math.round(s.value)}%`;
  if (s.max === 10) return `${site} ${s.value.toFixed(1)}`;
  return `${site} ${Number.isInteger(s.value) ? s.value : s.value.toFixed(1)}/${s.max}`;
}

/** The title's clear logo: English or text-free first, best liked. */
export function pickLogo(extra?: CacheExtra): ArtImage | undefined {
  const logos = (extra?.artwork?.images ?? []).filter((i) => i.kind === "logo");
  return logos.find((i) => i.lang === "en") ?? logos.find((i) => !i.lang) ?? logos[0];
}

/** Ratings and the facts only a subscriber's cache record carries. */
export function CacheExtras({ extra }: { extra?: CacheExtra }) {
  if (!extra) return null;
  const scores = extra.ratings?.scores ?? [];
  const show = [extra.network, extra.status].filter(Boolean).join(" · ");
  return (
    <>
      {scores.length ? (
        <ul className="title-ratings" aria-label="Ratings">
          {scores.map((s) => (
            <li key={s.source} className="cv-chip" title={s.votes ? `${s.votes.toLocaleString()} votes` : undefined}>
              {scoreLabel(s)}
            </li>
          ))}
        </ul>
      ) : null}
      {show ? <p className="cv-caption title-network">{show}</p> : null}
      {extra.awards ? <p className="cv-caption title-awards">{extra.awards}</p> : null}
    </>
  );
}
