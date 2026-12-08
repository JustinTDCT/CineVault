import { useCallback, useEffect, useState } from "react";
import { api, type Playlist, type PlaylistsPage as Page } from "../api";
import { ImportPlaylistDialog, NewPlaylistDialog } from "../components/PlaylistDialogs";
import { toast } from "../components/Toast";
import { songsSummary } from "../music";
import { linkTo } from "../router";

/** Four album covers in a square, or a blank one. */
export function PlaylistArt({ p, large = false }: { p: Pick<Playlist, "covers">; large?: boolean }) {
  const covers = p.covers ?? [];
  return (
    <div className={`playlist-art${large ? " playlist-art--large" : ""}${covers.length < 4 ? " is-single" : ""}`} aria-hidden="true">
      {(covers.length >= 4 ? covers.slice(0, 4) : covers.slice(0, 1)).map((c, i) => (
        <img key={i} src={c} alt="" onError={(e) => (e.currentTarget.style.visibility = "hidden")} />
      ))}
    </div>
  );
}

function whose(p: Playlist): string {
  if (p.scope === "server") return "For everyone";
  if (p.mine) return p.scope === "shared" ? "Yours, shared" : "Yours";
  return p.owner_name ? `By ${p.owner_name}` : "Shared";
}

export function PlaylistCard({ p, action }: { p: Playlist; action?: React.ReactNode }) {
  return (
    <div className="playlist-card">
      <a className="playlist-card__link" {...linkTo(`/playlists/${p.id}`)}>
        <PlaylistArt p={p} />
        <span className="playlist-card__name">{p.name}</span>
        <span className="cv-caption">
          {songsSummary(p.songs, p.seconds)} · {whose(p)}
        </span>
      </a>
      {action}
    </div>
  );
}

/** Playlists (Music spec, decision 2): the person's, those offered, and
 *  server-wide ones they hid. */
export function PlaylistsPage() {
  const [page, setPage] = useState<Page | null>(null);
  const [problem, setProblem] = useState("");
  const [dialog, setDialog] = useState<"new" | "import" | null>(null);
  const load = useCallback(() => {
    api.playlists().then(setPage, (e: Error) => setProblem(e.message));
  }, []);
  useEffect(load, [load]);

  const member = async (p: Playlist, state: "added" | "hidden" | "", done: string) => {
    try {
      await api.playlistMember(p.id, state);
      toast(done);
      load();
    } catch (e) {
      toast((e as Error).message, true);
    }
  };

  return (
    <div className="playlists-page">
      <div className="cv-page-head">
        <h1 className="cv-page-title">Playlists</h1>
        <div className="cv-actions">
          <button className="cv-btn cv-btn--primary" onClick={() => setDialog("new")}>
            New playlist
          </button>
          <button className="cv-btn" onClick={() => setDialog("import")}>
            Import M3U…
          </button>
        </div>
      </div>
      {problem ? <p className="cv-notice cv-notice--error">{problem}</p> : null}
      {!page && !problem ? <p className="cv-sub">Loading…</p> : null}
      {page && !page.playlists.length ? (
        <p className="cv-sub">No playlists yet. Make one here, or from a song's ⋯ menu (Add to playlist…), an album, an artist, or the queue (Save as playlist).</p>
      ) : null}
      {page?.playlists.length ? (
        <div className="playlist-grid">
          {page.playlists.map((p) => (
            <PlaylistCard key={p.id} p={p} />
          ))}
        </div>
      ) : null}
      {page?.offered.length ? (
        <section aria-label="Shared with you">
          <h2 className="cv-section-title">Shared with you</h2>
          <div className="playlist-grid">
            {page.offered.map((p) => (
              <PlaylistCard
                key={p.id}
                p={p}
                action={
                  <button className="cv-btn cv-btn--small" onClick={() => member(p, "added", `${p.name} is in your playlists.`)}>
                    Add
                  </button>
                }
              />
            ))}
          </div>
        </section>
      ) : null}
      {page?.hidden.length ? (
        <section aria-label="Hidden">
          <h2 className="cv-section-title">Hidden</h2>
          <div className="playlist-grid">
            {page.hidden.map((p) => (
              <PlaylistCard
                key={p.id}
                p={p}
                action={
                  <button className="cv-btn cv-btn--small" onClick={() => member(p, "", `${p.name} is back in your playlists.`)}>
                    Show
                  </button>
                }
              />
            ))}
          </div>
        </section>
      ) : null}
      {dialog === "new" ? <NewPlaylistDialog onClose={() => setDialog(null)} /> : null}
      {dialog === "import" ? <ImportPlaylistDialog onClose={() => setDialog(null)} /> : null}
    </div>
  );
}
