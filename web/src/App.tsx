import { useCallback, useEffect, useState } from "react";
import { api, type ChannelsList, type Library, type UpdateStatus } from "./api";
import { linkTo, navigate, useRoute } from "./router";
import { HomePage } from "./pages/HomePage";
import { LibraryPage } from "./pages/LibraryPage";
import { PicturesView } from "./components/PicturesView";
import { TitlePage } from "./pages/TitlePage";
import { SetupPage } from "./pages/SetupPage";
import { SettingsPage } from "./pages/SettingsPage";
import { CollectionPage, CollectionsPage } from "./pages/CollectionsPage";
import { AudioProvider } from "./components/AudioPlayer";
import { Icon } from "./components/Icon";
import { Toaster } from "./components/Toast";
import { LibrariesContext } from "./components/Overlays";
import { JobsProvider, useJobs } from "./components/Jobs";
import { isActive, jobLine } from "./jobs";
import { Avatar, useOptionalProfile } from "./pages/AuthGate";
import { WatchlistPage } from "./pages/WatchlistPage";
import { ArtistPage } from "./pages/ArtistPage";
import { PlaylistsPage } from "./pages/PlaylistsPage";
import { PlaylistPage } from "./pages/PlaylistPage";
import { EventPage } from "./pages/EventPage";
import { AuthorPage, SeriesPage } from "./pages/BookSeriesPage";
import { HistoryPage } from "./components/PlayHistory";
import { ChannelPage } from "./pages/ChannelPage";
import { ChannelEditor } from "./pages/ChannelEditor";
import { GuidePage } from "./pages/GuidePage";
import { ChannelsContext, navOpenKey, readNavOpen, storeNavOpen } from "./channels";

export function App() {
  const route = useRoute();

  const who = useOptionalProfile();
  // Channels (subscribers): read at start and after any change.
  const [channelList, setChannelList] = useState<ChannelsList | null>(null);
  const loadChannels = useCallback(() => {
    api.channels().then(setChannelList, () => setChannelList(null));
  }, []);
  useEffect(loadChannels, [loadChannels, who?.profile.id]);
  // The Channels group's pinned channels, folded or not (per profile, this browser).
  const [channelsOpen, setChannelsOpen] = useState(() => readNavOpen(navOpenKey(who?.profile.id)));
  useEffect(() => setChannelsOpen(readNavOpen(navOpenKey(who?.profile.id))), [who?.profile.id]);
  // Without accounts (tests) everything shows, as before.
  const admin = !who || who.profile.is_admin;
  const [libraries, setLibraries] = useState<Library[] | null>(null);
  const [error, setError] = useState("");

  const loadLibraries = useCallback(async () => {
    try {
      setLibraries(await api.libraries());
      setError("");
    } catch (e) {
      setError((e as Error).message);
    }
  }, []);

  useEffect(() => {
    loadLibraries();
  }, [loadLibraries]);

  // With no libraries yet, Home is setup (for an admin; others can't add one).
  useEffect(() => {
    if (admin && route.page === "home" && libraries !== null && libraries.length === 0) navigate("/setup", true);
  }, [route, libraries, admin]);

  const currentLibraryId =
    route.page === "library" || route.page === "title" || route.page === "artist" || route.page === "event" || route.page === "series" || route.page === "author"
      ? route.libraryId
      : null;
  const sub = (p: { className: string }) => ({ ...p, className: `${p.className} cv-nav-sub` });
  const current = (yes: boolean) => (yes ? { "aria-current": "page" as const, className: "cv-nav-item is-current" } : { className: "cv-nav-item" });

  return (
    <AudioProvider>
      <JobsProvider>
      <LibrariesContext.Provider value={libraries}>
      <ChannelsContext.Provider value={{ list: channelList, reload: loadChannels }}>
      <div className="cv-app">
        <nav className="cv-sidebar" aria-label="Main">
          <a className="cv-brand" {...linkTo("/")}>
            CINE<span className="cv-wordmark-bar" aria-hidden="true"></span>VAULT
          </a>
          <a {...linkTo("/")} {...current(route.page === "home")}>
            <Icon name="home" />
            Home
          </a>
          <a {...linkTo("/collections")} {...current(route.page === "collections" || route.page === "collection")}>
            <Icon name="collection" />
            Collections
          </a>
          <a {...linkTo("/watchlist")} {...current(route.page === "watchlist")}>
            <Icon name="watchlist" />
            Watchlist
          </a>
          <a {...linkTo("/playlists")} {...current(route.page === "playlists" || route.page === "playlist")}>
            <Icon name="playlist" />
            Playlists
          </a>
          <a {...linkTo("/history")} {...current(route.page === "history")}>
            <Icon name="history" />
            History
          </a>
          {channelList?.subscribed ? (
            <>
              <div className="cv-nav-group">
                <a {...linkTo("/guide")} {...current(route.page === "guide")}>
                  <Icon name="channels" />
                  Channels
                </a>
                {channelList.channels.some((c) => c.pinned) ? (
                  <button
                    type="button"
                    className={`cv-nav-toggle${channelsOpen ? " is-open" : ""}`}
                    aria-expanded={channelsOpen}
                    aria-label={channelsOpen ? "Hide pinned channels" : "Show pinned channels"}
                    title={channelsOpen ? "Hide pinned channels" : "Show pinned channels"}
                    onClick={() => {
                      storeNavOpen(navOpenKey(who?.profile.id), !channelsOpen);
                      setChannelsOpen(!channelsOpen);
                    }}
                  >
                    <Icon name="chevron" />
                  </button>
                ) : null}
              </div>
              {channelsOpen
                ? channelList.channels
                    .filter((c) => c.pinned)
                    .map((c) => (
                      <a key={c.id} {...linkTo(`/channels/${c.id}`)} {...sub(current(route.page === "channel" && route.channelId === c.id))}>
                        <span className="cv-nav-number">{c.number}</span>
                        {c.name}
                      </a>
                    ))
                : null}
            </>
          ) : null}
          {libraries?.length ? <div className="cv-nav-label">Libraries</div> : null}
          {libraries?.map((l) => (
            <a key={l.id} {...linkTo(`/libraries/${l.id}`)} {...current(l.id === currentLibraryId)}>
              <Icon name={l.media_type} />
              {l.name}
              <NavBusy libraryId={l.id} />
            </a>
          ))}
          {admin ? (
            <a {...linkTo("/setup")} {...current(route.page === "setup")}>
              <Icon name="plus" />
              <span className="cv-nav-add">Add library</span>
            </a>
          ) : null}
          <div className="cv-sidebar__spacer" />
          <BuildVersion admin={admin} />
          {who?.profile.kind !== "child" ? (
            <a {...linkTo(admin ? "/settings" : "/settings/account")} {...current(route.page === "settings")}>
              <Icon name="settings" />
              Settings
            </a>
          ) : null}
          {who ? (
            <div className="profile-chip">
              <Avatar name={who.profile.name} id={who.profile.id} size="small" />
              <span className="profile-chip__name">{who.profile.name}</span>
              <button type="button" className="cv-btn cv-btn--icon cv-btn--small" title="Switch profile" aria-label="Switch profile" onClick={who.switchProfile}>
                <Icon name="switch" />
              </button>
            </div>
          ) : null}
        </nav>

        <main className="cv-main">
          {error ? (
            <div className="content-error">
              <div className="cv-notice cv-notice--error" role="alert">
                <p>{error}</p>
                <button className="cv-btn" onClick={loadLibraries}>
                  Try again
                </button>
              </div>
            </div>
          ) : route.page === "home" ? (
            <HomePage libraries={libraries} />
          ) : route.page === "setup" && !admin ? (
            <div className="cv-page">
              <div className="cv-notice">
                <p>Only an admin can add libraries.</p>
              </div>
            </div>
          ) : route.page === "setup" ? (
            <div className="cv-page">
              <SetupPage
                hasLibraries={(libraries?.length ?? 0) > 0}
                onCreated={async (lib) => {
                  await loadLibraries();
                  navigate(`/libraries/${lib.id}?scan=1`);
                }}
              />
            </div>
          ) : route.page === "settings" ? (
            <div className="cv-page">
              <SettingsPage section={route.section} libraries={libraries} onLibrariesChanged={loadLibraries} />
            </div>
          ) : route.page === "library" && libraries?.find((l) => l.id === route.libraryId)?.media_type === "picture" ? (
            <div className="cv-page">
              <PicturesView key={route.libraryId} library={libraries.find((l) => l.id === route.libraryId)!} />
            </div>
          ) : route.page === "library" ? (
            <div className="cv-page">
              <LibraryPage
                key={route.libraryId}
                library={libraries?.find((l) => l.id === route.libraryId)}
                libraryId={route.libraryId}
                onLibraryChanged={loadLibraries}
              />
            </div>
          ) : route.page === "collections" ? (
            <div className="cv-page">
              <CollectionsPage />
            </div>
          ) : route.page === "collection" ? (
            <div className="cv-page">
              <CollectionPage key={route.collectionId} collectionId={route.collectionId} />
            </div>
          ) : route.page === "watchlist" ? (
            <div className="cv-page">
              <WatchlistPage />
            </div>
          ) : route.page === "guide" && channelList?.subscribed ? (
            <div className="cv-page">
              <GuidePage />
            </div>
          ) : route.page === "channel" && channelList?.subscribed ? (
            <div className="cv-page">
              <ChannelPage key={route.channelId + location.search} channelId={route.channelId} />
            </div>
          ) : route.page === "channelEdit" && channelList?.subscribed ? (
            <div className="cv-page">
              <ChannelEditor key={route.channelId} channelId={route.channelId} />
            </div>
          ) : route.page === "artist" ? (
            <div className="cv-page">
              <ArtistPage key={`${route.libraryId}-${route.name}`} libraryId={route.libraryId} name={route.name} />
            </div>
          ) : route.page === "series" ? (
            <div className="cv-page">
              <SeriesPage key={`${route.libraryId}-${route.name}`} libraryId={route.libraryId} name={route.name} />
            </div>
          ) : route.page === "author" ? (
            <div className="cv-page">
              <AuthorPage key={`${route.libraryId}-${route.name}`} libraryId={route.libraryId} name={route.name} />
            </div>
          ) : route.page === "event" ? (
            <div className="cv-page">
              <EventPage key={`${route.libraryId}-${route.folder}`} libraryId={route.libraryId} folder={route.folder} />
            </div>
          ) : route.page === "playlists" ? (
            <div className="cv-page">
              <PlaylistsPage />
            </div>
          ) : route.page === "playlist" ? (
            <div className="cv-page">
              <PlaylistPage key={route.playlistId} playlistId={route.playlistId} />
            </div>
          ) : route.page === "history" ? (
            <div className="cv-page">
              <HistoryPage />
            </div>
          ) : route.page === "title" ? (
            <TitlePage key={route.titleId} libraryId={route.libraryId} titleId={route.titleId} />
          ) : route.page === "notFound" ? (
            <div className="cv-page">
              <div className="cv-notice">
                <p>There's no page at this address.</p>
                <a className="cv-btn" {...linkTo("/")}>
                  Go home
                </a>
              </div>
            </div>
          ) : null}

        </main>
        <Toaster />
      </div>
      </ChannelsContext.Provider>
      </LibrariesContext.Provider>
      </JobsProvider>
    </AudioProvider>
  );
}

/** A pulsing dot by a library that's being scanned or matched. */
function NavBusy({ libraryId }: { libraryId: number }) {
  const { jobs } = useJobs();
  const j = jobs.find((x) => x.library_id === libraryId && isActive(x));
  return j ? <span className="cv-nav-busy" title={jobLine(j, jobs)} aria-label={jobLine(j, jobs)} /> : null;
}

/** The running build (v<VERSION file>.<build>), shown above Settings. For
 *  admins it also says when GitHub's main has something newer: the server
 *  is asked on every page (it asks GitHub at most every 10 minutes). */
function BuildVersion({ admin }: { admin: boolean }) {
  const route = useRoute();
  const page = JSON.stringify(route);
  const [build, setBuild] = useState<{ version: string; commit?: string } | null>(null);
  const [update, setUpdate] = useState<UpdateStatus | null>(null);
  useEffect(() => {
    api.health().then(
      (h) => setBuild({ version: h.version, commit: h.commit }),
      () => setBuild(null),
    );
  }, []);
  useEffect(() => {
    if (!admin) return;
    api.updates().then(setUpdate, () => setUpdate(null));
  }, [admin, page]);
  useEffect(() => {
    // Settings → General's Check now tells this straight away.
    const on = (e: Event) => setUpdate((e as CustomEvent<UpdateStatus>).detail);
    window.addEventListener("cv-updates", on);
    const tick = window.setInterval(() => admin && api.updates().then(setUpdate, () => {}), 10 * 60 * 1000);
    return () => {
      window.removeEventListener("cv-updates", on);
      window.clearInterval(tick);
    };
  }, [admin]);
  if (!build?.version) return null;
  if (update?.available) {
    const n = update.behind === 1 ? "1 change" : `${update.behind} changes`;
    return (
      <a className="cv-version has-update" {...linkTo("/settings/general")} title={`Update available: ${n} on ${update.branch}. Commit ${build.commit ?? "unknown"}.`}>
        <span className="cv-version__dot" aria-hidden="true" />
        {build.version}
        <span className="cv-version__note">Update available</span>
      </a>
    );
  }
  return (
    <p className="cv-version" title={build.commit ? `Commit ${build.commit}` : undefined}>
      {build.version}
    </p>
  );
}
