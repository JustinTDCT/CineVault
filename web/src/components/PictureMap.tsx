import { useEffect, useRef, useState } from "react";
import L from "leaflet";
import "leaflet/dist/leaflet.css";
import "leaflet.markercluster";
import "leaflet.markercluster/dist/MarkerCluster.css";
import "leaflet.markercluster/dist/MarkerCluster.Default.css";
import { api, type MapSettings, type PicturePoint } from "../api";
import { pictureURL, takenLabel } from "../pictures";

/** Every geotagged picture on a map (Pictures spec, decision 6). The tiles
 *  come from where Settings → General → Maps says; the browser loads them. */
export function PictureMap({ libraryId, maps, onOpen }: { libraryId: number; maps: MapSettings; onOpen: (p: PicturePoint) => void }) {
  const box = useRef<HTMLDivElement>(null);
  const [points, setPoints] = useState<PicturePoint[] | null>(null);
  const [problem, setProblem] = useState("");
  const open = useRef(onOpen);
  open.current = onOpen;

  useEffect(() => {
    api.pictureMap(libraryId).then(setPoints, (e: Error) => setProblem(e.message));
  }, [libraryId]);

  useEffect(() => {
    if (!box.current || !points || !maps.url) return;
    const map = L.map(box.current, { worldCopyJump: true }).setView([20, 0], 2);
    L.tileLayer(maps.url, { maxZoom: 19, attribution: maps.attribution ?? "" }).addTo(map);
    const cluster = L.markerClusterGroup({ showCoverageOnHover: false, maxClusterRadius: 50 });
    for (const p of points) {
      const icon = L.divIcon({
        className: "map-thumb",
        html: `<img src="${pictureURL(p, 185)}" alt="" loading="lazy" />${p.video ? '<span class="map-thumb__play">▶</span>' : ""}`,
        iconSize: [44, 44],
      });
      const m = L.marker([p.lat, p.lon], { icon, title: `${p.name} · ${takenLabel(p)}` });
      m.on("click", () => open.current(p));
      cluster.addLayer(m);
    }
    map.addLayer(cluster);
    if (points.length) map.fitBounds(cluster.getBounds(), { padding: [40, 40], maxZoom: 14 });
    return () => {
      map.remove();
    };
  }, [points, maps.url, maps.attribution]);

  if (problem) return <p className="settings-notice">{problem}</p>;
  if (!points) return <p className="cv-caption">Loading the map…</p>;
  return (
    <div className="picture-map-wrap">
      <p className="cv-caption">
        {points.length ? `${points.length.toLocaleString()} ${points.length === 1 ? "picture has" : "pictures have"} a place.` : "None of these pictures has a place yet. Edit… sets one by hand."}
      </p>
      <div ref={box} className="picture-map" aria-label="Map of pictures" />
    </div>
  );
}
