import type { Picture, PictureSort } from "./api";

// A Pictures library's page: the sorts, the headings, and the words for a
// picture's date, size and place.

export const PICTURE_SORTS: { id: PictureSort; label: string }[] = [
  { id: "taken", label: "Date taken" },
  { id: "place", label: "Place" },
  { id: "type", label: "Type" },
  { id: "folder", label: "Folder" },
  { id: "name", label: "Name" },
];

/** Pictures in runs under their heading, in order. */
export function groupPictures(items: Picture[]): { group: string; items: Picture[] }[] {
  const out: { group: string; items: Picture[] }[] = [];
  for (const p of items) {
    const last = out[out.length - 1];
    if (last && last.group === p.group) last.items.push(p);
    else out.push({ group: p.group, items: [p] });
  }
  return out;
}

const MONTHS = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];

/** "14 July 2024, 18:32", read as the camera's clock (no time zone); a
 *  date set by hand shows only as exactly as it was given ("1985",
 *  "July 1985", "4 July 1985"). */
export function takenLabel(p: Pick<Picture, "taken_at" | "taken_precision">): string {
  const m = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})/.exec(p.taken_at);
  if (!m) return p.taken_at;
  const month = MONTHS[Number(m[2]) - 1];
  switch (p.taken_precision) {
    case "year":
      return `${m[1]}`;
    case "month":
      return `${month} ${m[1]}`;
    case "day":
      return `${Number(m[3])} ${month} ${m[1]}`;
  }
  return `${Number(m[3])} ${month} ${m[1]}, ${m[4]}:${m[5]}`;
}

/** What a date box starts with for a picture: "1985", "1985-07",
 *  "1985-07-04" or "1985-07-04T14:30". */
export function takenInput(p: Pick<Picture, "taken_at" | "taken_precision">): string {
  const v = p.taken_at.slice(0, 16);
  switch (p.taken_precision) {
    case "year":
      return v.slice(0, 4);
    case "month":
      return v.slice(0, 7);
    case "day":
      return v.slice(0, 10);
  }
  return v;
}

/** A date typed by hand, checked the way the server reads it. */
export function validTaken(v: string): boolean {
  return /^\d{4}(-\d{2}(-\d{2}([T ]\d{2}:\d{2}(:\d{2})?)?)?)?$/.test(v.trim());
}

/** "0:12" for a clip's length. */
export function clipLength(seconds?: number): string {
  if (!seconds) return "";
  const s = Math.round(seconds);
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
}

/** "Also: Canon RAW" for a RAW + JPEG pair, "" for one file. */
export function alsoLabel(p: Pick<Picture, "files">): string {
  const f = (p.files ?? []).map((x) => (x.video ? "Live Photo clip" : x.format));
  return f.length ? `Also: ${[...new Set(f)].join(", ")}` : "";
}

/** A slideshow's choices (Pictures spec, decision 4). */
export interface SlideshowSettings {
  seconds: 3 | 5 | 10 | 20;
  shuffle: boolean;
  fade: boolean;
  loop: boolean;
  /** A playlist to play along, 0 none. */
  playlistId: number;
}
export const SLIDESHOW_DEFAULTS: SlideshowSettings = { seconds: 5, shuffle: false, fade: true, loop: true, playlistId: 0 };

/** The order a slideshow shows pictures in. */
export function slideOrder(n: number, shuffle: boolean, rand: () => number = Math.random): number[] {
  const order = Array.from({ length: n }, (_, i) => i);
  if (!shuffle) return order;
  for (let i = n - 1; i > 0; i--) {
    const j = Math.floor(rand() * (i + 1));
    [order[i], order[j]] = [order[j], order[i]];
  }
  return order;
}

/** Where a slideshow goes after step i of n: the next, the first again
 *  (looping), or null at the end. */
export function nextSlide(i: number, n: number, loop: boolean): number | null {
  if (i + 1 < n) return i + 1;
  return loop && n > 0 ? 0 : null;
}

/** Why a picture's date may be wrong, or "". */
export function takenNote(p: Pick<Picture, "taken_from_file">): string {
  return p.taken_from_file ? "No date in the file: this is the file's date, which changes when a file is copied or edited." : "";
}

/** "4032 × 3024 · 12.2 MP", or "". */
export function sizeLabel(p: Pick<Picture, "width" | "height">): string {
  if (!p.width || !p.height) return "";
  return `${p.width} × ${p.height} · ${((p.width * p.height) / 1e6).toFixed(1)} MP`;
}

/** A link to the position on OpenStreetMap (opened only when clicked). */
export function mapLink(p: Pick<Picture, "latitude" | "longitude">): string {
  if (p.latitude === undefined || p.longitude === undefined) return "";
  const lat = p.latitude.toFixed(5);
  const lon = p.longitude.toFixed(5);
  return `https://www.openstreetmap.org/?mlat=${lat}&mlon=${lon}#map=15/${lat}/${lon}`;
}

/** The picture's address at a size (0: full size); a turn made by hand
 *  changes the address, so browsers fetch it again. */
export function pictureURL(p: Pick<Picture, "version_id"> & { rotate?: number }, size = 0): string {
  const q = new URLSearchParams();
  if (size) q.set("size", String(size));
  if (p.rotate) q.set("r", String(p.rotate));
  const qs = q.toString();
  return `/api/versions/${p.version_id}/picture${qs ? `?${qs}` : ""}`;
}
