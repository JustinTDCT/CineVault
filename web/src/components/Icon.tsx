import type { MediaType } from "../api";

// Line icons in the design system's style: 24px grid, 2px stroke, currentColor.

const paths: Record<string, string> = {
  home: "M3 11l9-7 9 7v9h-6v-6H9v6H3z",
  movie: "M3 5h18v14H3zM7 5v14M17 5v14",
  tv: "M3 6h18v12H3zM8 21h8",
  music: "M11 18V5l9-2v13M8 21a3 3 0 100-6 3 3 0 000 6zM17 19a3 3 0 100-6 3 3 0 000 6z",
  musicvideo: "M4 6h12v12H4zM16 10l5-3v10l-5-3",
  audiobook: "M4 14a8 8 0 0116 0v4h-4v-5h4M4 13h4v5H4z",
  book: "M4 5a2 2 0 012-2h13v16H6a2 2 0 00-2 2zM4 5v16",
  comic: "M4 4h16v16H4zM4 12h16M12 4v8",
  settings: "M12 15a3 3 0 100-6 3 3 0 000 6zM12 2v3M12 19v3M2 12h3M19 12h3M5 5l2 2M17 17l2 2M5 19l2-2M17 7l2-2",
  plus: "M12 5v14M5 12h14",
  analysis: "M3 12h3l3-7 4 14 3-10 2 3h3",
  subtitles: "M3 5h18v14H3zM7 15h4M13 15h4M7 11h10",
  channels: "M3 7h18v13H3zM8 2l4 5 4-5",
  playlist: "M3 6h12v2H3zm0 5h12v2H3zm0 5h8v2H3zm14-5v6.2a3 3 0 1 0 2 2.8V13h3v-2h-5z",
  globe: "M12 21a9 9 0 100-18 9 9 0 000 18zM3 12h18M12 3c2.5 2.5 3.5 5.5 3.5 9s-1 6.5-3.5 9c-2.5-2.5-3.5-5.5-3.5-9s1-6.5 3.5-9z",
  pin: "M9 3h6l-1 6 4 4H6l4-4zM12 13v8",
  guide: "M3 4h18v16H3zM3 9h18M9 9v11",
  duplicates: "M8 8h12v12H8zM4 16V4h12",
  watchlist: "M6 3h12v18l-6-4-6 4z",
  history: "M3 12a9 9 0 103-6.7M3 4v5h5M12 7v5l3 3",
  check: "M5 12l5 5 9-10",
  speed: "M12 14l4-6M4 18a9 9 0 1116 0",
  collection: "M4 6h12a2 2 0 012 2v10a2 2 0 01-2 2H4a2 2 0 01-2-2V8a2 2 0 012-2zM7 3h12a2 2 0 012 2v11",
  about: "M12 22a10 10 0 100-20 10 10 0 000 20zM12 11v6M12 7.5v.5",
  close: "M6 6l12 12M18 6L6 18",
  up: "M12 19V5M5 12l7-7 7 7",
  chevron: "M9 6l6 6-6 6",
  more: "M5 12h.01M12 12h.01M19 12h.01",
  lines: "M4 6h16M4 12h16M4 18h10",
  tag: "M3 12V4h8l10 10-8 8zM7.5 7.5h.01",
  image: "M3 5h18v14H3zM3 16l5-5 4 4 3-3 6 6M15 9.5h.01",
  picture: "M3 5h18v14H3zM3 16l5-5 4 4 3-3 6 6M15 9.5h.01",
  lock: "M6 11h12v10H6zM8.5 11V7.5a3.5 3.5 0 017 0V11",
  unlock: "M6 11h12v10H6zM8.5 11V7.5a3.5 3.5 0 016.8-1.2",
  play: "M7 4l13 8-13 8z",
  server: "M4 4h16v6H4zM4 14h16v6H4zM8 7h.01M8 17h.01",
  folders: "M3 7a2 2 0 012-2h4l2 2h8a2 2 0 012 2v8a2 2 0 01-2 2H5a2 2 0 01-2-2z",
  playback: "M3 5h18v14H3zM10 9l5 3-5 3z",
  cache: "M12 3l8 4v5c0 5-3.5 8-8 9-4.5-1-8-4-8-9V7zM9 12l2 2 4-4",
  key: "M15 7a4 4 0 11-3.9 4.9L3 20v-3h3v-3h3l2.1-2.1A4 4 0 0115 7z",
  users: "M9 11a4 4 0 100-8 4 4 0 000 8zM2 21v-1a6 6 0 0112 0v1M16 3.5a4 4 0 010 7.5M18 14a5 5 0 014 5v2",
  user: "M12 11a4 4 0 100-8 4 4 0 000 8zM4 21v-1a7 7 0 0114 0v1",
  switch: "M7 7h13l-4-4M17 17H4l4 4",
  signout: "M15 4h4v16h-4M10 8l-4 4 4 4M6 12h10",
};

export function Icon({ name, filled = false }: { name: MediaType | keyof typeof paths; filled?: boolean }) {
  return (
    <svg
      viewBox="0 0 24 24"
      width="18"
      height="18"
      fill={filled ? "currentColor" : "none"}
      stroke={filled ? "none" : "currentColor"}
      strokeWidth="2"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      <path d={paths[name] ?? paths.movie} />
    </svg>
  );
}
