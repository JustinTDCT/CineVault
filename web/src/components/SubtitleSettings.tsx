import { useCallback, useEffect, useState } from "react";
import { api } from "../api";
import { SDH_LABEL, languageNames, type SubtitleLanguage, type SubtitleSettings, type SubtitleSettingsView } from "../subtitleDownloads";
import { linkTo } from "../router";
import { Row, Switch } from "./SettingRow";
import { toast } from "./Toast";

// Settings → Subtitles: downloading subtitles a title is missing, through
// the CineVault Cache. Without a subscription the settings show, greyed
// out, with how to get one.

export function SubtitleSettingsSection() {
  const [view, setView] = useState<SubtitleSettingsView | null>(null);
  const [problem, setProblem] = useState("");
  const load = useCallback(() => {
    api.subtitleSettings().then(
      (v) => (setView(v), setProblem("")),
      (e) => setProblem((e as Error).message),
    );
  }, []);
  useEffect(load, [load]);
  const busy = !!view?.worker?.current || (view?.counts?.to_check ?? 0) > 0;
  useEffect(() => {
    if (!busy) return;
    const t = window.setInterval(load, 15000);
    return () => window.clearInterval(t);
  }, [busy, load]);
  if (!view) return problem ? <p className="settings-notice">{problem}</p> : <p className="cv-caption">Loading…</p>;

  const st = view.settings;
  const off = !view.subscribed;
  async function save(next: SubtitleSettings) {
    setProblem("");
    try {
      setView(await api.setSubtitleSettings(next));
    } catch (e) {
      setProblem((e as Error).message);
      load();
    }
  }
  const c = view.counts;
  const w = view.worker;
  return (
    <div className={`cv-settings-group subtitle-settings${off ? " is-off" : ""}`}>
      {off ? (
        <p className="settings-notice">
          Subtitle downloads come with a CineVault Cache subscription.{" "}
          <a className="cv-link" {...linkTo("/settings/cache")}>
            CineVault Cache settings
          </a>
        </p>
      ) : null}
      {problem ? <p className="settings-notice">{problem}</p> : null}
      <fieldset disabled={off} className="subtitle-settings__fields">
        <Row
          label="Languages"
          note="Subtitles in these languages are looked for when a film or episode has none. Each library can choose its own (Settings → Libraries → Settings…)."
        />
        <LanguagePicker value={st.languages} all={view.languages} onChange={(languages) => save({ ...st, languages })} />
        <Row label="Look for missing subtitles automatically" note="New films and episodes are checked in the background after they're added. Find subtitles… in the player works either way.">
          <Switch on={st.auto} label="Look for missing subtitles automatically" onChange={(auto) => save({ ...st, auto })} disabled={off} />
        </Row>
        <Row label="SDH (for the deaf and hard of hearing)" note="Subtitles that also describe sounds and music.">
          <select className="cv-select" value={st.sdh} disabled={off} onChange={(e) => save({ ...st, sdh: e.target.value as SubtitleSettings["sdh"] })}>
            {(Object.keys(SDH_LABEL) as SubtitleSettings["sdh"][]).map((k) => (
              <option key={k} value={k}>
                {SDH_LABEL[k]}
              </option>
            ))}
          </select>
        </Row>
        <Row label="Also download forced subtitles" note="The few lines for foreign-language dialogue, when a film has them.">
          <Switch on={st.forced} label="Also download forced subtitles" onChange={(forced) => save({ ...st, forced })} disabled={off} />
        </Row>
        <Row label="Sync downloaded subtitles to the audio" note="Lines each download up with when people speak, so they don't run early or late.">
          <Switch on={st.sync} label="Sync downloaded subtitles to the audio" onChange={(sync) => save({ ...st, sync })} disabled={off} />
        </Row>
      </fieldset>
      {view.subscribed && c ? (
        <Row
          label="Status"
          note={
            <>
              From {view.provider} through the CineVault Cache. {c.downloaded} downloaded ({c.downloaded_today} today) · {c.to_check} to check ·{" "}
              {c.waiting} to try again later · {c.gave_up} not found.
              {w?.current ? ` Looking at ${w.current.split("/").pop()}.` : ""}
              {w?.waiting ? ` ${w.waiting}.` : ""}
              {w?.paused_until ? ` Paused until ${new Date(w.paused_until).toLocaleString()}.` : ""}
              {w?.last_error ? ` Last problem: ${w.last_error}` : ""}
            </>
          }
        >
          <button
            type="button"
            className="cv-btn"
            disabled={!c.waiting && !c.gave_up}
            onClick={async () => {
              try {
                await api.retrySubtitles();
                toast("Looking again for everything not found");
                load();
              } catch (e) {
                setProblem((e as Error).message);
              }
            }}
          >
            Try again now
          </button>
        </Row>
      ) : null}
    </div>
  );
}

/** Chosen languages as chips, in order, with a menu to add one. */
export function LanguagePicker({
  value,
  all,
  onChange,
  disabled,
}: {
  value: string[];
  all: SubtitleLanguage[];
  onChange: (v: string[]) => void;
  disabled?: boolean;
}) {
  return (
    <div className="lang-picker" aria-label={`Languages: ${languageNames(value, all) || "none"}`}>
      {value.map((code) => (
        <span key={code} className="lang-picker__chip">
          {all.find((l) => l.code === code)?.name ?? code}
          <button type="button" aria-label={`Take away ${code}`} disabled={disabled} onClick={() => onChange(value.filter((c) => c !== code))}>
            ×
          </button>
        </span>
      ))}
      <select
        className="cv-select lang-picker__add"
        value=""
        disabled={disabled || value.length >= 10}
        onChange={(e) => e.target.value && onChange([...value, e.target.value])}
      >
        <option value="">Add a language…</option>
        {all
          .filter((l) => !value.includes(l.code))
          .map((l) => (
            <option key={l.code} value={l.code}>
              {l.name}
            </option>
          ))}
      </select>
    </div>
  );
}
