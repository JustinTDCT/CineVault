import { useState } from "react";
import { api, type Library } from "../api";
import { filtering, type BrowseView } from "../browse";
import { Dialog } from "./Dialog";
import { toast } from "./Toast";

/** The age bands offered for books, comics and music; films and shows can
 *  also take the region's own ratings ("PG-13"), typed in. */
export const AGE_BANDS: { age: number; label: string }[] = [
  { age: 0, label: "All ages" },
  { age: 7, label: "7+" },
  { age: 13, label: "13+" },
  { age: 16, label: "16+" },
  { age: 18, label: "18+" },
];

/** Rate every title the library page shows (all pages) by hand. A rating
 *  set by hand wins over every source, as Edit details' does. */
export function RateTitles({
  library,
  view,
  total,
  onClose,
  onRated,
}: {
  library: Library;
  view: BrowseView;
  total: number | null;
  onClose: () => void;
  onRated: () => void;
}) {
  const [rating, setRating] = useState("13+");
  const [other, setOther] = useState("");
  const [saving, setSaving] = useState(false);
  const [problem, setProblem] = useState("");
  const chosen = rating === "other" ? other.trim() : rating === "clear" ? "" : rating;
  const which = filtering(view) ? "the titles shown with these filters" : `every title in ${library.name}`;

  async function save() {
    setSaving(true);
    setProblem("");
    try {
      const r = await api.rateTitles(library.id, view, chosen);
      toast(chosen ? `${r.rated} rated ${chosen}` : `${r.rated} back to their sources' ratings`);
      onRated();
    } catch (e) {
      setProblem((e as Error).message);
      setSaving(false);
    }
  }
  return (
    <Dialog
      title="Rate titles"
      subtitle={`Sets the age rating of ${which}${total !== null ? ` (${total})` : ""}, as Edit details does for one title. A rating set by hand wins over every source.`}
      onClose={onClose}
      footer={
        <>
          <button type="button" className="cv-btn" onClick={onClose}>
            Cancel
          </button>
          <button type="button" className="cv-btn cv-btn--primary" onClick={save} disabled={saving || (rating === "other" && !chosen)}>
            {saving ? "Rating…" : "Rate"}
          </button>
        </>
      }
    >
      <fieldset className="rate-titles">
        <legend className="cv-settings-subhead">Rating</legend>
        {AGE_BANDS.map((b) => (
          <label key={b.label} className="account-form__check">
            <input type="radio" name="rating" checked={rating === b.label} onChange={() => setRating(b.label)} /> {b.label}
          </label>
        ))}
        <label className="account-form__check">
          <input type="radio" name="rating" checked={rating === "other"} onChange={() => setRating("other")} /> Another rating
          <input
            className="cv-input rate-titles__other"
            aria-label="Another rating"
            placeholder="PG-13, 12A, 17+…"
            value={other}
            onFocus={() => setRating("other")}
            onChange={(e) => setOther(e.target.value)}
          />
        </label>
        <label className="account-form__check">
          <input type="radio" name="rating" checked={rating === "clear"} onChange={() => setRating("clear")} /> Take hand ratings away (their sources
          decide again)
        </label>
      </fieldset>
      {problem ? (
        <p className="cv-notice cv-notice--error" role="alert">
          {problem}
        </p>
      ) : null}
    </Dialog>
  );
}
