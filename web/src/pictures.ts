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

/** "14 July 2024, 18:32", read as the camera's clock (no time zone). */
export function takenLabel(p: Pick<Picture, "taken_at">): string {
  const m = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})/.exec(p.taken_at);
  if (!m) return p.taken_at;
  const months = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];
  return `${Number(m[3])} ${months[Number(m[2]) - 1]} ${m[1]}, ${m[4]}:${m[5]}`;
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

/** The picture's address at a size (0: full size). */
export function pictureURL(p: Pick<Picture, "version_id">, size = 0): string {
  return `/api/versions/${p.version_id}/picture${size ? `?size=${size}` : ""}`;
}
