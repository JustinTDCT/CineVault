import { useEffect, useMemo, useState } from "react";
import { DEFAULT_VIEW } from "../browse";
import { api, type Library, type Title } from "../api";
import { itemNoun } from "../format";
import { SPOTS, SPOT_LABELS, defaultLayout, layoutOf, newItem, overlayDef, overlaysFor, type Layout, type OverlayType, type Spot } from "../overlays";
import { Dialog } from "./Dialog";
import { PosterOverlays } from "./Overlays";
import { Poster } from "./PosterCard";
import { toast } from "./Toast";

/** Drops empty spots, so the saved layout only has what's drawn. */
export function tidyLayout(l: Layout): Layout {
  const out: Layout = {};
  for (const s of SPOTS) if (l[s]?.length) out[s] = l[s];
  return out;
}

/** Whether two layouts draw the same. */
export function sameLayout(a: Layout, b: Layout): boolean {
  return JSON.stringify(tidyLayout(a)) === JSON.stringify(tidyLayout(b));
}

/**
 * The overlay designer: a poster from the library with its eight spots to
 * click, and for the chosen spot every overlay the library can use, each
 * switched on or off, with switches for what it shows. The poster shows the
 * result as it's built.
 */
export function OverlayDesigner({ library, onClose, onSaved }: { library: Library; onClose: () => void; onSaved: (l: Library) => void }) {
  const [layout, setLayout] = useState<Layout>(() => structuredClone(layoutOf(library, library.media_type)));
  const [spot, setSpot] = useState<Spot>(() => SPOTS.find((s) => layoutOf(library, library.media_type)[s]?.length) ?? "right");
  const [samples, setSamples] = useState<Title[]>([]);
  const [sample, setSample] = useState(0);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const available = overlaysFor(library.media_type);
  // Libraries whose art is a still from the video preview in 16:9.
  const kind = library.kind ?? library.media_type;
  const shape =
    library.media_type === "musicvideo" || kind === "personal" || kind === "adult_clip"
      ? "wide"
      : library.media_type === "music" || library.media_type === "audiobook"
        ? "square"
        : "tall";

  useEffect(() => {
    // Titles to preview on: ones with art and something to show first.
    api.browse(library.id, DEFAULT_VIEW, 0, 60).then(
      (p) => {
        const score = (t: Title) => (t.poster_url ? 2 : 0) + (t.rating ? 1 : 0) + (t.editions.length > 1 ? 1 : 0);
        setSamples([...p.titles].sort((a, b) => score(b) - score(a)).slice(0, 12));
      },
      () => setSamples([]),
    );
  }, [library.id]);

  const items = layout[spot] ?? [];
  const setItems = (next: typeof items) => setLayout((l) => ({ ...l, [spot]: next }));
  const toggle = (type: OverlayType, onNow: boolean) => setItems(onNow ? [...items, newItem(type)] : items.filter((i) => i.type !== type));
  const setOption = (type: OverlayType, id: string, v: boolean) =>
    setItems(items.map((i) => (i.type === type ? { ...i, options: { ...i.options, [id]: v } } : i)));
  const move = (type: OverlayType, by: number) => {
    const i = items.findIndex((x) => x.type === type);
    const j = i + by;
    if (i < 0 || j < 0 || j >= items.length) return;
    const next = [...items];
    [next[i], next[j]] = [next[j], next[i]];
    setItems(next);
  };

  const isDefault = useMemo(() => sameLayout(layout, defaultLayout(library.media_type)), [layout, library.media_type]);

  async function save() {
    setSaving(true);
    setError("");
    try {
      // The default is saved as "default", so it follows later changes to it.
      const saved = await api.setOverlays(library.id, isDefault ? null : tidyLayout(layout));
      toast(`The posters in ${library.name} are updated.`);
      onSaved(saved);
      onClose();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setSaving(false);
    }
  }

  const t = samples[sample];
  return (
    <Dialog
      title={`Poster overlays: ${library.name}`}
      subtitle="Click a spot on the poster, then choose what goes there."
      wide
      onClose={onClose}
      footer={
        <>
          {error ? (
            <p className="edit-error" role="alert">
              {error}
            </p>
          ) : null}
          <button type="button" className="cv-btn" disabled={isDefault} onClick={() => setLayout(structuredClone(defaultLayout(library.media_type)))}>
            Use the default
          </button>
          <button type="button" className="cv-btn" onClick={() => setLayout({})}>
            Clear all
          </button>
          <button type="button" className="cv-btn" onClick={onClose}>
            Cancel
          </button>
          <button type="button" className="cv-btn cv-btn--primary" onClick={save} disabled={saving}>
            {saving ? "Saving…" : "Save"}
          </button>
        </>
      }
    >
      <div className="ovd">
        <div className="ovd__preview">
          <div className={`ovd__poster ovd__poster--${shape}`}>
            {t ? <Poster title={t} /> : <div className="ovd__blank" />}
            {t ? <PosterOverlays title={t} layout={layout} /> : null}
            <div className="ovd__zones" role="radiogroup" aria-label="Spots on the poster">
              {SPOTS.map((s) => {
                const n = layout[s]?.length ?? 0;
                return (
                  <button
                    key={s}
                    type="button"
                    role="radio"
                    aria-checked={s === spot}
                    className={`ovd__zone ovd__zone--${s}${s === spot ? " is-current" : ""}${n ? " is-used" : ""}`}
                    onClick={() => setSpot(s)}
                    title={SPOT_LABELS[s]}
                  >
                    <span className="ovd__zone-label">
                      {SPOT_LABELS[s]}
                      {n ? ` · ${n}` : ""}
                    </span>
                  </button>
                );
              })}
            </div>
          </div>
          <div className="ovd__sample">
            <button type="button" className="cv-btn cv-btn--small" disabled={samples.length < 2} onClick={() => setSample((i) => (i - 1 + samples.length) % samples.length)} aria-label="Previous sample">
              ‹
            </button>
            <span className="cv-caption">{t ? `Preview: ${t.name}` : `No ${itemNoun(library.media_type, 2)} to preview yet`}</span>
            <button type="button" className="cv-btn cv-btn--small" disabled={samples.length < 2} onClick={() => setSample((i) => (i + 1) % samples.length)} aria-label="Next sample">
              ›
            </button>
          </div>
        </div>

        <div className="ovd__panel">
          <h3 className="ovd__spot-title">{SPOT_LABELS[spot]}</h3>
          <p className="cv-caption">Overlays here stack in the order shown.</p>
          <ul className="ovd__list">
            {available
              .slice()
              .sort((a, b) => {
                const ia = items.findIndex((i) => i.type === a.type);
                const ib = items.findIndex((i) => i.type === b.type);
                return (ia < 0 ? 99 : ia) - (ib < 0 ? 99 : ib);
              })
              .map((def) => {
                const item = items.find((i) => i.type === def.type);
                const idx = items.findIndex((i) => i.type === def.type);
                return (
                  <li key={def.type} className={`ovd__overlay${item ? " is-on" : ""}`}>
                    <div className="ovd__overlay-head">
                      <Switch on={!!item} label={`${def.label} in ${SPOT_LABELS[spot].toLowerCase()}`} onChange={(v) => toggle(def.type, v)} />
                      <div className="ovd__overlay-text">
                        <strong>{def.label}</strong>
                        <span className="cv-caption">{def.note}</span>
                      </div>
                      {item && items.length > 1 ? (
                        <span className="ovd__order">
                          <button type="button" className="cv-btn cv-btn--small" disabled={idx === 0} onClick={() => move(def.type, -1)} aria-label={`Move ${def.label} up`}>
                            ↑
                          </button>
                          <button type="button" className="cv-btn cv-btn--small" disabled={idx === items.length - 1} onClick={() => move(def.type, 1)} aria-label={`Move ${def.label} down`}>
                            ↓
                          </button>
                        </span>
                      ) : null}
                    </div>
                    {item && def.items.length ? (
                      <ul className="ovd__options">
                        {def.items.map((o) => (
                          <li key={o.id} className={o.soon ? "is-soon" : undefined}>
                            <Switch
                              on={!o.soon && (item.options?.[o.id] ?? o.on)}
                              disabled={o.soon}
                              label={o.label}
                              onChange={(v) => setOption(def.type, o.id, v)}
                            />
                            <span>{o.label}</span>
                            {o.soon ? <span className="cv-menu__soon">Soon</span> : null}
                          </li>
                        ))}
                      </ul>
                    ) : null}
                  </li>
                );
              })}
          </ul>
          {SPOTS.some((s) => s !== spot && layout[s]?.length) ? (
            <p className="cv-caption ovd__elsewhere">
              Also on the poster:{" "}
              {SPOTS.filter((s) => s !== spot && layout[s]?.length)
                .map((s) => `${SPOT_LABELS[s]} (${layout[s]!.map((i) => overlayDef(i.type)?.label ?? i.type).join(", ")})`)
                .join(" · ")}
            </p>
          ) : null}
        </div>
      </div>
    </Dialog>
  );
}

function Switch({ on, onChange, label, disabled }: { on: boolean; onChange: (on: boolean) => void; label: string; disabled?: boolean }) {
  return (
    <button type="button" role="switch" aria-checked={on} aria-label={label} className="cv-switch" disabled={disabled} onClick={() => onChange(!on)}>
      <span className="cv-switch__thumb" />
    </button>
  );
}
