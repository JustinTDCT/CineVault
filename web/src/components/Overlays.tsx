import { createContext, useContext } from "react";
import type { Library, Title } from "../api";
import { SPOTS, layoutOf, overlayPieces, type Layout, type Piece, type Spot } from "../overlays";

/** The libraries, so any card can find its library's overlay layout. */
export const LibrariesContext = createContext<Library[] | null>(null);

/** The overlay layout for a title's library. */
export function useLayout(t: Pick<Title, "library_id" | "media_type">): Layout {
  const libs = useContext(LibrariesContext);
  return layoutOf(libs?.find((l) => l.id === t.library_id), t.media_type);
}

/** The overlays on a poster, in their spots. */
export function PosterOverlays({ title, layout, now }: { title: Title; layout: Layout; now?: Date }) {
  const spots: [Spot, Piece[]][] = [];
  for (const spot of SPOTS) {
    const pieces = (layout[spot] ?? []).flatMap((it) => overlayPieces(title, it, now));
    if (pieces.length) spots.push([spot, pieces]);
  }
  if (!spots.length) return null;
  return (
    <span className="ovl" aria-hidden="true">
      {spots.map(([spot, pieces]) => (
        <span key={spot} className={`ovl__spot ovl__spot--${spot}`}>
          {pieces.map((p, i) =>
            p.kind === "rating" ? (
              <span key={i} className="ovl__rating">
                <span className="ovl__rating-source">{p.source}</span>
                <span className="ovl__rating-value">{p.value}</span>
              </span>
            ) : (
              <span key={i} className={`ovl__pill${p.tone && p.tone !== "plain" ? ` ovl__pill--${p.tone}` : ""}`}>
                {p.text}
              </span>
            ),
          )}
        </span>
      ))}
    </span>
  );
}
