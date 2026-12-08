import { useCallback, useEffect, useState } from "react";
import { api, type Song, type SongSort } from "../api";
import { useAudio } from "../components/AudioPlayer";
import { SongList } from "../components/SongList";
import { toast } from "../components/Toast";
import { songItem } from "../music";

const SORTS: { id: SongSort; label: string; desc?: boolean }[] = [
  { id: "name", label: "Name" },
  { id: "artist", label: "Artist" },
  { id: "album", label: "Album" },
  { id: "year", label: "Year", desc: true },
  { id: "added", label: "Date added", desc: true },
  { id: "length", label: "Length" },
  { id: "plays", label: "Your plays", desc: true },
];
const PAGE = 200;

/** Every song in a music library (Music spec, decision 7). */
export function SongsView({ libraryId }: { libraryId: number }) {
  const [sort, setSort] = useState<SongSort>("name");
  const [desc, setDesc] = useState(false);
  const [q, setQ] = useState("");
  const [query, setQuery] = useState("");
  const [songs, setSongs] = useState<Song[] | null>(null);
  const [total, setTotal] = useState(0);
  const [problem, setProblem] = useState("");
  const audio = useAudio();

  // The search waits for typing to stop.
  useEffect(() => {
    const t = window.setTimeout(() => setQuery(q.trim()), 300);
    return () => window.clearTimeout(t);
  }, [q]);

  const load = useCallback(
    (offset: number) => {
      api.songs(libraryId, { sort, desc, q: query, offset, limit: PAGE }).then(
        (p) => {
          setSongs((old) => (offset ? [...(old ?? []), ...p.songs] : p.songs));
          setTotal(p.total);
          setProblem("");
        },
        (e: Error) => setProblem(e.message),
      );
    },
    [libraryId, sort, desc, query],
  );
  useEffect(() => load(0), [load]);

  // Play and Shuffle take everything listed, not only what's loaded.
  const everything = async (random: boolean) => {
    if (songs && songs.length >= total && !random) return songs;
    const p = await api.songs(libraryId, random && !query ? { sort: "random", limit: 500 } : { sort, desc, q: query, limit: 1000 });
    return p.songs;
  };
  const start = async (random: boolean) => {
    try {
      const all = await everything(random);
      if (!all.length) return;
      audio.play(all.map(songItem), random ? "random" : 0);
    } catch (e) {
      toast((e as Error).message, true);
    }
  };

  return (
    <section className="songs-view" aria-label="Songs">
      <div className="songs-toolbar">
        <input className="cv-input songs-search" type="search" placeholder="Search songs, artists, albums" value={q} onChange={(e) => setQ(e.target.value)} aria-label="Search songs" />
        <label className="songs-sort">
          <span className="cv-caption">Sort by</span>
          <select
            className="cv-select"
            value={sort}
            onChange={(e) => {
              const s = SORTS.find((x) => x.id === e.target.value)!;
              setSort(s.id);
              setDesc(!!s.desc);
            }}
          >
            {SORTS.map((s) => (
              <option key={s.id} value={s.id}>
                {s.label}
              </option>
            ))}
          </select>
        </label>
        <button type="button" className="cv-btn cv-btn--small" onClick={() => setDesc((d) => !d)} aria-label={desc ? "Descending; change" : "Ascending; change"}>
          {desc ? "↓" : "↑"}
        </button>
        <span className="cv-caption songs-count">
          {total} {total === 1 ? "song" : "songs"}
        </span>
        <button type="button" className="cv-btn cv-btn--primary" disabled={!total} onClick={() => start(false)}>
          Play
        </button>
        <button type="button" className="cv-btn" disabled={!total} onClick={() => start(true)} title={query ? "Shuffle what's listed" : "Shuffle up to 500 songs at random"}>
          Shuffle
        </button>
      </div>
      {problem ? <p className="cv-notice cv-notice--error">{problem}</p> : null}
      {songs === null ? <p className="cv-sub">Loading songs…</p> : null}
      {songs && !songs.length ? <p className="cv-sub">{query ? "No songs match." : "No songs here yet."}</p> : null}
      {songs?.length ? <SongList songs={songs} showPlays={sort === "plays"} onPlay={(i) => audio.play(songs.map(songItem), i)} /> : null}
      {songs && songs.length < total ? (
        <div className="cv-actions">
          <button type="button" className="cv-btn" onClick={() => load(songs.length)}>
            Show more ({total - songs.length} left)
          </button>
        </div>
      ) : null}
    </section>
  );
}
