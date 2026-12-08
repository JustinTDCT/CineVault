import { useRef, useState } from "react";
import type { Song } from "../api";
import { formatClock } from "../format";
import { songItem } from "../music";
import { linkTo, navigate } from "../router";
import { useAudio } from "./AudioPlayer";
import { AddToPlaylistDialog } from "./PlaylistDialogs";
import { Menu, type MenuItem } from "./TitleMenu";
import { toast } from "./Toast";

/** A song's ⋯ menu: Play next, Add to queue, Add to playlist…, Go to album
 *  and artist, and what the page adds (Remove from this playlist). */
export function SongMore({ song, extra = [] }: { song: Song; extra?: MenuItem[] }) {
  const audio = useAudio();
  const button = useRef<HTMLButtonElement>(null);
  const [at, setAt] = useState<{ x: number; y: number; above?: number } | null>(null);
  const [adding, setAdding] = useState(false);
  const item = (id: string, label: string, run: () => void): MenuItem => ({ kind: "item", id, label, run });
  const items: MenuItem[] = [
    item("next", "Play next", () => {
      audio.playNext([songItem(song)]);
      toast(`${song.name} plays next.`);
    }),
    item("queue", "Add to queue", () => {
      audio.addToQueue([songItem(song)]);
      toast(`${song.name} is in the queue.`);
    }),
    item("playlist", "Add to playlist…", () => setAdding(true)),
    { kind: "divider", id: "d1" },
    item("album", "Go to album", () => navigate(`/libraries/${song.library_id}/titles/${song.title_id}`)),
  ];
  const artist = song.artist || song.album_artist;
  if (artist) items.push(item("artist", "Go to artist", () => navigate(`/libraries/${song.library_id}/artists/${encodeURIComponent(artist)}`)));
  if (extra.length) items.push({ kind: "divider", id: "d2" }, ...extra);
  return (
    <>
      <button
        ref={button}
        type="button"
        className="song-more"
        aria-haspopup="menu"
        aria-expanded={at !== null}
        aria-label={`More for ${song.name}`}
        onClick={() => {
          const r = button.current!.getBoundingClientRect();
          setAt({ x: r.right - 200, y: r.bottom + 4, above: r.top - 4 });
        }}
      >
        ⋯
      </button>
      {at ? <Menu items={items} at={at} label={`Actions for ${song.name}`} onClose={() => setAt(null)} /> : null}
      {adding ? <AddToPlaylistDialog trackIds={[song.track_id]} what={song.name} onClose={() => setAdding(false)} /> : null}
    </>
  );
}

/** A list of songs: click one to play the list from it. */
export function SongList({
  songs,
  onPlay,
  number = "index",
  showAlbum = true,
  showArtist = true,
  showPlays = false,
  extra,
  label = "Songs",
}: {
  songs: Song[];
  onPlay: (index: number) => void;
  number?: "index" | "track" | "none";
  showAlbum?: boolean;
  showArtist?: boolean;
  showPlays?: boolean;
  extra?: (s: Song, i: number) => MenuItem[];
  label?: string;
}) {
  const audio = useAudio();
  const now = audio.queue[audio.index]?.versionId;
  return (
    <ol className="song-list" aria-label={label}>
      {songs.map((s, i) => (
        <li key={`${s.track_id}-${i}`} className={`song-row${s.version_id === now ? " is-playing" : ""}`}>
          {number !== "none" ? <span className="song-num">{s.version_id === now && audio.playing ? "♪" : number === "track" ? s.number || "" : i + 1}</span> : null}
          <button type="button" className="song-main" onClick={() => onPlay(i)} aria-label={`Play ${s.name}`}>
            <span className="song-name">{s.name}</span>
            {showArtist ? <span className="song-sub">{s.artist}</span> : null}
          </button>
          {showAlbum ? (
            <a className="song-album" {...linkTo(`/libraries/${s.library_id}/titles/${s.title_id}`)}>
              {s.album}
            </a>
          ) : null}
          {showPlays ? <span className="song-plays">{s.plays ? `${s.plays} ${s.plays === 1 ? "play" : "plays"}` : ""}</span> : null}
          <span className="song-time">{formatClock(s.seconds)}</span>
          <SongMore song={s} extra={extra?.(s, i)} />
        </li>
      ))}
    </ol>
  );
}
