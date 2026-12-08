import { useEffect, useState } from "react";
import { api, type Playlist } from "../api";
import { navigate } from "../router";
import { Dialog } from "./Dialog";
import { toast } from "./Toast";

/** A new playlist, with songs to start with. */
export function NewPlaylistDialog({
  trackIds = [],
  what,
  onClose,
  onMade,
}: {
  trackIds?: number[];
  what?: string;
  onClose: () => void;
  onMade?: (p: Playlist) => void;
}) {
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");
  const make = async () => {
    setBusy(true);
    try {
      const v = await api.createPlaylist({ name, description, track_ids: trackIds });
      toast(trackIds.length ? `Made ${v.playlist.name} with ${v.playlist.songs} ${v.playlist.songs === 1 ? "song" : "songs"}.` : `Made ${v.playlist.name}.`);
      onClose();
      if (onMade) onMade(v.playlist);
      else navigate(`/playlists/${v.playlist.id}`);
    } catch (e) {
      setProblem((e as Error).message);
      setBusy(false);
    }
  };
  return (
    <Dialog
      title="New playlist"
      subtitle={what}
      onClose={onClose}
      footer={
        <>
          <button className="cv-btn" onClick={onClose}>
            Cancel
          </button>
          <button className="cv-btn cv-btn--primary" onClick={make} disabled={busy || !name.trim()}>
            Make playlist
          </button>
        </>
      }
    >
      <form
        className="cv-settings-group library-editor playlist-form"
        onSubmit={(e) => {
          e.preventDefault();
          if (name.trim()) void make();
        }}
      >
        <label className="cv-field">
          <span>Name</span>
          <input className="cv-input" value={name} maxLength={100} onChange={(e) => setName(e.target.value)} placeholder="Road trip" />
        </label>
        <label className="cv-field">
          <span>Description (optional)</span>
          <textarea className="cv-textarea" rows={2} value={description} maxLength={2000} onChange={(e) => setDescription(e.target.value)} />
        </label>
        <p className="cv-caption">It's yours alone until you share it from its page.</p>
        {problem ? <p className="settings-result is-problem">{problem}</p> : null}
      </form>
    </Dialog>
  );
}

/** Add songs to one of the person's playlists, or a new one. */
export function AddToPlaylistDialog({ trackIds, what, onClose }: { trackIds: number[]; what: string; onClose: () => void }) {
  const [list, setList] = useState<Playlist[] | null>(null);
  const [chosen, setChosen] = useState("");
  const [making, setMaking] = useState(false);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");
  useEffect(() => {
    api.playlists().then(
      (p) => {
        const mine = p.playlists.filter((x) => x.editable);
        setList(mine);
        setChosen(mine.length ? String(mine[0].id) : "");
        setMaking(mine.length === 0);
      },
      (e) => setProblem((e as Error).message),
    );
  }, []);
  if (making) return <NewPlaylistDialog trackIds={trackIds} what={what} onClose={onClose} onMade={() => {}} />;
  const add = async () => {
    setBusy(true);
    try {
      const v = await api.addToPlaylist(Number(chosen), trackIds);
      toast(`Added ${what} to ${v.playlist.name}.`);
      onClose();
    } catch (e) {
      setProblem((e as Error).message);
      setBusy(false);
    }
  };
  return (
    <Dialog
      title="Add to playlist"
      subtitle={what}
      onClose={onClose}
      footer={
        <>
          <button className="cv-btn" onClick={() => setMaking(true)}>
            New playlist…
          </button>
          <button className="cv-btn" onClick={onClose}>
            Cancel
          </button>
          <button className="cv-btn cv-btn--primary" onClick={add} disabled={busy || !chosen}>
            Add
          </button>
        </>
      }
    >
      <div className="cv-settings-group library-editor">
        {list === null && !problem ? <p className="cv-caption">Loading…</p> : null}
        {list?.length ? (
          <label className="cv-field">
            <span>Playlist</span>
            <select className="cv-select" aria-label="Playlist" value={chosen} onChange={(e) => setChosen(e.target.value)}>
              {list.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name} ({p.songs})
                </option>
              ))}
            </select>
          </label>
        ) : null}
        {problem ? <p className="settings-result is-problem">{problem}</p> : null}
      </div>
    </Dialog>
  );
}

/** Import an M3U playlist from a file. */
export function ImportPlaylistDialog({ onClose }: { onClose: () => void }) {
  const [name, setName] = useState("");
  const [text, setText] = useState("");
  const [file, setFile] = useState("");
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");
  const [missed, setMissed] = useState<string[] | null>(null);
  const [made, setMade] = useState<number | null>(null);
  const run = async () => {
    setBusy(true);
    setProblem("");
    try {
      const r = await api.importPlaylist(name, text);
      toast(`Made ${r.playlist.name}: ${r.matched} ${r.matched === 1 ? "song" : "songs"} found${r.missed.length ? `, ${r.missed.length} not` : ""}.`);
      if (r.missed.length) {
        setMissed(r.missed);
        setMade(r.playlist.id);
        setBusy(false);
      } else {
        onClose();
        navigate(`/playlists/${r.playlist.id}`);
      }
    } catch (e) {
      setProblem((e as Error).message);
      setBusy(false);
    }
  };
  if (missed && made) {
    return (
      <Dialog
        title="Not found"
        subtitle={`${missed.length} ${missed.length === 1 ? "song isn't" : "songs aren't"} in your music libraries`}
        onClose={onClose}
        footer={
          <button
            className="cv-btn cv-btn--primary"
            onClick={() => {
              onClose();
              navigate(`/playlists/${made}`);
            }}
          >
            Open the playlist
          </button>
        }
      >
        <ul className="import-missed">
          {missed.slice(0, 200).map((m, i) => (
            <li key={i}>{m}</li>
          ))}
        </ul>
      </Dialog>
    );
  }
  return (
    <Dialog
      title="Import a playlist"
      subtitle="An M3U or M3U8 file"
      onClose={onClose}
      footer={
        <>
          <button className="cv-btn" onClick={onClose}>
            Cancel
          </button>
          <button className="cv-btn cv-btn--primary" onClick={run} disabled={busy || !name.trim() || !text}>
            {busy ? "Importing…" : "Import"}
          </button>
        </>
      }
    >
      <div className="cv-settings-group library-editor playlist-form">
        <label className="cv-field">
          <span>File</span>
          <input
            type="file"
            accept=".m3u,.m3u8,audio/x-mpegurl,audio/mpegurl"
            onChange={async (e) => {
              const f = e.target.files?.[0];
              if (!f) return;
              setFile(f.name);
              setText(await f.text());
              if (!name.trim()) setName(f.name.replace(/\.m3u8?$/i, ""));
            }}
          />
        </label>
        <label className="cv-field">
          <span>Name</span>
          <input className="cv-input" value={name} maxLength={100} onChange={(e) => setName(e.target.value)} />
        </label>
        <p className="cv-caption">
          {file ? `${file}: ` : ""}Songs are found by their file's path, then by file name, then by artist and title.
        </p>
        {problem ? <p className="settings-result is-problem">{problem}</p> : null}
      </div>
    </Dialog>
  );
}
