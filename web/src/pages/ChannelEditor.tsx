import { useContext, useEffect, useMemo, useState } from "react";
import { api, type Channel, type ChannelGroup, type ChannelOrder, type ChannelSave, type ChannelScope } from "../api";
import { LibrariesContext } from "../components/Overlays";
import { toast } from "../components/Toast";
import { ORDER_LABEL, channelLibraries, emptyRules, sizeLine, useChannels } from "../channels";
import { navigate } from "../router";
import { useOptionalProfile } from "./AuthGate";

/** Making or changing a channel: its name, who it's for, its rules (any
 *  libraries, mixed), its order, and what it would play. */
export function ChannelEditor({ channelId }: { channelId: number }) {
  const libraries = channelLibraries(useContext(LibrariesContext) ?? []);
  const { list, reload } = useChannels();
  const who = useOptionalProfile();
  const admin = !who || who.profile.is_admin || who.profile.kind === "owner";
  const [form, setForm] = useState<ChannelSave | null>(channelId ? null : {
    name: "",
    scope: "personal",
    share_with: "everyone",
    picks: [],
    rules: emptyRules(),
    record_history: false,
  });
  const [original, setOriginal] = useState<Channel | null>(null);
  const [people, setPeople] = useState<{ id: number; name: string; kind: string }[]>([]);
  const [preview, setPreview] = useState<{ items: number; seconds: number; rating?: string } | null>(null);
  const [previewProblem, setPreviewProblem] = useState("");
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    if (!channelId) return;
    api.channel(channelId).then(
      (c) => {
        setOriginal(c);
        setForm({ name: c.name, number: c.number, scope: c.scope, share_with: c.share_with, picks: c.picks, rules: c.rules, record_history: c.record_history });
      },
      (e: Error) => toast(e.message, true),
    );
  }, [channelId]);
  useEffect(() => {
    api.channelPeople().then(setPeople, () => {});
  }, []);
  // What the rules would play, as they change.
  const rulesKey = JSON.stringify(form?.rules);
  useEffect(() => {
    if (!form || !form.rules.groups.every((g) => g.libraries.length)) {
      setPreview(null);
      return;
    }
    const t = window.setTimeout(() => {
      api.previewChannel(form.rules).then(
        (p) => {
          setPreview(p);
          setPreviewProblem("");
        },
        (e: Error) => setPreviewProblem(e.message),
      );
    }, 300);
    return () => window.clearTimeout(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [rulesKey]);

  const scale = list?.scale ?? [];
  const genres = useMemo(() => {
    const set = new Set<string>();
    for (const g of form?.rules.groups ?? []) for (const x of g.genres ?? []) set.add(x);
    return [...set];
  }, [form]);

  if (!form) return <p className="cv-caption">Loading…</p>;
  const set = (patch: Partial<ChannelSave>) => setForm({ ...form, ...patch });
  const setGroup = (i: number, patch: Partial<ChannelGroup>) =>
    set({ rules: { ...form.rules, groups: form.rules.groups.map((g, j) => (j === i ? { ...g, ...patch } : g)) } });
  const num = (v: string) => (v.trim() === "" ? undefined : Math.max(0, Math.round(Number(v)) || 0));

  const save = async () => {
    setSaving(true);
    try {
      const c = await api.saveChannel({ ...form, number: admin ? form.number : undefined }, channelId || undefined);
      reload();
      toast(channelId ? `${c.name} is saved.` : `Channel ${c.number}, ${c.name}, is on.`);
      navigate(`/channels/${c.id}`);
    } catch (e) {
      toast((e as Error).message, true);
    } finally {
      setSaving(false);
    }
  };
  const remove = async () => {
    if (!original || !confirm(`Delete ${original.name}? People who added it lose it too.`)) return;
    try {
      await api.deleteChannel(original.id);
      reload();
      navigate("/guide");
    } catch (e) {
      toast((e as Error).message, true);
    }
  };

  return (
    <section className="channel-editor" aria-label={channelId ? "Edit channel" : "New channel"}>
      <header className="cv-page-head">
        <h1 className="cv-page-title">{channelId ? "Edit channel" : "New channel"}</h1>
      </header>

      <div className="cv-panel channel-editor__panel">
        <div className="channel-editor__row">
          <label className="cv-field">
            <span>Name</span>
            <input className="cv-input" value={form.name} maxLength={80} onChange={(e) => set({ name: e.target.value })} placeholder="80s Music Videos" autoFocus />
          </label>
          {admin ? (
            <label className="cv-field channel-editor__number">
              <span>Number</span>
              <input className="cv-input" inputMode="numeric" value={form.number ?? ""} onChange={(e) => set({ number: num(e.target.value) })} placeholder="Next free" />
            </label>
          ) : null}
        </div>

        <fieldset className="channel-editor__set">
          <legend>Who it's for</legend>
          {(
            [
              ["personal", "Just me"],
              ["shared", "Shared: others can add it"],
              ...(admin ? [["server", "Everyone on this server"]] : []),
            ] as [ChannelScope, string][]
          ).map(([v, label]) => (
            <label key={v} className="channel-editor__choice">
              <input type="radio" name="scope" checked={form.scope === v} onChange={() => set({ scope: v })} />
              {label}
            </label>
          ))}
          {form.scope === "shared" ? (
            <div className="channel-editor__share">
              <label className="channel-editor__choice">
                <input type="radio" name="share" checked={form.share_with === "everyone"} onChange={() => set({ share_with: "everyone" })} />
                Everyone (not guests)
              </label>
              <label className="channel-editor__choice">
                <input type="radio" name="share" checked={form.share_with === "picked"} onChange={() => set({ share_with: "picked" })} />
                Picked people
              </label>
              {form.share_with === "picked" ? (
                <div className="channel-editor__people">
                  {people.length === 0 ? <span className="cv-caption">Nobody else is on this server yet.</span> : null}
                  {people.map((p) => (
                    <label key={p.id} className="channel-editor__choice">
                      <input
                        type="checkbox"
                        checked={form.picks.includes(p.id)}
                        onChange={(e) => set({ picks: e.target.checked ? [...form.picks, p.id] : form.picks.filter((x) => x !== p.id) })}
                      />
                      {p.name}
                      {p.kind === "guest" ? <span className="cv-caption"> (guest)</span> : null}
                    </label>
                  ))}
                </div>
              ) : null}
            </div>
          ) : null}
        </fieldset>

        <fieldset className="channel-editor__set">
          <legend>What it plays</legend>
          <p className="cv-caption">Anything matching any of these. Mix libraries of any kind: films, TV, music videos and music.</p>
          {form.rules.groups.map((g, i) => (
            <div key={i} className="channel-group">
              <div className="channel-group__head">
                <strong>{i === 0 ? "Play" : "Or"}</strong>
                {form.rules.groups.length > 1 ? (
                  <button
                    type="button"
                    className="cv-btn cv-btn--small"
                    onClick={() => set({ rules: { ...form.rules, groups: form.rules.groups.filter((_, j) => j !== i) } })}
                  >
                    Remove
                  </button>
                ) : null}
              </div>
              <div className="channel-group__libs">
                {libraries.map((l) => (
                  <label key={l.id} className="channel-editor__choice">
                    <input
                      type="checkbox"
                      checked={g.libraries.includes(l.id)}
                      onChange={(e) => setGroup(i, { libraries: e.target.checked ? [...g.libraries, l.id] : g.libraries.filter((x) => x !== l.id) })}
                    />
                    {l.name}
                  </label>
                ))}
              </div>
              <div className="channel-group__fields">
                <label className="cv-field">
                  <span>Genres (any of)</span>
                  <input
                    className="cv-input"
                    list="channel-genres"
                    defaultValue={(g.genres ?? []).join(", ")}
                    onBlur={(e) =>
                      setGroup(i, {
                        genres: e.target.value
                          .split(",")
                          .map((x) => x.trim())
                          .filter(Boolean),
                      })
                    }
                    placeholder="Rock, Pop"
                  />
                </label>
                <label className="cv-field">
                  <span>Years</span>
                  <span className="channel-range">
                    <input className="cv-input" inputMode="numeric" value={g.year_from ?? ""} onChange={(e) => setGroup(i, { year_from: num(e.target.value) })} placeholder="1980" aria-label="From year" />
                    –
                    <input className="cv-input" inputMode="numeric" value={g.year_to ?? ""} onChange={(e) => setGroup(i, { year_to: num(e.target.value) })} placeholder="1989" aria-label="To year" />
                  </span>
                </label>
                <label className="cv-field">
                  <span>Length (minutes)</span>
                  <span className="channel-range">
                    <input className="cv-input" inputMode="numeric" value={g.min_minutes ?? ""} onChange={(e) => setGroup(i, { min_minutes: num(e.target.value) })} placeholder="Any" aria-label="Shortest" />
                    –
                    <input className="cv-input" inputMode="numeric" value={g.max_minutes ?? ""} onChange={(e) => setGroup(i, { max_minutes: num(e.target.value) })} placeholder="Any" aria-label="Longest" />
                  </span>
                </label>
              </div>
            </div>
          ))}
          <datalist id="channel-genres">
            {genres.map((x) => (
              <option key={x} value={x} />
            ))}
          </datalist>
          <button type="button" className="cv-btn cv-btn--small" onClick={() => set({ rules: { ...form.rules, groups: [...form.rules.groups, { libraries: [] }] } })}>
            + Or also play…
          </button>
        </fieldset>

        <fieldset className="channel-editor__set">
          <legend>How it plays</legend>
          <div className="channel-group__fields">
            <label className="cv-field">
              <span>Order</span>
              <select className="cv-select" value={form.rules.order} onChange={(e) => set({ rules: { ...form.rules, order: e.target.value as ChannelOrder } })}>
                {(Object.keys(ORDER_LABEL) as ChannelOrder[]).map((o) => (
                  <option key={o} value={o}>
                    {ORDER_LABEL[o]}
                  </option>
                ))}
              </select>
            </label>
            <label className="cv-field">
              <span>Rated up to</span>
              <select className="cv-select" value={form.rules.rated_up_to ?? ""} onChange={(e) => set({ rules: { ...form.rules, rated_up_to: e.target.value || undefined } })}>
                <option value="">Any rating</option>
                {scale.map((r) => (
                  <option key={r.rating} value={r.rating}>
                    {r.rating}
                  </option>
                ))}
              </select>
            </label>
          </div>
          {form.rules.rated_up_to ? (
            <label className="channel-editor__choice">
              <input type="checkbox" checked={!!form.rules.include_unrated} onChange={(e) => set({ rules: { ...form.rules, include_unrated: e.target.checked } })} />
              Include titles with no rating (most music is unrated)
            </label>
          ) : null}
          <label className="channel-editor__choice">
            <input type="checkbox" checked={form.record_history} onChange={(e) => set({ record_history: e.target.checked })} />
            Record plays in History (nothing is ever marked watched)
          </label>
        </fieldset>

        <p className="channel-preview" aria-live="polite">
          {previewProblem
            ? previewProblem
            : preview
              ? `Plays ${sizeLine(preview)}${preview.rating ? ` · rated up to ${preview.rating}` : ""}.`
              : "Choose libraries to see what it would play."}
        </p>
        <div className="cv-actions">
          <button type="button" className="cv-btn cv-btn--primary" onClick={save} disabled={saving || !form.name.trim() || !form.rules.groups.every((g) => g.libraries.length)}>
            {saving ? "Saving…" : channelId ? "Save" : "Make the channel"}
          </button>
          <button type="button" className="cv-btn" onClick={() => history.back()}>
            Cancel
          </button>
          {original?.editable ? (
            <button type="button" className="cv-btn dup-delete" onClick={remove}>
              Delete channel
            </button>
          ) : null}
        </div>
      </div>
    </section>
  );
}
