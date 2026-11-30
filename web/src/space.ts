import type { Library, LibrarySpace, SpaceUsed } from "./api";
import { formatSize, itemNoun, timeAgo } from "./format";

/** A library's space as of its last scan: "312 albums · 3,104 files · 48.2 GB, as of the last scan (2 hours ago)". */
export function spaceLine(lib: Library, s: LibrarySpace | undefined, now = new Date()): string {
  if (!s) return "";
  const files = `${s.files.toLocaleString()} ${s.files === 1 ? "file" : "files"}`;
  const line = `${s.titles.toLocaleString()} ${itemNoun(lib.media_type, s.titles)} · ${files} · ${formatSize(s.bytes)}`;
  const when = timeAgo(s.scanned_at, now);
  return when ? `${line}, as of the last scan (${when})` : `${line}. Scan to bring this up to date`;
}

/** How much of a library is also in another library by another path. */
export function sharedNote(s: LibrarySpace | undefined): string {
  if (!s?.shared_bytes) return "";
  return `${formatSize(s.shared_bytes)} of it is the same files as another library, reached by another path; the total counts them once.`;
}

/** Every library, each file once. */
export function totalLine(u: SpaceUsed | null, libraries: number): string {
  if (!u || libraries < 2) return "";
  const shared = u.libraries.reduce((n, s) => n + s.bytes, 0) - u.bytes;
  return (
    `All libraries: ${u.files.toLocaleString()} files · ${formatSize(u.bytes)}` +
    (shared > 0 ? `, files reached by two paths counted once (${formatSize(shared)} less than adding up the libraries).` : ".")
  );
}

function inside(path: string, dir: string): boolean {
  return dir === "/" ? path !== "/" : path.startsWith(dir + "/");
}

/** Libraries whose folders are the same as, inside or around another's:
 *  set up before that was refused. A file belongs to one library, so their
 *  scans pass shared files back and forth. */
export function overlaps(libraries: Library[]): Map<number, string[]> {
  const out = new Map<number, string[]>();
  for (const a of libraries) {
    for (const b of libraries) {
      if (a.id === b.id) continue;
      const hit = a.paths.some((p) => b.paths.some((q) => p === q || inside(p, q) || inside(q, p)));
      if (hit) out.set(a.id, [...(out.get(a.id) ?? []), b.name]);
    }
  }
  return out;
}
