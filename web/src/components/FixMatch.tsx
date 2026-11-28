import { useEffect, useRef, useState, type FormEvent } from "react";
import { api, type MatchCandidate, type MatchSearch, type Title } from "../api";
import { fieldLabel, sized } from "../format";
import { Dialog } from "./Dialog";
import { toast } from "./Toast";

/** The first file of a title, for the dialog's "Location" line. */
export function titleLocation(t: Title): string {
  for (const e of t.editions) for (const v of e.versions) if (v.path) return v.path;
  return "";
}

/** Whether the search form asks for an artist or author too. */
export function searchesByArtist(mediaType: string): boolean {
  return ["musicvideo", "music", "book", "audiobook"].includes(mediaType);
}

/**
 * Fix Match, as in Plex: the title's source searched by its name (and
 * artist or author) and year, which a person can change, and a list of what
 * it found. Choosing one matches the title to it; fields edited by hand
 * keep their values.
 */
export function FixMatchDialog({ title, onClose, onMatched }: { title: Title; onClose: () => void; onMatched: () => void }) {
  const [name, setName] = useState(title.name);
  const [artist, setArtist] = useState(title.artist ?? "");
  const [year, setYear] = useState(title.year ? String(title.year) : "");
  const [result, setResult] = useState<MatchSearch | null>(null);
  const [searching, setSearching] = useState(false);
  const [choosing, setChoosing] = useState("");
  const [error, setError] = useState("");
  const [showOptions, setShowOptions] = useState(false);
  const searched = useRef({ name: title.name, artist: title.artist ?? "", year: title.year ?? 0 });
  const byArtist = searchesByArtist(title.media_type);

  async function search(q?: { name: string; artist: string; year: string }) {
    setSearching(true);
    setError("");
    try {
      const r = await api.matchSearch(title.id, q);
      searched.current = { name: r.name, artist: r.artist, year: r.year };
      setResult(r);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setSearching(false);
    }
  }

  useEffect(() => {
    // The title's own name and year first, as Plex's Auto Match does.
    search();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  function submit(e: FormEvent) {
    e.preventDefault();
    if (!name.trim()) {
      setError("Enter a name to search for.");
      return;
    }
    if (year.trim() && !/^\d{4}$/.test(year.trim())) {
      setError("The year is four digits, or empty for any year.");
      return;
    }
    search({ name: name.trim(), artist: byArtist ? artist.trim() : "", year: year.trim() });
  }

  async function choose(c: MatchCandidate) {
    setChoosing(c.id);
    setError("");
    try {
      await api.applyMatch(title.id, c.id, searched.current);
      toast(`${title.name} is matched to ${c.title}${c.year ? ` (${c.year})` : ""} on ${result?.source ?? "its source"}.`);
      onMatched();
      onClose();
    } catch (e) {
      setError((e as Error).message);
      setChoosing("");
    }
  }

  const location = titleLocation(title);
  return (
    <Dialog
      title="Fix match"
      wide
      onClose={onClose}
      subtitle={location ? <span className="fix-location" title={location}>Location: {location}</span> : undefined}
      footer={
        <button type="button" className="cv-btn" onClick={onClose}>
          Cancel
        </button>
      }
    >
      <div className="fix-tabs" role="tablist">
        <button type="button" role="tab" aria-selected={!showOptions} className={`fix-tab${!showOptions ? " is-current" : ""}`} onClick={() => setShowOptions(false)}>
          Results{result ? ` from ${result.source}` : ""}
        </button>
        <button type="button" role="tab" aria-selected={showOptions} className={`fix-tab${showOptions ? " is-current" : ""}`} onClick={() => setShowOptions(true)}>
          Search options
        </button>
      </div>

      {showOptions ? (
        <form className="fix-form" onSubmit={(e) => {
          submit(e);
          setShowOptions(false);
        }}>
          <label className="fix-field">
            <span>{fieldLabel("name", title.media_type)}</span>
            <input value={name} onChange={(e) => setName(e.target.value)} autoFocus />
          </label>
          {byArtist ? (
            <label className="fix-field">
              <span>{fieldLabel("artist", title.media_type)}</span>
              <input value={artist} onChange={(e) => setArtist(e.target.value)} />
            </label>
          ) : null}
          <label className="fix-field fix-field--year">
            <span>Year</span>
            <input value={year} inputMode="numeric" placeholder="Any" onChange={(e) => setYear(e.target.value)} />
          </label>
          <div className="fix-form__go">
            <button className="cv-btn cv-btn--primary" type="submit" disabled={searching}>
              {searching ? "Searching…" : "Search"}
            </button>
          </div>
        </form>
      ) : null}

      {title.locked ? (
        <p className="cv-notice cv-notice--warn">This title is locked. Unlock it to change its match.</p>
      ) : null}
      {error ? (
        <p className="cv-notice cv-notice--error" role="alert">
          {error}
        </p>
      ) : null}

      {!showOptions ? (
        searching && !result ? (
          <p className="cv-sub">Searching…</p>
        ) : result && result.candidates.length === 0 ? (
          <p className="cv-sub">
            {result.source} has nothing for “{result.name}”{result.year ? ` in ${result.year}` : ""}. Try Search options with another name
            {result.year ? " or no year" : ""}.
          </p>
        ) : result ? (
          <ul className={`fix-results${searching ? " is-busy" : ""}`} aria-label={`Results from ${result.source}`}>
            {result.candidates.map((c) => (
              <li key={c.id}>
                <button type="button" className={`fix-result${c.current ? " is-current" : ""}`} disabled={!!choosing || !!title.locked} onClick={() => choose(c)}>
                  <span className="fix-result__text">
                    <span className="fix-result__title">
                      {c.title}
                      {c.current ? <span className="fix-result__badge">Current match</span> : null}
                    </span>
                    {c.subtitle ? <span className="fix-result__sub">{c.subtitle}</span> : null}
                    {c.overview ? <span className="fix-result__overview">{c.overview}</span> : null}
                    {choosing === c.id ? <span className="fix-result__sub">Matching…</span> : null}
                  </span>
                  <span className="fix-result__year">{c.year || ""}</span>
                  <CandidateArt candidate={c} wide={title.media_type === "musicvideo"} />
                </button>
              </li>
            ))}
          </ul>
        ) : null
      ) : null}
    </Dialog>
  );
}

function CandidateArt({ candidate, wide }: { candidate: MatchCandidate; wide: boolean }) {
  const [failed, setFailed] = useState(false);
  if (wide) return null; // recordings have no art
  if (!candidate.poster_url || failed) return <span className="fix-result__art fix-result__art--none" aria-hidden="true" />;
  return (
    <img className="fix-result__art" src={sized(candidate.poster_url, 185)} alt="" loading="lazy" referrerPolicy="no-referrer" onError={() => setFailed(true)} />
  );
}
