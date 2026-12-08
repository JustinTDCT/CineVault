import { useCallback, useEffect, useState } from "react";
import { api, type PlaylistInput, type PlaylistView, type Song } from "../api";
import { useAudio } from "../components/AudioPlayer";
import { Dialog } from "../components/Dialog";
import { SongMore } from "../components/SongList";
import { toast } from "../components/Toast";
import { formatClock } from "../format";
import { songItem, songsSummary } from "../music";
import { linkTo, navigate } from "../router";
import { useOptionalProfile } from "./AuthGate";
import { PlaylistArt } from "./PlaylistsPage";

/** One playlist: play it, reorder and remove songs, share, copy, delete. */
export function PlaylistPage({ playlistId }: { playlistId: number }) {
  const [view, setView] = useState<PlaylistView | null>(null);
  const [problem, setProblem] = useState("");
  const [editing, setEditing] = useState(false);
  const [drag, setDrag] = useState<number | null>(null);
  const [over, setOver] = useState<number | null>(null);
  const audio = useAudio();
  const load = useCallback(() => {
    api.playlist(playlistId).then(setView, (e: Error) => setProblem(e.message));
  }, [playlistId]);
  useEffect(load, [load]);

  if (problem) {
    return (
      <div className="cv-notice cv-notice--error" role="alert">
        <p>{problem}</p>
        <a className="cv-btn" {...linkTo("/playlists")}>
          All playlists
        </a>
      </div>
    );
  }
  if (!view) return <p className="cv-sub">Loading…</p>;
  const p = view.playlist;
  const playable = view.items.filter((it) => it.song);
  const songs = playable.map((it) => it.song as Song);
  const act = async (run: () => Promise<PlaylistView | unknown>, done?: string) => {
    try {
      const r = await run();
      if (r && typeof r === "object" && "playlist" in r) setView(r as PlaylistView);
      else load();
      if (done) toast(done);
    } catch (e) {
      toast((e as Error).message, true);
    }
  };
  const nowVersion = audio.queue[audio.index]?.versionId;
  const offered = !p.mine && p.scope === "shared";

  return (
    <div className="playlist-page">
      <header className="artist-hero">
        <PlaylistArt p={p} large />
        <div className="artist-intro">
          <p className="cv-caption">
            Playlist · {p.scope === "server" ? "for everyone on this server" : p.mine ? (p.scope === "shared" ? "yours, shared" : "yours") : `by ${p.owner_name || "someone"}`}
          </p>
          <h1 className="cv-page-title">{p.name}</h1>
          {p.description ? <p className="artist-bio">{p.description}</p> : null}
          <p className="cv-sub">
            {songsSummary(p.songs, p.seconds)}
            {view.unavailable ? ` · ${view.unavailable} you can't play here` : ""}
          </p>
          <div className="cv-actions">
            <button className="cv-btn cv-btn--primary" disabled={!songs.length} onClick={() => audio.play(songs.map(songItem), 0)}>
              Play
            </button>
            <button className="cv-btn" disabled={!songs.length} onClick={() => audio.play(songs.map(songItem), "random")}>
              Shuffle
            </button>
            <button
              className="cv-btn"
              disabled={!songs.length}
              onClick={() => {
                audio.addToQueue(songs.map(songItem));
                toast(`${p.name} is in the queue.`);
              }}
            >
              Add to queue
            </button>
            {p.editable ? (
              <button className="cv-btn" onClick={() => setEditing(true)}>
                Edit…
              </button>
            ) : null}
            <button className="cv-btn" onClick={() => act(async () => navigate(`/playlists/${(await api.copyPlaylist(p.id)).playlist.id}`), "Copied: it's yours to change.")}>
              Make a copy
            </button>
            {offered && !p.added ? (
              <button className="cv-btn" onClick={() => act(() => api.playlistMember(p.id, "added"), `${p.name} is in your playlists.`)}>
                Add to my playlists
              </button>
            ) : null}
            {offered && p.added ? (
              <button className="cv-btn" onClick={() => act(() => api.playlistMember(p.id, ""), `${p.name} is out of your playlists.`)}>
                Remove from my playlists
              </button>
            ) : null}
            {p.scope === "server" && !p.editable ? (
              <button className="cv-btn" onClick={() => act(() => api.playlistMember(p.id, p.hidden ? "" : "hidden"), p.hidden ? "Shown again." : "Hidden from your playlists.")}>
                {p.hidden ? "Show" : "Hide"}
              </button>
            ) : null}
            {p.editable ? (
              <button
                className="cv-btn cv-btn--danger"
                onClick={async () => {
                  if (!window.confirm(`Delete ${p.name}? The songs stay in your library.`)) return;
                  try {
                    await api.deletePlaylist(p.id);
                    toast(`${p.name} is deleted.`);
                    navigate("/playlists");
                  } catch (e) {
                    toast((e as Error).message, true);
                  }
                }}
              >
                Delete
              </button>
            ) : null}
          </div>
        </div>
      </header>

      {!view.items.length ? <p className="cv-sub">No songs yet. Add them from a song's ⋯ menu, an album or an artist.</p> : null}
      <ol className="song-list" aria-label="Songs">
        {view.items.map((it, i) => {
          const s = it.song;
          const at = playable.indexOf(it);
          return (
            <li
              key={it.id}
              className={`song-row${s && s.version_id === nowVersion ? " is-playing" : ""}${s ? "" : " is-unavailable"}${over === i && drag !== null ? " is-over" : ""}`}
              draggable={p.editable}
              onDragStart={(e) => {
                setDrag(i);
                e.dataTransfer.effectAllowed = "move";
                e.dataTransfer.setData("text/plain", String(i));
              }}
              onDragOver={(e) => {
                if (drag === null) return;
                e.preventDefault();
                setOver(i);
              }}
              onDragEnd={() => {
                setDrag(null);
                setOver(null);
              }}
              onDrop={(e) => {
                e.preventDefault();
                if (drag === null || drag === i) return;
                const ids = view.items.map((x) => x.id);
                const [moved] = ids.splice(drag, 1);
                ids.splice(i, 0, moved);
                setDrag(null);
                setOver(null);
                void act(() => api.orderPlaylist(p.id, ids));
              }}
            >
              {p.editable ? (
                <span className="queue-grip" aria-hidden="true">
                  ⋮⋮
                </span>
              ) : null}
              <span className="song-num">{i + 1}</span>
              {s ? (
                <>
                  <button type="button" className="song-main" onClick={() => audio.play(songs.map(songItem), at)} aria-label={`Play ${s.name}`}>
                    <span className="song-name">{s.name}</span>
                    <span className="song-sub">{s.artist}</span>
                  </button>
                  <a className="song-album" {...linkTo(`/libraries/${s.library_id}/titles/${s.title_id}`)}>
                    {s.album}
                  </a>
                  <span className="song-time">{formatClock(s.seconds)}</span>
                  <SongMore
                    song={s}
                    extra={
                      p.editable
                        ? [{ kind: "item", id: "remove", label: "Remove from this playlist", run: () => act(() => api.removeFromPlaylist(p.id, it.id), `${s.name} is out of ${p.name}.`) }]
                        : []
                    }
                  />
                </>
              ) : (
                <span className="song-main song-gone">A song you can't play here</span>
              )}
            </li>
          );
        })}
      </ol>
      {editing ? (
        <EditPlaylistDialog
          view={view}
          onClose={() => setEditing(false)}
          onSaved={(v) => {
            setView(v);
            setEditing(false);
          }}
        />
      ) : null}
    </div>
  );
}

/** Name, description and sharing (like a channel's). */
function EditPlaylistDialog({ view, onClose, onSaved }: { view: PlaylistView; onClose: () => void; onSaved: (v: PlaylistView) => void }) {
  const p = view.playlist;
  const who = useOptionalProfile();
  const admin = !who || who.profile.is_admin || who.profile.kind === "owner";
  const guest = who?.profile.kind === "guest";
  const [form, setForm] = useState<PlaylistInput>({ name: p.name, description: p.description, scope: p.scope, share_with: p.share_with, picks: p.picks });
  const [people, setPeople] = useState<{ id: number; name: string; kind: string }[]>([]);
  const [problem, setProblem] = useState("");
  useEffect(() => {
    api.playlistPeople().then(setPeople, () => setPeople([]));
  }, []);
  const save = async () => {
    try {
      onSaved(await api.savePlaylist(p.id, form));
      toast("Saved.");
    } catch (e) {
      setProblem((e as Error).message);
    }
  };
  const picks = new Set(form.picks ?? []);
  return (
    <Dialog
      title="Edit playlist"
      onClose={onClose}
      footer={
        <>
          <button className="cv-btn" onClick={onClose}>
            Cancel
          </button>
          <button className="cv-btn cv-btn--primary" onClick={save} disabled={!form.name.trim()}>
            Save
          </button>
        </>
      }
    >
      <div className="cv-settings-group library-editor playlist-form">
        <label className="cv-field">
          <span>Name</span>
          <input className="cv-input" value={form.name} maxLength={100} onChange={(e) => setForm({ ...form, name: e.target.value })} />
        </label>
        <label className="cv-field">
          <span>Description</span>
          <textarea className="cv-textarea" rows={2} value={form.description} maxLength={2000} onChange={(e) => setForm({ ...form, description: e.target.value })} />
        </label>
        <fieldset className="remote-set">
          <legend>Who it's for</legend>
          <label className="remote-choice remote-choice--inline">
            <input type="radio" checked={form.scope === "personal"} onChange={() => setForm({ ...form, scope: "personal" })} />
            Just me
          </label>
          {!guest ? (
            <label className="remote-choice remote-choice--inline">
              <input type="radio" checked={form.scope === "shared"} onChange={() => setForm({ ...form, scope: "shared" })} />
              Shared: others can add it or make a copy
            </label>
          ) : null}
          {admin ? (
            <label className="remote-choice remote-choice--inline">
              <input type="radio" checked={form.scope === "server"} onChange={() => setForm({ ...form, scope: "server" })} />
              Everyone on this server (each person can hide it)
            </label>
          ) : null}
          {form.scope === "shared" ? (
            <div className="playlist-share">
              <label className="remote-choice remote-choice--inline">
                <input type="radio" checked={form.share_with !== "picked"} onChange={() => setForm({ ...form, share_with: "everyone" })} />
                With everyone (not guests)
              </label>
              <label className="remote-choice remote-choice--inline">
                <input type="radio" checked={form.share_with === "picked"} onChange={() => setForm({ ...form, share_with: "picked" })} />
                With people I pick
              </label>
              {form.share_with === "picked"
                ? people.map((u) => (
                    <label key={u.id} className="remote-choice remote-choice--inline playlist-pick">
                      <input
                        type="checkbox"
                        checked={picks.has(u.id)}
                        onChange={(e) => {
                          const next = new Set(picks);
                          if (e.target.checked) next.add(u.id);
                          else next.delete(u.id);
                          setForm({ ...form, picks: [...next] });
                        }}
                      />
                      {u.name}
                      {u.kind === "guest" ? " (guest)" : ""}
                    </label>
                  ))
                : null}
            </div>
          ) : null}
        </fieldset>
        {problem ? <p className="settings-result is-problem">{problem}</p> : null}
      </div>
    </Dialog>
  );
}
