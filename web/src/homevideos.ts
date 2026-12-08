import type { HomeVideo, Library, Title, VideoEvent } from "./api";
import { takenInput, takenLabel } from "./pictures";

/** Personal video and adult clip libraries have recorded dates and events
 *  (Home videos spec). */
export function isHomeVideoKind(kind?: string): boolean {
  return kind === "personal" || kind === "adult_clip";
}

export function isHomeVideoLibrary(lib?: Pick<Library, "kind" | "media_type">): boolean {
  return !!lib && isHomeVideoKind(lib.kind);
}

/** Whether the library shows the Events tab. */
export function showsEvents(lib?: Pick<Library, "kind" | "media_type" | "video_events">): boolean {
  return isHomeVideoLibrary(lib) && lib?.video_events !== false;
}

const FULL_MONTHS = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];

/** "4 Jul 2019, 2:32 pm", "4 Jul 2019", "July 2019" or "2019" (as the
 *  server names camera-named videos); "" when unknown. */
export function recordedLabel(h?: HomeVideo): string {
  if (!h?.recorded_at) return "";
  const m = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})/.exec(h.recorded_at);
  if (!m) return takenLabel({ taken_at: h.recorded_at, taken_precision: h.recorded_precision ?? "time" });
  const mo = Number(m[2]) - 1;
  switch (h.recorded_precision) {
    case "year":
      return m[1];
    case "month":
      return `${FULL_MONTHS[mo]} ${m[1]}`;
    case "day":
      return `${Number(m[3])} ${MONTHS[mo]} ${m[1]}`;
  }
  const hr = Number(m[4]);
  return `${Number(m[3])} ${MONTHS[mo]} ${m[1]}, ${hr % 12 || 12}:${m[5]} ${hr < 12 ? "am" : "pm"}`;
}

/** What the date field starts with in Edit date and place…. */
export function recordedInput(h?: HomeVideo): string {
  if (!h?.recorded_at) return "";
  return takenInput({ taken_at: h.recorded_at, taken_precision: h.recorded_precision ?? "time" });
}

/** Where the date came from, for the title page. */
export function recordedFrom(h?: HomeVideo): string {
  switch (h?.recorded_from) {
    case "file":
      return "from the video";
    case "name":
      return "from the file name";
    case "hand":
      return "set by hand";
  }
  return "";
}

/** A home video card's line under its name: the date (unless the name is
 *  already the date) and the place. */
export function homeVideoMeta(t: Pick<Title, "name" | "home_video" | "year">): string {
  const h = t.home_video;
  if (!h) return String(t.year ?? "");
  const date = recordedLabel(h);
  const day = date.split(",")[0];
  const parts = [day && !t.name.startsWith(day) ? date : "", h.place ? h.place.split(",")[0] : ""].filter(Boolean);
  return parts.join(" · ");
}

const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

function day(iso: string): { d: number; m: number; y: number } | null {
  const m = /^(\d{4})-(\d{2})-(\d{2})/.exec(iso);
  return m ? { y: Number(m[1]), m: Number(m[2]) - 1, d: Number(m[3]) } : null;
}

/** An event's dates: "4 Jul 2019", "4–6 Jul 2019", "30 Jun – 2 Jul 2019",
 *  "Dec 2018 – Jan 2019"; "" when none of its videos has a date. */
export function eventDates(e: Pick<VideoEvent, "first" | "last">): string {
  const a = e.first ? day(e.first) : null;
  const b = e.last ? day(e.last) : null;
  if (!a || !b) return "";
  if (a.y === b.y && a.m === b.m && a.d === b.d) return `${a.d} ${MONTHS[a.m]} ${a.y}`;
  if (a.y === b.y && a.m === b.m) return `${a.d}–${b.d} ${MONTHS[a.m]} ${a.y}`;
  const span = (b.y - a.y) * 12 + (b.m - a.m);
  if (span > 2) return a.y === b.y ? `${MONTHS[a.m]} – ${MONTHS[b.m]} ${a.y}` : `${MONTHS[a.m]} ${a.y} – ${MONTHS[b.m]} ${b.y}`;
  return a.y === b.y ? `${a.d} ${MONTHS[a.m]} – ${b.d} ${MONTHS[b.m]} ${a.y}` : `${a.d} ${MONTHS[a.m]} ${a.y} – ${b.d} ${MONTHS[b.m]} ${b.y}`;
}

/** "12 videos" */
export function videoCount(n: number): string {
  return `${n} ${n === 1 ? "video" : "videos"}`;
}

/** An event page's address. */
export function eventHref(libraryId: number, folder: string): string {
  return `/libraries/${libraryId}/events/${encodeURIComponent(folder)}`;
}
