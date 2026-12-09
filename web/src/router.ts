import { useEffect, useState, type MouseEvent } from "react";

// A tiny history-based router: the app has only a handful of pages.

export type Route =
  | { page: "home" }
  | { page: "setup" }
  | { page: "settings"; section: SettingsSection }
  | { page: "library"; libraryId: number }
  | { page: "title"; libraryId: number; titleId: number }
  | { page: "collections" }
  | { page: "collection"; collectionId: number }
  | { page: "watchlist" }
  | { page: "history" }
  | { page: "channel"; channelId: number }
  | { page: "channelEdit"; channelId: number } // 0: a new channel
  | { page: "guide" }
  | { page: "artist"; libraryId: number; name: string }
  | { page: "event"; libraryId: number; folder: string }
  | { page: "series"; libraryId: number; name: string }
  | { page: "author"; libraryId: number; name: string }
  | { page: "playlists" }
  | { page: "playlist"; playlistId: number }
  | { page: "notFound" };

/** The groups of Settings, each its own page (as in Plex and Jellyfin). */
export const SETTINGS_SECTIONS = ["general", "libraries", "analysis", "duplicates", "channels", "remote", "metadata", "playback", "subtitles", "cache", "users", "account", "about"] as const;
export type SettingsSection = (typeof SETTINGS_SECTIONS)[number];

export function parseRoute(path: string): Route {
  const parts = path.split("/").filter(Boolean);
  if (parts.length === 0) return { page: "home" };
  if (parts[0] === "setup" && parts.length === 1) return { page: "setup" };
  if (parts[0] === "settings" && parts.length === 1) return { page: "settings", section: "general" };
  if (parts[0] === "settings" && parts.length === 2 && (SETTINGS_SECTIONS as readonly string[]).includes(parts[1])) {
    return { page: "settings", section: parts[1] as SettingsSection };
  }
  if (parts[0] === "collections" && parts.length === 1) return { page: "collections" };
  if (parts[0] === "watchlist" && parts.length === 1) return { page: "watchlist" };
  if (parts[0] === "history" && parts.length === 1) return { page: "history" };
  if (parts[0] === "guide" && parts.length === 1) return { page: "guide" };
  if (parts[0] === "playlists" && parts.length === 1) return { page: "playlists" };
  if (parts[0] === "playlists" && parts.length === 2) {
    const playlistId = Number(parts[1]);
    return Number.isInteger(playlistId) && playlistId > 0 ? { page: "playlist", playlistId } : { page: "notFound" };
  }
  if (parts[0] === "channels" && parts.length === 2 && parts[1] === "new") return { page: "channelEdit", channelId: 0 };
  if (parts[0] === "channels" && (parts.length === 2 || (parts.length === 3 && parts[2] === "edit"))) {
    const channelId = Number(parts[1]);
    if (!Number.isInteger(channelId) || channelId <= 0) return { page: "notFound" };
    return parts.length === 3 ? { page: "channelEdit", channelId } : { page: "channel", channelId };
  }
  // The Duplicates page moved into Settings (6 Dec).
  if (parts[0] === "duplicates" && parts.length === 1) return { page: "settings", section: "duplicates" };
  if (parts[0] === "collections" && parts.length === 2) {
    const collectionId = Number(parts[1]);
    return Number.isInteger(collectionId) && collectionId > 0 ? { page: "collection", collectionId } : { page: "notFound" };
  }
  if (parts[0] === "libraries") {
    const libraryId = Number(parts[1]);
    if (!Number.isInteger(libraryId) || libraryId <= 0) return { page: "notFound" };
    if (parts.length === 2) return { page: "library", libraryId };
    if (parts.length === 4 && (parts[2] === "series" || parts[2] === "authors")) {
      try {
        return { page: parts[2] === "series" ? "series" : "author", libraryId, name: decodeURIComponent(parts[3]) };
      } catch {
        return { page: "notFound" };
      }
    }
    if (parts.length === 4 && parts[2] === "events") {
      try {
        return { page: "event", libraryId, folder: decodeURIComponent(parts[3]) };
      } catch {
        return { page: "notFound" };
      }
    }
    if (parts.length === 4 && parts[2] === "artists") {
      try {
        return { page: "artist", libraryId, name: decodeURIComponent(parts[3]) };
      } catch {
        return { page: "notFound" };
      }
    }
    const titleId = Number(parts[3]);
    if (parts.length === 4 && parts[2] === "titles" && Number.isInteger(titleId) && titleId > 0) {
      return { page: "title", libraryId, titleId };
    }
  }
  return { page: "notFound" };
}

export function navigate(path: string, replace = false) {
  if (replace) history.replaceState(null, "", path);
  else history.pushState(null, "", path);
  window.dispatchEvent(new PopStateEvent("popstate"));
  window.scrollTo(0, 0);
}

export function useRoute(): Route {
  const [route, setRoute] = useState(() => parseRoute(location.pathname));
  useEffect(() => {
    const onPop = () => setRoute(parseRoute(location.pathname));
    window.addEventListener("popstate", onPop);
    return () => window.removeEventListener("popstate", onPop);
  }, []);
  return route;
}

/** Click handler for in-app links: normal clicks navigate without reloading. */
export function linkTo(path: string) {
  return {
    href: path,
    onClick: (e: MouseEvent) => {
      if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
      e.preventDefault();
      navigate(path);
    },
  };
}
