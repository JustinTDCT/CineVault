import { useEffect, useState } from "react";
import { api, type Title, type Town, type VideoEditInput } from "../api";
import { recordedFrom, recordedInput, recordedLabel } from "../homevideos";
import { validTaken } from "../pictures";
import { Choice, townLabel } from "./PictureEditDialog";
import { Dialog } from "./Dialog";
import { toast } from "./Toast";

type DateChoice = "keep" | "set" | "file";
type PlaceChoice = "keep" | "set" | "none" | "file";

/** Change home videos' recorded date and place by hand (Home videos spec,
 *  decision 2): kept in CineVault, never written into the files. Adult
 *  clips have no place. */
export function VideoEditDialog({ titles, onClose, onSaved }: { titles: Title[]; onClose: () => void; onSaved: () => void }) {
  const one = titles.length === 1 ? titles[0] : null;
  const places = titles.every((t) => t.library_kind === "personal");
  const [dateChoice, setDateChoice] = useState<DateChoice>(one ? "set" : "keep");
  const [date, setDate] = useState(one ? recordedInput(one.home_video) : "");
  const [placeChoice, setPlaceChoice] = useState<PlaceChoice>("keep");
  const [q, setQ] = useState("");
  const [towns, setTowns] = useState<Town[]>([]);
  const [town, setTown] = useState<Town | null>(null);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");

  useEffect(() => {
    if (q.trim().length < 2 || (town && q === townLabel(town))) {
      setTowns([]);
      return;
    }
    const t = window.setTimeout(() => api.places(q).then(setTowns, () => setTowns([])), 200);
    return () => window.clearTimeout(t);
  }, [q, town]);

  const save = async () => {
    const e: VideoEditInput = { title_ids: titles.map((t) => t.id) };
    if (dateChoice === "set") {
      if (!validTaken(date)) return setProblem("Give the date as a year (1985), a month (1985-07), a day (1985-07-04) or a day and time (1985-07-04 14:30).");
      e.recorded = date.trim().replace(" ", "T");
    } else if (dateChoice === "file") e.recorded_reset = true;
    if (placeChoice === "set") {
      if (!town) return setProblem("Pick a town from the list.");
      e.place = town;
    } else if (placeChoice === "none") e.place_clear = true;
    else if (placeChoice === "file") e.place_reset = true;
    if (!e.recorded && !e.recorded_reset && !e.place && !e.place_clear && !e.place_reset) return onClose();
    setBusy(true);
    try {
      const r = await api.editVideos(e);
      toast(r.changed === 1 ? "The video is changed." : `${r.changed} videos are changed.`);
      onSaved();
      onClose();
    } catch (err) {
      setProblem((err as Error).message);
      setBusy(false);
    }
  };

  const now = one ? recordedLabel(one.home_video) : "";
  return (
    <Dialog
      title={one ? "Edit date and place" : `Edit ${titles.length} videos`}
      subtitle={one ? one.name : "What you change applies to all of them."}
      onClose={onClose}
      footer={
        <>
          <button className="cv-btn" onClick={onClose}>
            Cancel
          </button>
          <button className="cv-btn cv-btn--primary" onClick={save} disabled={busy}>
            Save
          </button>
        </>
      }
    >
      <div className="cv-settings-group picture-edit">
        <fieldset className="remote-set">
          <legend>When it was recorded</legend>
          {!one ? <Choice name="date" value="keep" current={dateChoice} set={setDateChoice} label="Leave as it is" /> : null}
          <Choice name="date" value="set" current={dateChoice} set={setDateChoice} label="Set the date" />
          {dateChoice === "set" ? (
            <label className="cv-field picture-edit__indent">
              <span className="cv-caption">A year, a month, a day, or a day and time: 1985 · 1985-07 · 1985-07-04 · 1985-07-04 14:30</span>
              <input className="cv-input" value={date} onChange={(e) => setDate(e.target.value)} placeholder="1985-07" aria-label="Date" />
            </label>
          ) : null}
          <Choice
            name="date"
            value="file"
            current={dateChoice}
            set={setDateChoice}
            label={one && one.home_video?.recorded_from !== "hand" ? "What the file says (as now)" : "Back to what the file says"}
          />
          {one ? <p className="cv-caption picture-edit__indent">Now: {now ? `${now}, ${recordedFrom(one.home_video)}` : "no date"}</p> : null}
          <p className="cv-caption picture-edit__indent">Videos named after their date (camera file names) follow it.</p>
        </fieldset>
        {places ? (
          <fieldset className="remote-set">
            <legend>Where</legend>
            <Choice
              name="place"
              value="keep"
              current={placeChoice}
              set={setPlaceChoice}
              label={one ? `Leave as it is${one.home_video?.place ? ` (${one.home_video.place})` : ""}` : "Leave as it is"}
            />
            <Choice name="place" value="set" current={placeChoice} set={setPlaceChoice} label="A town or city" />
            {placeChoice === "set" ? (
              <div className="picture-edit__indent picture-edit__place">
                <input
                  className="cv-input"
                  value={q}
                  onChange={(e) => {
                    setQ(e.target.value);
                    setTown(null);
                  }}
                  placeholder="Start typing a town"
                  aria-label="Town"
                  autoComplete="off"
                />
                {towns.length ? (
                  <ul className="picture-edit__towns" role="listbox" aria-label="Towns">
                    {towns.map((t, i) => (
                      <li key={`${t.city}-${t.lat}-${i}`}>
                        <button
                          type="button"
                          role="option"
                          aria-selected={false}
                          onClick={() => {
                            setTown(t);
                            setQ(townLabel(t));
                            setTowns([]);
                          }}
                        >
                          {townLabel(t)}
                        </button>
                      </li>
                    ))}
                  </ul>
                ) : null}
              </div>
            ) : null}
            <Choice name="place" value="none" current={placeChoice} set={setPlaceChoice} label="No place" />
            <Choice name="place" value="file" current={placeChoice} set={setPlaceChoice} label="Back to what the file says" />
          </fieldset>
        ) : null}
        <p className="cv-caption">Kept in CineVault only; the files aren't changed, and rescanning keeps your changes.</p>
        {problem ? <p className="settings-result is-problem">{problem}</p> : null}
      </div>
    </Dialog>
  );
}
