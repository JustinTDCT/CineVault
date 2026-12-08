import { useCallback, useEffect, useState } from "react";
import { api, type ArtistPageData, type Title } from "../api";
import { useAudio } from "../components/AudioPlayer";
import { AddToPlaylistDialog } from "../components/PlaylistDialogs";
import { PosterCard } from "../components/PosterCard";
import { SongList } from "../components/SongList";
import { toast } from "../components/Toast";
import { coverUrl } from "../format";
import { songItem, songsSummary } from "../music";
import { linkTo } from "../router";

/** An artist's page (Music spec, decision 1): photo and bio, their albums
 *  by kind, what they appear on, and the person's most played. */
export function ArtistPage({ libraryId, name }: { libraryId: number; name: string }) {
  const [page, setPage] = useState<ArtistPageData | null>(null);
  const [problem, setProblem] = useState("");
  const [adding, setAdding] = useState<number[] | null>(null);
  const [polls, setPolls] = useState(0);
  const audio = useAudio();

  const load = useCallback(() => {
    api.artist(libraryId, name).then(setPage, (e: Error) => setProblem(e.message));
  }, [libraryId, name]);
  useEffect(load, [load]);
  // While the photo, bio and album types are being looked up, look again.
  useEffect(() => {
    if (!page?.looking_up || polls > 12) return;
    const t = window.setTimeout(() => {
      setPolls((n) => n + 1);
      load();
    }, 3000);
    return () => window.clearTimeout(t);
  }, [page, polls, load]);

  if (problem) {
    return (
      <div className="cv-notice cv-notice--error" role="alert">
        <p>{problem}</p>
        <a className="cv-btn" {...linkTo(`/libraries/${libraryId}`)}>
          Back to the library
        </a>
      </div>
    );
  }
  if (!page) return <p className="cv-sub">Loading…</p>;

  const allSongs = async () => (await api.songs(libraryId, { artist: page.name, sort: "year", limit: 1000 })).songs;
  const run = async (what: "play" | "shuffle" | "queue" | "playlist") => {
    try {
      const songs = await allSongs();
      if (!songs.length) return toast("No songs you can play here.", true);
      if (what === "playlist") return setAdding(songs.map((s) => s.track_id));
      const items = songs.map(songItem);
      if (what === "queue") {
        audio.addToQueue(items);
        toast(`${songs.length} songs by ${page.name} are in the queue.`);
      } else audio.play(items, what === "shuffle" ? "random" : 0);
    } catch (e) {
      toast((e as Error).message, true);
    }
  };
  const albums = page.sections.reduce((n, s) => n + s.albums.length, 0);
  const covers = page.sections.flatMap((s) => s.albums).slice(0, 4);
  const coverOf = (t: Title) => t.poster_url || coverUrl(t);

  return (
    <div className="artist-page">
      <header className="artist-hero">
        {page.photo_url ? (
          <img className="artist-photo" src={page.photo_url} alt="" />
        ) : (
          <div className="artist-photo artist-mosaic" aria-hidden="true">
            {covers.map((t) => (coverOf(t) ? <img key={t.id} src={coverOf(t)} alt="" onError={(e) => (e.currentTarget.style.visibility = "hidden")} /> : <span key={t.id} />))}
          </div>
        )}
        <div className="artist-intro">
          <p className="cv-caption">Artist</p>
          <h1 className="cv-page-title">{page.name}</h1>
          <p className="cv-sub">
            {albums} {albums === 1 ? "album" : "albums"} · {songsSummary(page.songs, 0)}
            {page.looking_up ? " · looking up their photo and bio…" : ""}
          </p>
          {page.bio ? (
            <div className="artist-bio">
              <p>{page.bio}</p>
              {page.bio_url ? (
                <a className="cv-caption" href={page.bio_url} target="_blank" rel="noreferrer">
                  From Wikipedia
                </a>
              ) : null}
            </div>
          ) : null}
          <div className="cv-actions">
            <button className="cv-btn cv-btn--primary" onClick={() => run("play")}>
              Play all
            </button>
            <button className="cv-btn" onClick={() => run("shuffle")}>
              Shuffle
            </button>
            <button className="cv-btn" onClick={() => run("queue")}>
              Add to queue
            </button>
            <button className="cv-btn" onClick={() => run("playlist")}>
              Add to playlist…
            </button>
          </div>
        </div>
      </header>

      {page.most_played.length ? (
        <section className="artist-section" aria-label="Your most played">
          <h2 className="cv-section-title">Your most played</h2>
          <SongList songs={page.most_played} showArtist={false} showPlays onPlay={(i) => audio.play(page.most_played.map(songItem), i)} label="Your most played" />
        </section>
      ) : null}

      {page.sections.map((s) => (
        <section key={s.id} className="artist-section" aria-label={s.label}>
          <h2 className="cv-section-title">{s.label}</h2>
          <div className="cv-grid">
            {s.albums.map((t) => (
              <PosterCard key={t.id} title={t} onChanged={load} />
            ))}
          </div>
        </section>
      ))}

      {page.appears_on.length ? (
        <section className="artist-section" aria-label="Appears on">
          <h2 className="cv-section-title">Appears on</h2>
          <div className="cv-grid">
            {page.appears_on.map((t) => (
              <PosterCard key={t.id} title={t} caption={t.artist} onChanged={load} />
            ))}
          </div>
        </section>
      ) : null}
      {adding ? <AddToPlaylistDialog trackIds={adding} what={`${adding.length} songs by ${page.name}`} onClose={() => setAdding(null)} /> : null}
    </div>
  );
}
