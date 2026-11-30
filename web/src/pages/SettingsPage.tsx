import { useCallback, useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { api, type CacheSettings, type CacheStatus, type Health, type Library, type MatchResult, type ScanResult } from "../api";
import { JobProgress, useJobs } from "../components/Jobs";
import { isActive, jobFor } from "../jobs";
import { formatDate, itemNoun, timeAgo, canRematch, matchSource } from "../format";
import { Icon } from "../components/Icon";
import { linkTo, type SettingsSection } from "../router";
import { rematchSummary, scanSummary } from "./LibraryPage";
import { KINDS } from "./SetupPage";
import { OverlayDesigner } from "../components/OverlayDesigner";
import { DeleteLibrary, deletedSummary, keptSummary } from "../components/DeleteLibrary";
import { Dialog } from "../components/Dialog";
import type { Kept, MetadataKey, MetadataSources } from "../api";
import { MyAccountSection, UsersSection } from "../components/AccountSettings";
import { useOptionalProfile } from "./AuthGate";
import { RATING_REGIONS } from "../regions";
import { AGE_BANDS } from "../components/RateTitles";
import { LibraryAnalysis } from "../components/LibraryAnalysis";
import type { AnalysisSettings } from "../api";
import { TASK_TEXT, fingerprintCounts, librarySummary, overrideNote, taskLabel, tasksFor } from "../analysis";

/** The groups of Settings, listed down the side as in Plex and Jellyfin. */
const SECTIONS: { id: SettingsSection; label: string; icon: string; blurb: string; everyone?: boolean }[] = [
  { id: "general", label: "General", icon: "server", blurb: "This server: version, database and metadata" },
  { id: "libraries", label: "Libraries", icon: "folders", blurb: "Folders, scanning and adding libraries" },
  { id: "analysis", label: "Analysis", icon: "analysis", blurb: "Work done on your files after a scan. Each library can choose for itself" },
  { id: "metadata", label: "Metadata", icon: "key", blurb: "The keys this server uses to look titles up" },
  { id: "playback", label: "Playback", icon: "playback", blurb: "Converting video for players that need it" },
  { id: "cache", label: "CineVault Cache", icon: "cache", blurb: "Edition details, your subscription and sharing" },
  { id: "users", label: "Users", icon: "users", blurb: "Everyone who uses this server" },
  { id: "account", label: "My account", icon: "user", blurb: "Your PIN and password", everyone: true },
  { id: "about", label: "About", icon: "about", blurb: "This server, and where its information comes from", everyone: true },
];

export function SettingsPage({
  section,
  libraries,
  onLibrariesChanged,
}: {
  section: SettingsSection;
  libraries: Library[] | null;
  onLibrariesChanged?: () => void;
}) {
  // Members see their own account and About; admins see everything.
  const who = useOptionalProfile();
  const shown = SECTIONS.filter((s) => s.everyone || !who || who.profile.is_admin);
  const current = shown.find((s) => s.id === section) ?? shown[0];
  // On phones the groups are a row that scrolls: keep the current one in view.
  const currentLink = useRef<HTMLAnchorElement>(null);
  useEffect(() => {
    currentLink.current?.scrollIntoView?.({ block: "nearest", inline: "nearest" });
  }, [current.id]);
  if (who?.profile.kind === "child") {
    return (
      <div className="cv-notice">
        <p>Settings are for grown-ups.</p>
      </div>
    );
  }
  return (
    <section className="cv-settings" aria-labelledby="settings-title">
      <div className="cv-settings__head">
        <h1 id="settings-title" className="cv-page-title">
          Settings
        </h1>
      </div>
      <nav className="cv-settings-nav" aria-label="Settings">
        {shown.map((s) => (
          <a
            key={s.id}
            ref={s.id === current.id ? currentLink : undefined}
            className={`cv-settings-nav__item${s.id === current.id ? " is-current" : ""}`}
            aria-current={s.id === current.id ? "page" : undefined}
            {...linkTo(`/settings/${s.id}`)}
          >
            <Icon name={s.icon} />
            <span>{s.label}</span>
          </a>
        ))}
      </nav>
      <div className="cv-settings__panel">
        <h2 className="cv-section-title">{current.label}</h2>
        <p className="cv-caption settings-blurb">{current.blurb}</p>
        {current.id === "general" ? (
          <GeneralSettings />
        ) : current.id === "libraries" ? (
          <LibrarySettings libraries={libraries} onChanged={onLibrariesChanged} />
        ) : current.id === "analysis" ? (
          <AnalysisSection libraries={libraries} />
        ) : current.id === "metadata" ? (
          <MetadataKeysSection />
        ) : current.id === "playback" ? (
          <PlaybackSettings />
        ) : current.id === "cache" ? (
          <CacheSettingsSection />
        ) : current.id === "users" ? (
          <UsersSection />
        ) : current.id === "account" ? (
          <MyAccountSection />
        ) : (
          <AboutSection />
        )}
      </div>
    </section>
  );
}

/** Where CineVault's information comes from. The providers' terms ask for
 *  these credits; they used to be the footer of every page. */
export const ATTRIBUTIONS: { name: string; url: string; what: string; note?: string }[] = [
  {
    name: "TMDb",
    url: "https://www.themoviedb.org",
    what: "Movie and TV information and images",
    note: "This product uses the TMDB API but is not endorsed or certified by TMDB.",
  },
  { name: "MusicBrainz", url: "https://musicbrainz.org", what: "Music and music video information" },
  { name: "Cover Art Archive", url: "https://coverartarchive.org", what: "Album covers" },
  { name: "Open Library", url: "https://openlibrary.org", what: "Book and audiobook information" },
  { name: "Google Books", url: "https://books.google.com", what: "Books and audiobooks Open Library doesn't have" },
  { name: "Audible", url: "https://www.audible.com", what: "Audiobooks with an Audible ID in their files, when turned on" },
  { name: "TheTVDB", url: "https://thetvdb.com", what: "Shows' DVD, absolute and other episode orders, when a key is set" },
  { name: "Comic Vine", url: "https://comicvine.gamespot.com", what: "Comic information" },
];

function AboutSection() {
  const { health } = useHealth();
  return (
    <>
      <div className="cv-settings-group">
        <Row label="CineVault" note="A media server that knows every cut of every film you own.">
          {health ? <span className="cv-setting__value">{health.version}</span> : null}
        </Row>
        <h3 className="cv-settings-subhead">Information from</h3>
        {ATTRIBUTIONS.map((a) => (
          <Row
            key={a.name}
            label={
              <a href={a.url} target="_blank" rel="noreferrer">
                {a.name}
              </a>
            }
            note={a.note ? `${a.what}. ${a.note}` : `${a.what}.`}
          />
        ))}
      </div>
    </>
  );
}

/** A setting: name and explanation on the left, its control on the right. */
function Row({ label, note, children, problem }: { label: ReactNode; note?: ReactNode; children?: ReactNode; problem?: boolean }) {
  return (
    <div className="cv-setting">
      <div className="cv-setting__text">
        <div className="cv-setting__label">{label}</div>
        {note ? <div className={`cv-setting__note${problem ? " is-problem" : ""}`}>{note}</div> : null}
      </div>
      {children ? <div className="cv-setting__control">{children}</div> : null}
    </div>
  );
}

/** An on/off switch. */
function Switch({ on, onChange, label, disabled }: { on: boolean; onChange: (on: boolean) => void; label: string; disabled?: boolean }) {
  return (
    <button type="button" role="switch" aria-checked={on} aria-label={label} className="cv-switch" disabled={disabled} onClick={() => onChange(!on)}>
      <span className="cv-switch__thumb" />
    </button>
  );
}

function useHealth() {
  const [health, setHealth] = useState<Health | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    // Health answers 503 when degraded, with the same body; show it either way.
    fetch("/api/health")
      .then((r) => r.json())
      .then((h: Health) => setHealth(h))
      .catch(() => setError("Can't reach the CineVault server. Check that it's running."));
  }, []);
  return { health, error };
}

function GeneralSettings() {
  const { health, error } = useHealth();
  if (error) return <Notice text={error} />;
  if (!health) return <p className="cv-caption">Loading…</p>;
  return (
    <div className="cv-settings-group">
      <Row label="Version" note="The build this server is running.">
        <span className="cv-setting__value">{health.version}</span>
      </Row>
      <RatingRegionRow />
      <ExplicitAgeRow />
      <Row
        label="Database"
        note={health.database.reachable ? `PostgreSQL, schema version ${health.database.schema_version}.` : health.database.error}
        problem={!health.database.reachable}
      >
        <StatusChip ok={health.database.reachable} okText="Connected" badText="Not reachable" />
      </Row>
      <Row
        label="Movie and TV information"
        note={
          health.metadata.tmdb_configured
            ? "Titles are matched to TMDb for posters, descriptions and cast."
            : "No TMDb token: titles aren't matched. Set CINEVAULT_TMDB_TOKEN (in ~/.config/cinevault/tmdb.env) and restart."
        }
        problem={!health.metadata.tmdb_configured}
      >
        <StatusChip ok={health.metadata.tmdb_configured} okText="TMDb" badText="Not set up" />
      </Row>
      <Row label="Music information" note="Albums are looked up on MusicBrainz, with covers from the Cover Art Archive. No key needed.">
        <StatusChip ok okText="On" badText="" />
      </Row>
      <Row
        label="Book and audiobook information"
        note="An ISBN in the file first, then Open Library, then Google Books for books Open Library doesn't have. Only Open Library details are shared with the CineVault Cache; Google Books details stay on this server and are credited on the title's page."
      >
        <StatusChip ok okText="On" badText="" />
      </Row>
      <AudibleRow />
      <Row
        label="Comic information"
        note={
          health.metadata.comicvine_configured
            ? "Comic series are looked up on Comic Vine for covers, publishers and descriptions."
            : "No Comic Vine key: comics keep what ComicInfo.xml and file names say. Get a free key at comicvine.gamespot.com/api, put CINEVAULT_COMICVINE_KEY in ~/.config/cinevault/comicvine.env and restart."
        }
      >
        <StatusChip ok={health.metadata.comicvine_configured} okText="Comic Vine" badText="Not set up" />
      </Row>
    </div>
  );
}

/** Where a metadata key comes from, in words. */
export function keyOrigin(k: MetadataKey): string {
  switch (k.from) {
    case "yours":
      return k.hint ? `Your key, ending ${k.hint}` : "Your key";
    case "env":
      return "From the server's environment";
    case "builtin":
      return "Built into CineVault";
    default:
      return "Not set";
  }
}

/** Settings → Metadata (decision 0004): each source's key, built in unless
 *  you set your own. Keys are never shown again once saved. */
function MetadataKeysSection() {
  const [keys, setKeys] = useState<MetadataKey[] | null>(null);
  const [drafts, setDrafts] = useState<Record<string, string>>({});
  const [result, setResult] = useState<{ id: string; text: string; problem?: boolean } | null>(null);
  useEffect(() => {
    api.metadataKeys().then(setKeys, () => setKeys([]));
  }, []);
  if (!keys) return null;
  async function save(k: MetadataKey) {
    const value = (drafts[k.id] ?? "").trim();
    if (!value) return;
    try {
      setKeys(await api.setMetadataKey(k.id, value));
      setDrafts({ ...drafts, [k.id]: "" });
      setResult({ id: k.id, text: "Saved. It's used from the next lookup." });
    } catch (e) {
      setResult({ id: k.id, text: (e as Error).message, problem: true });
    }
  }
  async function clear(k: MetadataKey) {
    try {
      setKeys(await api.clearMetadataKey(k.id));
      setResult({ id: k.id, text: k.has_builtin ? "Removed. The built-in key applies again." : "Removed." });
    } catch (e) {
      setResult({ id: k.id, text: (e as Error).message, problem: true });
    }
  }
  return (
    <div className="cv-settings-group">
      <p className="cv-caption">
        CineVault comes with keys for these sources, so nothing needs setting up. If you have your own, set it here: it's used instead, at once.
        A key saved here isn't shown again. A source with no key at all starts working after the server restarts.
      </p>
      {keys.map((k) => (
        <Row
          key={k.id}
          label={k.name}
          problem={result?.id === k.id && !!result.problem}
          note={
            <>
              {k.what}{" "}
              <a href={k.get_url} target="_blank" rel="noreferrer">
                Get a key
              </a>
              <span className="settings-key-origin">{keyOrigin(k)}</span>
              {result?.id === k.id ? <span className={`settings-result${result.problem ? " is-problem" : ""}`}>{result.text}</span> : null}
            </>
          }
        >
          <div className="settings-key">
            <input
              type="password"
              className="cv-input"
              autoComplete="off"
              spellCheck={false}
              placeholder={k.from === "yours" ? "Replace your key" : "Your own key"}
              aria-label={`${k.name} key`}
              value={drafts[k.id] ?? ""}
              onChange={(e) => setDrafts({ ...drafts, [k.id]: e.target.value })}
              onKeyDown={(e) => {
                if (e.key === "Enter") void save(k);
              }}
            />
            <button className="cv-btn cv-btn--small" onClick={() => void save(k)} disabled={!(drafts[k.id] ?? "").trim()}>
              Save
            </button>
            {k.from === "yours" ? (
              <button className="cv-btn cv-btn--small cv-btn--danger-quiet" onClick={() => void clear(k)}>
                Remove
              </button>
            ) : null}
          </div>
        </Row>
      ))}
    </div>
  );
}

/** How often "not found" titles are looked up again: days, and how it reads. */
export const RETRY_CHOICES: [number, string][] = [
  [1, "Every day"],
  [7, "Every week"],
  [14, "Every two weeks"],
  [30, "Every month"],
  [0, "Never"],
];

export { RATING_REGIONS } from "../regions";

/** The country whose age ratings (R, 15, FSK 16) are shown and filtered. */
function RatingRegionRow() {
  const [region, setRegion] = useState<string | null>(null);
  const [problem, setProblem] = useState("");
  const [custom, setCustom] = useState(false);
  useEffect(() => {
    api.display().then((d) => setRegion(d.rating_region), () => setRegion(null));
  }, []);
  if (region === null) return null;
  const known = RATING_REGIONS.some(([code]) => code === region) && !custom;
  async function save(code: string) {
    code = code.trim().toUpperCase();
    if (!/^[A-Z]{2}$/.test(code)) return;
    const before = region;
    setProblem("");
    setRegion(code);
    try {
      setRegion((await api.setDisplay({ rating_region: code })).rating_region);
    } catch (e) {
      setRegion(before);
      setProblem((e as Error).message);
    }
  }
  return (
    <Row
      label="Rating region"
      problem={!!problem}
      note={
        <>
          Which country's age ratings (G, PG-13, R; 12, 15, 18…) titles show, on their pages and posters, and in library filters. They come from
          TMDb, or from the CineVault Cache with a subscription.
          {problem ? <span className="settings-result is-problem">{problem}</span> : null}
        </>
      }
    >
      <select className="cv-select" aria-label="Rating region" value={known ? region : "other"} onChange={(e) => {
          setCustom(e.target.value === "other");
          if (e.target.value !== "other") save(e.target.value);
        }}>
        {RATING_REGIONS.map(([code, name]) => (
          <option key={code} value={code}>
            {name}
          </option>
        ))}
        <option value="other">{known || custom ? "Other…" : `Other (${region})`}</option>
      </select>
      {!known ? (
        <input
          className="cv-input region-code"
          aria-label="Country code"
          defaultValue={region}
          maxLength={2}
          size={3}
          onBlur={(e) => save(e.target.value)}
          onKeyDown={(e) => e.key === "Enter" && save((e.target as HTMLInputElement).value)}
        />
      ) : null}
    </Row>
  );
}

/** What music and music videos marked explicit count as for age limits. */
function ExplicitAgeRow() {
  const [age, setAge] = useState<number | null>(null);
  const [problem, setProblem] = useState("");
  useEffect(() => {
    api.display().then((d) => setAge(d.explicit_age ?? 18), () => setAge(null));
  }, []);
  if (age === null) return null;
  async function save(n: number) {
    const before = age;
    setProblem("");
    setAge(n);
    try {
      setAge((await api.setDisplay({ explicit_age: n })).explicit_age ?? n);
    } catch (e) {
      setAge(before);
      setProblem((e as Error).message);
    }
  }
  return (
    <Row
      label="Explicit music counts as"
      problem={!!problem}
      note={
        <>
          Songs and music videos marked explicit (by their edition, their tags or "(Explicit)" in their names) are hidden from accounts whose age
          limit is below this. Albums keep their clean songs.
          {problem ? <span className="settings-result is-problem">{problem}</span> : null}
        </>
      }
    >
      <select className="cv-select" aria-label="Explicit music counts as" value={age} onChange={(e) => save(Number(e.target.value))}>
        {[13, 16, 17, 18].map((n) => (
          <option key={n} value={n}>
            {n}+
          </option>
        ))}
      </select>
    </Row>
  );
}

/** Audible for audiobooks whose files carry an ASIN: off unless turned on. */
function AudibleRow() {
  const [sources, setSources] = useState<MetadataSources | null>(null);
  const [problem, setProblem] = useState("");
  useEffect(() => {
    api.sources().then(setSources, () => setSources(null));
  }, []);
  if (!sources) return null;
  async function set(on: boolean) {
    setProblem("");
    setSources({ audible: on });
    try {
      setSources(await api.saveSources({ audible: on }));
    } catch (e) {
      setSources({ audible: !on });
      setProblem((e as Error).message);
    }
  }
  return (
    <Row
      label="Audible for audiobooks"
      problem={!!problem}
      note={
        <>
          Audiobooks whose file name or tags carry an Audible ID (ASIN), such as <code>[asin-B08G9PRS1K]</code>, are looked up on Audible first:
          narrator, series and number, cover. This uses Audible's own catalogue, which Amazon doesn't publish for other apps; turn it on only if
          you're comfortable with that. What comes from it stays on this server.
          {problem ? <span className="settings-result is-problem">{problem}</span> : null}
        </>
      }
    >
      <Switch on={sources.audible} label="Look audiobooks up on Audible" onChange={set} />
    </Row>
  );
}

/** Settings → Analysis: each task on or off for the server. Libraries
 *  override it from Settings → Libraries. */
function AnalysisSection({ libraries }: { libraries: Library[] | null }) {
  const [settings, setSettings] = useState<AnalysisSettings | null>(null);
  const [problem, setProblem] = useState("");
  const load = useCallback(() => {
    api.analysis().then(setSettings, (e) => setProblem((e as Error).message));
  }, []);
  useEffect(load, [load]);
  if (!settings) return problem ? <Notice text={problem} onRetry={load} /> : <p className="cv-caption">Loading…</p>;

  async function set(id: string, on: boolean) {
    setProblem("");
    setSettings((x) => x && { ...x, tasks: x.tasks.map((t) => (t.id === id ? { ...t, on } : t)) });
    try {
      setSettings(await api.setAnalysis({ [id]: on }));
    } catch (e) {
      setProblem((e as Error).message);
      load();
    }
  }

  const prints = settings.fingerprints;
  return (
    <div className="cv-settings-group">
      {problem ? <p className="settings-notice">{problem}</p> : null}
      {settings.tasks.map((t) => {
        const text = TASK_TEXT[t.id];
        const others = overrideNote(t, libraries ?? []);
        const status = t.id === "fingerprint" && prints ? fingerprintCounts(prints.files) : "";
        const waiting = t.id === "fingerprint" && prints?.waiting && prints.waiting !== "turned off" ? prints.waiting : "";
        const lastError = t.id === "fingerprint" ? prints?.worker?.last_error : "";
        return (
          <Row
            key={t.id}
            label={
              <>
                {taskLabel(t.id)} {t.built ? null : <span className="cv-chip cv-chip--info">Coming later</span>}
              </>
            }
            problem={!!waiting || !!lastError}
            note={
              <>
                {text?.note} {text?.off}
                {others ? <span className="settings-result">{others}.</span> : null}
                {status ? <span className="settings-result">{status}</span> : null}
                {waiting ? <span className="settings-result is-problem">Waiting: {waiting}.</span> : null}
                {lastError ? <span className="settings-result is-problem">Last problem: {lastError}</span> : null}
              </>
            }
          >
            <Switch on={t.on} label={taskLabel(t.id)} disabled={!t.built} onChange={(v) => set(t.id, v)} />
          </Row>
        );
      })}
      <p className="cv-caption settings-blurb">
        These are the server's settings. A library can turn any task on or off for itself: Settings → Libraries → Analysis.
      </p>
    </div>
  );
}

function StatusChip({ ok, okText, badText }: { ok: boolean; okText: string; badText: string }) {
  return <span className={`cv-chip ${ok ? "cv-chip--added" : "cv-chip--removed"}`}>{ok ? okText : badText}</span>;
}

function LibrarySettings({ libraries, onChanged }: { libraries: Library[] | null; onChanged?: () => void }) {
  const [designing, setDesigning] = useState<Library | null>(null);
  const { jobs, start } = useJobs();
  const [results, setResults] = useState<Record<number, { text: string; problem?: boolean }>>({});
  const [preferLocal, setPreferLocal] = useState<Record<number, boolean>>({});
  const [retryDays, setRetryDays] = useState<Record<number, number>>({});
  const [unrated, setUnrated] = useState<Record<number, number | null>>({});
  const [analysisTasks, setAnalysisTasks] = useState<AnalysisSettings["tasks"]>([]);
  const [choosing, setChoosing] = useState<Library | null>(null);
  useEffect(() => {
    api.analysis().then((a) => setAnalysisTasks(a.tasks), () => setAnalysisTasks([]));
  }, []);
  async function setUnratedAge(lib: Library, age: number | null) {
    setUnrated((x) => ({ ...x, [lib.id]: age }));
    try {
      await api.updateLibrary(lib.id, { unrated_min_age: age });
      onChanged?.();
    } catch (e) {
      setUnrated((x) => ({ ...x, [lib.id]: lib.unrated_min_age ?? null }));
      setResults((x) => ({ ...x, [lib.id]: { text: (e as Error).message, problem: true } }));
    }
  }
  async function setRetry(lib: Library, days: number) {
    setRetryDays((x) => ({ ...x, [lib.id]: days }));
    try {
      await api.updateLibrary(lib.id, { retry_not_found_days: days });
      onChanged?.();
    } catch (e) {
      setRetryDays((x) => ({ ...x, [lib.id]: lib.retry_not_found_days ?? 7 }));
      setResults((x) => ({ ...x, [lib.id]: { text: (e as Error).message, problem: true } }));
    }
  }
  const [deleting, setDeleting] = useState<Library | null>(null);
  const [notice, setNotice] = useState("");
  const [kept, setKept] = useState<Kept | null>(null);
  const [forgetting, setForgetting] = useState(false);
  const loadKept = useCallback(() => {
    api.kept().then(setKept, () => setKept(null));
  }, []);
  useEffect(loadKept, [loadKept]);
  if (!libraries) return <p className="cv-caption">Loading…</p>;

  async function forget() {
    try {
      await api.forgetKept();
      setNotice("Forgot what deleted libraries kept.");
    } catch (e) {
      setNotice((e as Error).message);
    }
    setForgetting(false);
    loadKept();
  }

  async function setPrefer(lib: Library, on: boolean) {
    setPreferLocal((x) => ({ ...x, [lib.id]: on }));
    try {
      const saved = await api.updateLibrary(lib.id, { prefer_local_metadata: on });
      setPreferLocal((x) => ({ ...x, [lib.id]: saved.prefer_local_metadata }));
    } catch (e) {
      setPreferLocal((x) => ({ ...x, [lib.id]: !on }));
      setResults((x) => ({ ...x, [lib.id]: { text: (e as Error).message, problem: true } }));
    }
  }

  // Scans and matches run in the background; each row shows its progress,
  // then what the last one did.
  async function run(lib: Library, what: "scan" | "rematch") {
    setResults((x) => {
      const next = { ...x };
      delete next[lib.id];
      return next;
    });
    try {
      await start(() => (what === "scan" ? api.scan(lib.id) : api.rematch(lib.id)));
    } catch (e) {
      setResults((x) => ({ ...x, [lib.id]: { text: (e as Error).message, problem: true } }));
    }
  }

  function lastResult(lib: Library): { text: string; problem?: boolean } | undefined {
    const j = jobFor(jobs, lib.id);
    if (!j || isActive(j)) return undefined;
    if (j.state === "failed") return { text: j.error ?? "Failed", problem: true };
    if (j.state === "stopped") return { text: "Stopped. What was done is kept." };
    if (j.kind === "scan") return { text: scanSummary(j.result as ScanResult, lib.media_type) };
    const m = j.result as MatchResult;
    return { text: rematchSummary(m, lib.media_type), problem: !!m.error };
  }

  return (
    <div className="cv-settings-group">
      {notice ? <p className="settings-notice">{notice}</p> : null}
      {libraries.map((lib) => {
        const kind = KINDS.find((k) => k.type === lib.media_type);
        const res = results[lib.id] ?? lastResult(lib);
        const job = jobFor(jobs, lib.id);
        const busy = !!job && isActive(job);
        return [
          <Row
            key={lib.id}
            label={
              <span className="settings-lib-name">
                <Icon name={lib.media_type} /> {lib.name}
              </span>
            }
            note={
              <>
                {kind?.label ?? itemNoun(lib.media_type, 2)} · {lib.paths.join(", ")}
                {busy && job ? <JobProgress job={job} compact /> : res ? <span className={`settings-result${res.problem ? " is-problem" : ""}`}>{res.text}</span> : null}
              </>
            }
          >
            <a className="cv-btn cv-btn--small" {...linkTo(`/libraries/${lib.id}`)}>
              Open
            </a>
            {canRematch(lib.media_type) ? (
              <button
                className="cv-btn cv-btn--small"
                onClick={() => run(lib, "rematch")}
                disabled={busy}
                title={`Look every title up on ${matchSource(lib.media_type)} again (locked titles are left alone)`}
              >
                {busy && job?.kind === "rematch" ? "Matching…" : "Match again"}
              </button>
            ) : null}
            <button className="cv-btn cv-btn--small" onClick={() => run(lib, "scan")} disabled={busy}>
              {busy && job?.kind === "scan" ? "Scanning…" : "Scan now"}
            </button>
            <button className="cv-btn cv-btn--small cv-btn--danger-quiet" onClick={() => setDeleting(lib)} disabled={busy && job?.state === "running"}>
              Delete…
            </button>
          </Row>,
          <div key={`${lib.id}-local`} className="cv-setting settings-sub">
            <div className="cv-setting__text">
              <div className="cv-setting__label">Prefer what the files say</div>
              <div className="cv-setting__note">
                {(preferLocal[lib.id] ?? lib.prefer_local_metadata)
                  ? `Tags, embedded details and file names win${matchSource(lib.media_type) ? `; ${matchSource(lib.media_type)} only fills in what's missing` : ""}.`
                  : `${matchSource(lib.media_type) || "Looked-up details"} win${matchSource(lib.media_type) ? "s" : ""} over the files. Fields you edit by hand are always kept.`}
              </div>
            </div>
            <div className="cv-setting__control">
              <Switch
                on={preferLocal[lib.id] ?? lib.prefer_local_metadata}
                label={`Prefer what the files say in ${lib.name}`}
                onChange={(v) => setPrefer(lib, v)}
              />
            </div>
          </div>,
          matchSource(lib.media_type) ? (
            <div key={`${lib.id}-retry`} className="cv-setting settings-sub">
              <div className="cv-setting__text">
                <div className="cv-setting__label">Look up titles not found again</div>
                <div className="cv-setting__note">
                  {matchSource(lib.media_type)} adds titles all the time, so titles it didn't have are looked up again on this schedule.
                </div>
              </div>
              <div className="cv-setting__control">
                <select
                  className="cv-select"
                  aria-label={`How often ${lib.name} looks up titles not found again`}
                  value={retryDays[lib.id] ?? lib.retry_not_found_days ?? 7}
                  onChange={(e) => setRetry(lib, Number(e.target.value))}
                >
                  {RETRY_CHOICES.map(([days, label]) => (
                    <option key={days} value={days}>
                      {label}
                    </option>
                  ))}
                </select>
              </div>
            </div>
          ) : null,
          <div key={`${lib.id}-unrated`} className="cv-setting settings-sub">
            <div className="cv-setting__text">
              <div className="cv-setting__label">Titles with no rating count as</div>
              <div className="cv-setting__note">
                For accounts with an age limit. Titles rated by hand, by their files or by a source keep their own rating; this is for the rest.
                "Hidden" keeps them from anyone with a limit until they're rated.
              </div>
            </div>
            <div className="cv-setting__control">
              <select
                className="cv-select"
                aria-label={`What ${lib.name}'s titles with no rating count as`}
                value={String((lib.id in unrated ? unrated[lib.id] : lib.unrated_min_age) ?? "")}
                onChange={(e) => setUnratedAge(lib, e.target.value === "" ? null : Number(e.target.value))}
              >
                <option value="">Hidden</option>
                {AGE_BANDS.map((b) => (
                  <option key={b.age} value={b.age}>
                    {b.label}
                  </option>
                ))}
              </select>
            </div>
          </div>,
          tasksFor(analysisTasks, lib.media_type).length > 0 ? (
            <div key={`${lib.id}-analysis`} className="cv-setting settings-sub">
              <div className="cv-setting__text">
                <div className="cv-setting__label">Analysis</div>
                <div className="cv-setting__note">{librarySummary(analysisTasks, lib)}</div>
              </div>
              <div className="cv-setting__control">
                <button className="cv-btn cv-btn--small" onClick={() => setChoosing(lib)}>
                  Choose…
                </button>
              </div>
            </div>
          ) : null,
          <div key={`${lib.id}-overlays`} className="cv-setting settings-sub">
            <div className="cv-setting__text">
              <div className="cv-setting__label">Poster overlays</div>
              <div className="cv-setting__note">
                {lib.poster_overlays ? "Your own layout." : "The default layout."} What the posters show in each corner and down the sides: quality, edition, ratings and more.
              </div>
            </div>
            <div className="cv-setting__control">
              <button className="cv-btn cv-btn--small" onClick={() => setDesigning(lib)}>
                Design…
              </button>
            </div>
          </div>,
        ];
      })}
      {choosing ? (
        <LibraryAnalysis library={choosing} tasks={analysisTasks} onClose={() => setChoosing(null)} onSaved={() => onChanged?.()} />
      ) : null}
      {designing ? <OverlayDesigner library={designing} onClose={() => setDesigning(null)} onSaved={() => onChanged?.()} /> : null}
      {deleting ? (
        <DeleteLibrary
          library={deleting}
          onClose={() => setDeleting(null)}
          onDeleted={(d) => {
            setNotice(deletedSummary(d, deleting));
            setDeleting(null);
            onChanged?.();
            loadKept();
          }}
        />
      ) : null}
      {forgetting ? (
        <Dialog
          title="Forget what was kept?"
          subtitle="Rebuilt libraries won't get these details, posters, progress or layouts back. This can't be undone."
          onClose={() => setForgetting(false)}
          footer={
            <>
              <button className="cv-btn" onClick={() => setForgetting(false)}>
                Cancel
              </button>
              <button className="cv-btn cv-btn--danger" onClick={forget}>
                Forget
              </button>
            </>
          }
        >
          <p className="cv-caption">{kept ? keptSummary(kept) : null}</p>
        </Dialog>
      ) : null}
      {libraries.length === 0 ? <p className="cv-caption">No libraries yet.</p> : null}
      {kept && keptSummary(kept) ? (
        <div className="cv-setting settings-kept">
          <div className="cv-setting__text">
            <div className="cv-setting__label">Kept from deleted libraries</div>
            <div className="cv-setting__note">{keptSummary(kept)}</div>
          </div>
          <div className="cv-setting__control">
            <button className="cv-btn cv-btn--small" onClick={() => setForgetting(true)}>
              Forget…
            </button>
          </div>
        </div>
      ) : null}
      <div className="cv-settings-footer">
        <a className="cv-btn" {...linkTo("/setup")}>
          <Icon name="plus" /> Add a library
        </a>
      </div>
    </div>
  );
}

function PlaybackSettings() {
  const { health, error } = useHealth();
  if (error) return <Notice text={error} />;
  if (!health) return <p className="cv-caption">Loading…</p>;
  const pb = health.playback;
  const ff = health.transcode.ffmpeg;
  const gpus = health.transcode.gpus ?? [];
  return (
    <div className="cv-settings-group">
      <Row
        label="Converting video"
        note={
          pb.ready
            ? `When a player can't play a file as it is, it's converted with ${pb.encoder}${pb.device ? ` on the ${pb.device}` : ""}.${pb.note ? ` ${pb.note}` : ""}`
            : `Only files a player supports will play. ${pb.note ?? ""}`
        }
        problem={!pb.ready}
      >
        <StatusChip ok={pb.ready} okText={pb.device ? "GPU" : "Ready"} badText="Unavailable" />
      </Row>
      <Row label="FFmpeg" note={ff.found ? `${ff.version ?? "Found"} · ${ff.path}` : ff.error ?? "Not found."} problem={!ff.found}>
        <StatusChip ok={ff.found} okText="Found" badText="Missing" />
      </Row>
      <Row
        label="Graphics cards"
        note={gpus.length ? gpus.map((g) => `${g.name} (${Math.round(g.memory_mib / 1024)} GB, driver ${g.driver})`).join("; ") : "None found: converting uses the processor."}
      />
      <Row
        label="Encoders"
        note={
          ff.encoders.length
            ? ff.encoders.map((e) => `${e.name}${e.usable ? "" : " (not working)"}`).join(", ")
            : "None listed."
        }
      />
      <p className="cv-caption settings-footnote">
        These come from the server's start-up checks. To change them, set <code>CINEVAULT_TRANSCODE_MODE</code> and related settings, then
        restart.
      </p>
    </div>
  );
}

function Notice({ text, onRetry }: { text: string; onRetry?: () => void }) {
  return (
    <div className="cv-notice cv-notice--error" role="alert">
      <p>{text}</p>
      {onRetry ? (
        <button className="cv-btn" onClick={onRetry}>
          Try again
        </button>
      ) : null}
    </div>
  );
}

const INTERVALS: { value: CacheSettings["check_interval"]; label: string }[] = [
  { value: "1h", label: "Every hour" },
  { value: "6h", label: "Every 6 hours" },
  { value: "24h", label: "Once a day" },
  { value: "168h", label: "Once a week" },
  { value: "manual", label: "Only when I check" },
];

function CacheSettingsSection() {
  const [status, setStatus] = useState<CacheStatus | null>(null);
  const [error, setError] = useState("");
  const [saveError, setSaveError] = useState("");
  const [checkRequested, setCheckRequested] = useState(false);
  const poll = useRef<number | undefined>(undefined);

  const load = useCallback(async () => {
    try {
      const s = await api.cache();
      setStatus(s);
      setError("");
      return s;
    } catch (e) {
      setError((e as Error).message);
      return null;
    }
  }, []);

  useEffect(() => {
    load();
    return () => window.clearTimeout(poll.current);
  }, [load]);

  // While a check runs, refresh every few seconds so the counts move.
  useEffect(() => {
    window.clearTimeout(poll.current);
    if (status?.checking || checkRequested) {
      poll.current = window.setTimeout(async () => {
        const s = await load();
        if (s && !s.checking) setCheckRequested(false);
      }, 2500);
    }
  }, [status, checkRequested, load]);

  async function save(next: CacheSettings) {
    if (!status) return;
    setSaveError("");
    const before = status;
    setStatus({ ...status, settings: next });
    try {
      await api.saveCacheSettings(next);
      if (next.enabled !== before.settings.enabled) {
        await load();
        if (next.enabled) setCheckRequested(true);
      }
    } catch (e) {
      setStatus(before);
      setSaveError((e as Error).message);
    }
  }

  async function checkNow() {
    setSaveError("");
    try {
      await api.checkCache();
      setCheckRequested(true);
    } catch (e) {
      setSaveError((e as Error).message);
    }
  }

  if (error) return <Notice text={error} onRetry={load} />;
  if (!status) return <p className="cv-caption">Loading…</p>;
  const on = status.settings.enabled;

  return (
    <div className="cv-settings-group">
      <Row
        label="Use the CineVault Cache"
        note={
          on
            ? "The cache knows which editions of a movie exist, how long each runs and what's different in each cut. Subscribers get it for every title in their library."
            : "Off: this server never contacts the CineVault Cache. Edition details you already have stay as they are."
        }
      >
        <Switch on={on} label="Use the CineVault Cache" onChange={(v) => save({ ...status.settings, enabled: v })} />
      </Row>

      {on ? (
        <>
          <h3 className="cv-settings-subhead">Subscription</h3>
          <TokenRow status={status} onChanged={async (checking) => {
            await load();
            if (checking) setCheckRequested(true);
          }} />
          {status.token_source ? <SubscriptionRow status={status} /> : null}

          {status.configured ? (
            <>
              <h3 className="cv-settings-subhead">Updates</h3>
              <Row
                label="Check for updates"
                note={
                  <>
                    {status.last_check && timeAgo(status.last_check) ? `Last checked ${timeAgo(status.last_check)}.` : "Not checked yet."}{" "}
                    {status.last_error && !status.checking ? <span className="is-problem">{status.last_error}</span> : null}
                    <span className="settings-result">
                      <Counts status={status} />
                    </span>
                  </>
                }
              >
                <select
                  aria-label="How often to check for updates"
                  className="cv-select"
                  value={status.settings.check_interval}
                  onChange={(e) => save({ ...status.settings, check_interval: e.target.value as CacheSettings["check_interval"] })}
                >
                  {INTERVALS.map((i) => (
                    <option key={i.value} value={i.value}>
                      {i.label}
                    </option>
                  ))}
                </select>
                <button className="cv-btn cv-btn--small" onClick={checkNow} disabled={status.checking || checkRequested}>
                  {status.checking || checkRequested ? "Checking…" : "Check now"}
                </button>
              </Row>
            </>
          ) : null}

          <h3 className="cv-settings-subhead">Sharing</h3>
          <Row
            label="Help build the CineVault Cache"
            note={
              <>
                Once a day, send which movies and shows you have, the editions in their file names, and how long each edition runs. That tells the
                cache which titles to research next, and your measured runtimes help confirm its figures. File names, folders and anything that
                identifies you or this server are never sent.
                {status.settings.share ? (
                  <span className="settings-result">
                    {status.last_share && timeAgo(status.last_share) ? `Last shared ${timeAgo(status.last_share)}.` : "Not shared yet."}
                    {status.last_share_error ? <span className="is-problem"> {status.last_share_error}</span> : null}
                  </span>
                ) : null}
              </>
            }
          >
            <Switch on={status.settings.share} label="Help build the CineVault Cache" onChange={(v) => save({ ...status.settings, share: v })} />
          </Row>
          <p className="cv-caption settings-footnote">Service: {status.url}</p>
        </>
      ) : null}

      {saveError ? (
        <p className="form-error" role="alert">
          {saveError}
        </p>
      ) : null}
    </div>
  );
}

/** The subscriber token: set by the environment, saved here, or a field to add one. */
function TokenRow({ status, onChanged }: { status: CacheStatus; onChanged: (checking: boolean) => void | Promise<void> }) {
  const [editing, setEditing] = useState(false);
  const [token, setToken] = useState("");
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState<{ text: string; problem: boolean } | null>(null);

  if (status.token_source === "environment") {
    return (
      <Row
        label="Token"
        note={
          <>
            Set by <code>CINEVAULT_CACHE_TOKEN</code> ({status.token_hint}). To manage it here instead, remove that line from{" "}
            <code>~/.config/cinevault/cache.env</code> and restart.
          </>
        }
      />
    );
  }

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (!token.trim()) return;
    setBusy(true);
    setMessage(null);
    try {
      const r = await api.saveCacheToken(token.trim());
      setToken("");
      setEditing(false);
      setMessage(r.note ? { text: r.note, problem: true } : { text: "Token saved. Looking your titles up now.", problem: false });
      await onChanged(true);
    } catch (err) {
      setMessage({ text: (err as Error).message, problem: true });
    } finally {
      setBusy(false);
    }
  }

  async function remove() {
    if (!window.confirm("Remove the token? Edition details you already have stay, but updates stop until you add one again.")) return;
    setBusy(true);
    setMessage(null);
    try {
      await api.clearCacheToken();
      setMessage({ text: "Token removed.", problem: false });
      await onChanged(false);
    } catch (err) {
      setMessage({ text: (err as Error).message, problem: true });
    } finally {
      setBusy(false);
    }
  }

  const saved = status.token_source === "saved";
  const note = (
    <>
      {saved ? `A token is saved (${status.token_hint}).` : "Paste the token from your CineVault Cache account. It's checked with the cache before it's saved, and it's never shown again."}
      {message ? <span className={`settings-result${message.problem ? " is-problem" : ""}`}>{message.text}</span> : null}
    </>
  );

  if (saved && !editing) {
    return (
      <Row label="Token" note={note}>
        <button className="cv-btn cv-btn--small" onClick={() => setEditing(true)} disabled={busy}>
          Replace
        </button>
        <button className="cv-btn cv-btn--small" onClick={remove} disabled={busy}>
          Remove
        </button>
      </Row>
    );
  }
  return (
    <Row label="Token" note={note}>
      <form className="settings-token" onSubmit={submit}>
        <input
          className="cv-input"
          type="password"
          autoComplete="off"
          spellCheck={false}
          placeholder="cvc_…"
          aria-label="CineVault Cache token"
          value={token}
          onChange={(e) => setToken(e.target.value)}
        />
        <button className="cv-btn cv-btn--small cv-btn--primary" disabled={busy || !token.trim()}>
          {busy ? "Checking…" : "Save"}
        </button>
        {saved ? (
          <button type="button" className="cv-btn cv-btn--small" onClick={() => setEditing(false)} disabled={busy}>
            Cancel
          </button>
        ) : null}
      </form>
    </Row>
  );
}

function SubscriptionRow({ status }: { status: CacheStatus }) {
  const sub = status.subscription;
  if (!sub) {
    return <Row label="Status" note={`Can't check the subscription right now: ${status.problem ?? "no answer"}`} problem />;
  }
  const active = sub.status === "active";
  return (
    <Row
      label="Status"
      note={
        <>
          {sub.server_label ? `This server is "${sub.server_label}". ` : ""}
          {active && sub.expires_at ? `Renews ${formatDate(sub.expires_at.slice(0, 10))}. ` : ""}
          {active ? "" : "Edition details you already have stay; updates stop until the subscription is renewed."}
        </>
      }
      problem={!active}
    >
      <StatusChip ok={active} okText="Subscribed" badText={sub.status === "lapsed" ? "Lapsed" : "Cancelled"} />
    </Row>
  );
}

function Counts({ status }: { status: CacheStatus }) {
  const c = status.counts;
  const parts = [
    c.cached ? `${c.cached} with edition details` : "",
    c.pending ? `${c.pending} being researched` : "",
    c.not_found ? `${c.not_found} the cache doesn't know yet` : "",
    c.none ? `${c.none} not looked up yet` : "",
    c.error ? `${c.error} couldn't be looked up` : "",
  ].filter(Boolean);
  if (!parts.length) return <>No matched movies or shows yet.</>;
  return <>Titles: {parts.join(", ")}.</>;
}
