import { useEffect, useRef, useState, type DragEvent, type KeyboardEvent, type ReactNode } from "react";
import { api, type ArtChoices, type ArtKind, type ArtOption, type Title, type TitleEdit } from "../api";
import { fieldLabel, formatSize, itemNoun, matchSource, sized, titleKind } from "../format";
import { Dialog } from "./Dialog";
import { Icon } from "./Icon";
import { toast } from "./Toast";
import { applyFilePlans, FilesPanel } from "./FileMoves";
import { canMoveFiles, planProblem, plannedMoves, startPlans, type FilePlan } from "../fileMoves";
import { navigate } from "../router";

// The Edit dialog, as Plex's: sections down the side, a padlock by every
// field (changing a field locks it, so lookups and the CineVault Cache leave
// it alone), and poster and background pickers with the source's images,
// an upload, drag and drop, or a URL. Nothing is saved until Save changes.

/** The form's values as text, one per field. Lists (genres, directors) are
 *  joined with LIST_SEP so names with commas survive. */
export type Draft = Record<string, string>;
export const LIST_SEP = "\u001f";

export function draftOf(t: Title): Draft {
  return {
    name: t.name,
    sort_name: t.sort_name ?? "",
    original_title: t.original_title ?? "",
    tagline: t.tagline ?? "",
    artist: t.artist ?? "",
    year: t.year ? String(t.year) : "",
    overview: t.overview ?? "",
    genres: (t.genres ?? []).join(LIST_SEP),
    directors: (t.directors ?? []).join(LIST_SEP),
    series: t.series ?? "",
    series_index: t.series_index ? String(t.series_index) : "",
    narrator: t.narrator ?? "",
    publisher: t.publisher ?? "",
    content_rating: t.content_rating ?? "",
  };
}

/** A list field's names: split on LIST_SEP, or on commas and semicolons when
 *  typed by hand. */
export function listOf(v: string): string[] {
  const parts = v.includes(LIST_SEP) || !/[,;]/.test(v) ? v.split(LIST_SEP) : v.split(/[,;]/);
  return parts.map((x) => x.trim()).filter(Boolean);
}

/** The General section's fields for a kind of title, in order. */
export function generalFields(mediaType: string): string[] {
  switch (mediaType) {
    case "movie":
    case "tv":
      return ["name", "sort_name", "original_title", "year", "content_rating", "tagline", "overview"];
    case "music":
      return ["name", "sort_name", "artist", "year", "content_rating", "overview"];
    case "musicvideo":
      return ["name", "sort_name", "artist", "year", "content_rating"];
    case "book":
      return ["name", "sort_name", "artist", "series", "series_index", "year", "content_rating", "overview"];
    case "audiobook":
      return ["name", "sort_name", "artist", "narrator", "series", "series_index", "year", "content_rating", "overview"];
    case "comic":
      return ["name", "sort_name", "publisher", "year", "content_rating", "overview"];
  }
  return ["name", "sort_name", "year", "content_rating", "overview"];
}

/** The Tags section's lists. */
export function tagFields(mediaType: string): string[] {
  return mediaType === "movie" || mediaType === "tv" ? ["genres", "directors"] : ["genres"];
}

const listFields = new Set(["genres", "directors"]);

/** The changes between the title and the form, as an edit to send. */
export function editFromDraft(t: Title, d: Draft): TitleEdit {
  const before = draftOf(t);
  const e: TitleEdit = {};
  const fields = [...generalFields(t.media_type), ...tagFields(t.media_type)];
  for (const f of fields) {
    if (d[f] === undefined) continue;
    const v = d[f].trim();
    if (listFields.has(f)) {
      const now = listOf(d[f]);
      if (now.join(LIST_SEP) === listOf(before[f]).join(LIST_SEP)) continue;
      (e as Record<string, string[]>)[f] = now;
      continue;
    }
    if (v === (before[f] ?? "").trim()) continue;
    switch (f) {
      case "year":
        e.year = v ? Number.parseInt(v, 10) || 0 : 0;
        break;
      case "series_index":
        e.series_index = v ? Number.parseFloat(v) || 0 : 0;
        break;
      default:
        (e as Record<string, string>)[f] = v;
    }
  }
  return e;
}

/** Problems with the form, for the person to fix before saving. */
export function draftProblems(d: Draft): string[] {
  const out: string[] = [];
  if (!d.name?.trim()) out.push("A title needs a name.");
  const y = d.year?.trim();
  if (y && (!/^\d{4}$/.test(y) || +y < 1800 || +y > 2200)) out.push("The year is four digits between 1800 and 2200, or empty.");
  const n = d.series_index?.trim();
  if (n && !(Number.parseFloat(n) >= 0)) out.push("The number in the series is a number.");
  return out;
}

/** The locks to keep after saving: the padlocks as set, every field edited
 *  (editing locks it), and the art a person chose. "" sort title unlocks. */
export function locksAfter(t: Title, padlocks: Set<string>, e: TitleEdit, art: { poster: boolean; background: boolean }): string[] {
  const out = new Set(padlocks);
  for (const f of Object.keys(e)) out.add(f === "series_index" ? "series_index" : f);
  if (e.sort_name === "") out.delete("sort_name");
  out.delete("poster");
  out.delete("backdrop");
  if (art.poster) out.add("poster");
  if (art.background) out.add("backdrop");
  void t;
  return [...out].sort();
}

type Section = "general" | "tags" | "poster" | "background" | "files" | "info" | "advanced";

/** What the picker will do on Save. */
type ArtChange = { kind: "keep" } | { kind: "url"; url: string } | { kind: "file"; file: File; preview: string } | { kind: "reset" };

export function EditTitleDialog({ title, onClose, onSaved }: { title: Title; onClose: () => void; onSaved: () => void }) {
  const [section, setSection] = useState<Section>("general");
  const [draft, setDraft] = useState<Draft>(() => draftOf(title));
  const [padlocks, setPadlocks] = useState(() => new Set((title.locked_fields ?? []).filter((f) => f !== "poster" && f !== "backdrop")));
  const [locked, setLocked] = useState(!!title.locked);
  const [art, setArt] = useState<Record<ArtKind, ArtChange>>({ poster: { kind: "keep" }, background: { kind: "keep" } });
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [plans, setPlans] = useState<Record<number, FilePlan>>(() => startPlans(title));

  const set = (f: string, v: string) => {
    setDraft((d) => ({ ...d, [f]: v }));
    // Changing a field locks it, as in Plex.
    setPadlocks((p) => (p.has(f) ? p : new Set(p).add(f)));
  };
  const togglePadlock = (f: string) =>
    setPadlocks((p) => {
      const n = new Set(p);
      if (n.has(f)) n.delete(f);
      else n.add(f);
      return n;
    });

  async function save() {
    const problems = draftProblems(draft);
    if (problems.length) {
      setError(problems.join(" "));
      setSection("general");
      return;
    }
    const filesProblem = planProblem(title, plans);
    if (filesProblem) {
      setError(filesProblem);
      setSection("files");
      return;
    }
    setSaving(true);
    setError("");
    try {
      const e = editFromDraft(title, draft);
      if (Object.keys(e).length) await api.editTitle(title.id, e);
      const custom = { poster: !!title.poster_custom, background: !!title.backdrop_custom };
      for (const kind of ["poster", "background"] as ArtKind[]) {
        const c = art[kind];
        if (c.kind === "url") {
          await api.setArt(title.id, kind, c.url);
          custom[kind] = true;
        } else if (c.kind === "file") {
          await api.uploadArt(title.id, kind, c.file);
          custom[kind] = true;
        } else if (c.kind === "reset") {
          await api.clearArt(title.id, kind);
          custom[kind] = false;
        }
      }
      const fields = locksAfter(title, padlocks, e, custom);
      const before = [...(title.locked_fields ?? [])].sort();
      if (locked !== !!title.locked || fields.join() !== before.join()) {
        await api.setLocks(title.id, { locked, fields });
      }
      const moving = plannedMoves(title, plans).length > 0;
      const goTo = moving ? await applyFilePlans(title, plans) : undefined;
      if (!moving) toast(`${draft.name.trim() || title.name} is saved.`);
      onClose();
      if (goTo) navigate(`/libraries/${title.library_id}/titles/${goTo}`);
      else onSaved();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setSaving(false);
    }
  }

  const sections: { id: Section; label: string; icon: string }[] = [
    { id: "general", label: "General", icon: "lines" },
    { id: "tags", label: "Tags", icon: "tag" },
    { id: "poster", label: title.media_type === "music" || title.media_type === "book" || title.media_type === "audiobook" || title.media_type === "comic" ? "Cover" : "Poster", icon: "image" },
    { id: "background", label: "Background", icon: "image" },
    ...(canMoveFiles(title.media_type) ? [{ id: "files" as Section, label: "Files", icon: "folders" }] : []),
    { id: "info", label: "Info", icon: "about" },
    { id: "advanced", label: "Advanced", icon: "settings" },
  ];

  return (
    <Dialog
      title={`Edit ${title.name}`}
      wide
      onClose={onClose}
      footer={
        <>
          {error ? (
            <p className="edit-error" role="alert">
              {error}
            </p>
          ) : null}
          <button type="button" className="cv-btn" onClick={onClose}>
            Cancel
          </button>
          <button type="button" className="cv-btn cv-btn--primary" onClick={save} disabled={saving}>
            {saving ? "Saving…" : "Save changes"}
          </button>
        </>
      }
    >
      <div className="edit">
        <nav className="edit__nav" aria-label="Edit sections">
          {sections.map((s) => (
            <button key={s.id} type="button" className={`edit__navitem${section === s.id ? " is-current" : ""}`} aria-current={section === s.id || undefined} onClick={() => setSection(s.id)}>
              <Icon name={s.icon} />
              {s.label}
            </button>
          ))}
        </nav>
        <div className="edit__panel">
          {section === "general" ? (
            <div className="edit__fields">
              {generalFields(title.media_type).map((f) => (
                <Field key={f} field={f} title={title} locked={padlocks.has(f)} onLock={() => togglePadlock(f)} wide={f === "overview" || f === "tagline" || f === "name" || f === "sort_name" || f === "original_title"}>
                  {f === "overview" ? (
                    <textarea id={`edit-${f}`} rows={6} value={draft[f]} onChange={(e) => set(f, e.target.value)} />
                  ) : (
                    <input
                      id={`edit-${f}`}
                      value={draft[f]}
                      inputMode={f === "year" || f === "series_index" ? "decimal" : undefined}
                      placeholder={f === "sort_name" ? "Sorts by the title" : f === "content_rating" ? "PG-13, 12A, 16… for this server's region" : undefined}
                      onChange={(e) => set(f, e.target.value)}
                    />
                  )}
                </Field>
              ))}
            </div>
          ) : section === "tags" ? (
            <div className="edit__fields">
              {tagFields(title.media_type).map((f) => (
                <Field key={f} field={f} title={title} locked={padlocks.has(f)} onLock={() => togglePadlock(f)} wide>
                  <Chips id={`edit-${f}`} values={listOf(draft[f])} onChange={(v) => set(f, v.join(LIST_SEP))} placeholder={f === "genres" ? "Add a genre" : "Add a director"} />
                </Field>
              ))}
              <p className="cv-caption">Writers, producers, countries and collections: soon.</p>
            </div>
          ) : section === "poster" || section === "background" ? (
            <ArtPicker key={section} title={title} kind={section} change={art[section]} onChange={(c) => setArt((a) => ({ ...a, [section]: c }))} />
          ) : section === "files" ? (
            <FilesPanel title={title} plans={plans} onChange={setPlans} />
          ) : section === "info" ? (
            <Info title={title} />
          ) : (
            <div className="edit__fields">
              <label className="edit-switch">
                <input type="checkbox" checked={locked} onChange={(e) => setLocked(e.target.checked)} />
                <span>
                  <strong>Lock the whole title</strong>
                  <span className="cv-caption">Nothing changes it automatically: no lookups, no Match again, no CineVault Cache records.</span>
                </span>
              </label>
              <Soon label="Metadata language" note="Which language lookups use for this title's title and description." />
              <Soon label="Use original title" note="Show the original title instead of the translated one." />
              <Soon label="Credits detection" note="Mark where the end credits start, to offer the next item." />
            </div>
          )}
        </div>
      </div>
    </Dialog>
  );
}

/** A field with its padlock. */
function Field({ field, title, locked, onLock, wide, children }: { field: string; title: Title; locked: boolean; onLock: () => void; wide?: boolean; children: ReactNode }) {
  const label = fieldLabel(field, title.media_type);
  return (
    <div className={`edit-field${wide ? " is-wide" : ""}`}>
      <label htmlFor={`edit-${field}`}>{label}</label>
      <div className="edit-field__row">
        <button
          type="button"
          className={`edit-lock${locked ? " is-locked" : ""}`}
          aria-pressed={locked}
          aria-label={locked ? `${label} is kept as set; unlock it` : `Lock ${label.toLowerCase()}`}
          title={locked ? "Kept as set: lookups and the CineVault Cache won't change it. Click to unlock." : "Lookups and the CineVault Cache may change this. Click to lock."}
          onClick={onLock}
        >
          <Icon name={locked ? "lock" : "unlock"} />
        </button>
        {children}
      </div>
    </div>
  );
}

/** A list of names as removable chips, with a box to add more. */
function Chips({ id, values, onChange, placeholder }: { id: string; values: string[]; onChange: (v: string[]) => void; placeholder: string }) {
  const [text, setText] = useState("");
  const add = () => {
    const names = text.split(/[,;]/).map((x) => x.trim()).filter(Boolean);
    const next = [...values];
    for (const n of names) if (!next.some((v) => v.toLowerCase() === n.toLowerCase())) next.push(n);
    if (names.length) onChange(next);
    setText("");
  };
  const onKey = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Enter" || e.key === ",") {
      e.preventDefault();
      add();
    } else if (e.key === "Backspace" && !text && values.length) {
      onChange(values.slice(0, -1));
    }
  };
  return (
    <div className="chips">
      {values.map((v) => (
        <span key={v} className="chip">
          <button type="button" aria-label={`Remove ${v}`} onClick={() => onChange(values.filter((x) => x !== v))}>
            ×
          </button>
          {v}
        </span>
      ))}
      <input id={id} value={text} placeholder={placeholder} onChange={(e) => setText(e.target.value)} onKeyDown={onKey} onBlur={add} />
    </div>
  );
}

/** Poster or background: the source's images, an upload, or a URL. */
function ArtPicker({ title, kind, change, onChange }: { title: Title; kind: ArtKind; change: ArtChange; onChange: (c: ArtChange) => void }) {
  const [choices, setChoices] = useState<ArtChoices | null>(null);
  const [error, setError] = useState("");
  const [urlOpen, setUrlOpen] = useState(false);
  const [url, setUrl] = useState("");
  const [dragging, setDragging] = useState(false);
  const fileInput = useRef<HTMLInputElement>(null);
  const wide = kind === "background" || title.media_type === "musicvideo";
  const square = kind === "poster" && (title.media_type === "music" || title.media_type === "audiobook");

  useEffect(() => {
    let stale = false;
    api.art(title.id, kind).then(
      (c) => !stale && setChoices(c),
      (e: Error) => !stale && setError(e.message),
    );
    return () => {
      stale = true;
    };
  }, [title.id, kind]);

  const pickFile = (f: File | undefined) => {
    if (!f) return;
    if (!/^image\/(jpeg|png|webp)$/.test(f.type)) {
      setError("Choose a JPEG, PNG or WebP image.");
      return;
    }
    if (f.size > 20 * 1024 * 1024) {
      setError("That image is over 20 MB.");
      return;
    }
    setError("");
    onChange({ kind: "file", file: f, preview: URL.createObjectURL(f) });
  };
  const onDrop = (e: DragEvent) => {
    e.preventDefault();
    setDragging(false);
    pickFile(e.dataTransfer.files?.[0]);
  };

  // What will show after Save.
  const current = choices?.current;
  const shown =
    change.kind === "url" ? change.url : change.kind === "file" ? change.preview : change.kind === "reset" ? undefined : current;
  const options: ArtOption[] = [...(choices?.options ?? [])];
  // The art shown now, when it isn't one of the source's (an upload, a URL,
  // the file's own cover), comes first so it can be chosen back.
  if (current && !options.some((o) => o.url === current)) options.unshift({ url: current, thumb_url: current, source: choices?.custom ? "Chosen before" : "Now" });

  return (
    <div
      className={`art${dragging ? " is-dragging" : ""}`}
      onDragOver={(e) => {
        e.preventDefault();
        setDragging(true);
      }}
      onDragLeave={() => setDragging(false)}
      onDrop={onDrop}
    >
      <div className="art__bar">
        <button type="button" className="cv-linkish art__action" onClick={() => fileInput.current?.click()}>
          Choose an image
        </button>
        <span aria-hidden="true">·</span>
        <span>drag and drop</span>
        <span aria-hidden="true">·</span>
        <button type="button" className="cv-linkish art__action" onClick={() => setUrlOpen((o) => !o)}>
          Enter a URL
        </button>
        {choices?.custom && change.kind !== "reset" ? (
          <>
            <span aria-hidden="true">·</span>
            <button type="button" className="cv-linkish art__action" onClick={() => onChange({ kind: "reset" })}>
              Use the automatic {kind}
            </button>
          </>
        ) : null}
        <input ref={fileInput} type="file" accept="image/jpeg,image/png,image/webp" hidden onChange={(e) => pickFile(e.target.files?.[0])} />
      </div>
      {urlOpen ? (
        <form
          className="art__url"
          onSubmit={(e) => {
            e.preventDefault();
            const u = url.trim();
            if (!/^https?:\/\/\S+$/i.test(u)) {
              setError("Enter an address starting with http:// or https://.");
              return;
            }
            setError("");
            onChange({ kind: "url", url: u });
            setUrlOpen(false);
          }}
        >
          <input value={url} onChange={(e) => setUrl(e.target.value)} placeholder="https://…" aria-label="Image URL" autoFocus />
          <button className="cv-btn cv-btn--small" type="submit">
            Use
          </button>
        </form>
      ) : null}
      {error ? <p className="cv-hint is-problem">{error}</p> : null}
      {choices?.error ? <p className="cv-hint is-problem">{choices.error}</p> : null}
      {change.kind !== "keep" ? (
        <p className="cv-caption art__pending">
          {change.kind === "reset"
            ? `The automatic ${kind} comes back when you save.`
            : change.kind === "file"
              ? `${change.file.name} (${formatSize(change.file.size)}) is uploaded when you save.`
              : "This image is used when you save."}{" "}
          <button type="button" className="cv-linkish" onClick={() => onChange({ kind: "keep" })}>
            Undo
          </button>
        </p>
      ) : null}

      {change.kind === "file" ? (
        <div className={`art__grid${wide ? " is-wide" : ""}${square ? " is-square" : ""}`}>
          <figure className="art__choice is-current">
            <img src={change.preview} alt="Your image" />
            <figcaption>Your image</figcaption>
          </figure>
        </div>
      ) : null}

      {choices === null && !error ? <p className="cv-sub">Loading images…</p> : null}
      {choices && options.length === 0 && change.kind !== "file" ? (
        <p className="cv-sub art__empty">
          {matchSource(titleKind(title)) && title.match_status === "matched"
            ? `${matchSource(titleKind(title))} has no ${kind === "poster" ? "other covers" : "backgrounds"} for this ${itemNoun(titleKind(title), 1)}.`
            : `No ${kind}s to choose from.`}{" "}
          Choose an image, drop one here or enter a URL.
        </p>
      ) : null}
      {options.length ? (
        <div className={`art__grid${wide ? " is-wide" : ""}${square ? " is-square" : ""}`} role="listbox" aria-label={`${kind}s`}>
          {options.map((o) => {
            const selected = o.url === shown;
            return (
              <button
                key={o.url}
                type="button"
                role="option"
                aria-selected={selected}
                className={`art__choice${selected ? " is-current" : ""}`}
                onClick={() => onChange(o.url === current && change.kind !== "reset" ? { kind: "keep" } : { kind: "url", url: o.url })}
                title={[o.source, o.label, o.width && o.height ? `${o.width}×${o.height}` : ""].filter(Boolean).join(" · ")}
              >
                <ArtThumb option={o} />
                <span className="art__meta">
                  {o.source}
                  {o.label ? ` · ${o.label}` : ""}
                  {selected ? <span className="art__check">✓</span> : null}
                </span>
              </button>
            );
          })}
        </div>
      ) : null}
    </div>
  );
}

function ArtThumb({ option }: { option: ArtOption }) {
  const [src, setSrc] = useState(sized(option.thumb_url || option.url, 342) ?? option.url);
  return <img src={src} alt="" loading="lazy" referrerPolicy="no-referrer" onError={() => src !== option.url && setSrc(option.url)} />;
}

function Info({ title }: { title: Title }) {
  const ids: [string, string | number | undefined][] = [
    ["TMDb", title.tmdb_id],
    ["IMDb", title.imdb_id],
    ["MusicBrainz recording", title.mbid],
    ["MusicBrainz release group", title.mb_release_group_id],
    ["Open Library work", title.ol_work_id],
    ["Google Books volume", title.google_books_id],
    ["Audible ASIN", title.asin],
    ["ISBN", title.isbn],
  ];
  const files = title.editions.flatMap((e) => e.versions.map((v) => ({ e, v })));
  return (
    <dl className="edit-info">
      <dt>Kind</dt>
      <dd>{itemNoun(titleKind(title), 1)}</dd>
      <dt>Matched</dt>
      <dd>
        {title.match_status === "matched" ? `Yes, on ${title.match_source || matchSource(titleKind(title)) || "its source"}` : title.match_status.replace("_", " ")}
        {title.match_error ? ` (${title.match_error})` : ""}
      </dd>
      {ids
        .filter(([, v]) => v)
        .map(([k, v]) => (
          <div key={k} className="edit-info__pair">
            <dt>{k}</dt>
            <dd>
              <code>{v}</code>
            </dd>
          </div>
        ))}
      <dt>CineVault Cache</dt>
      <dd>{title.cache_state ?? "none"}</dd>
      <dt>Added</dt>
      <dd>{title.added_at ? new Date(title.added_at).toLocaleString() : "—"}</dd>
      <dt>Files</dt>
      <dd>
        {files.length ? (
          <ul className="edit-info__files">
            {files.map(({ e, v }) => (
              <li key={v.id}>
                <code>{v.path}</code>
                <span className="cv-caption">
                  {" "}
                  {e.display_name} · {formatSize(v.size_bytes)}
                  {v.missing ? " · missing" : ""}
                </span>
              </li>
            ))}
          </ul>
        ) : (
          "None"
        )}
      </dd>
    </dl>
  );
}

function Soon({ label, note }: { label: string; note: string }) {
  return (
    <div className="edit-soon">
      <div>
        <strong>{label}</strong> <span className="cv-menu__soon">Soon</span>
      </div>
      <span className="cv-caption">{note}</span>
    </div>
  );
}
