import { DevicesList } from "./RemoteSettings";
import { useCallback, useEffect, useState, type FormEvent } from "react";
import { api, type AccessView, type Library, type User, type UserAccess } from "../api";
import { RATING_REGIONS } from "../regions";
import { Avatar, useOptionalProfile } from "../pages/AuthGate";
import { Dialog } from "./Dialog";
import { toast } from "./Toast";
import { Row, Switch } from "./SettingRow";
import { LOCK_CHOICES, type ProfileLock } from "../profileLock";

const KIND_LABELS: Record<User["kind"], string> = { owner: "Owner", member: "Member", child: "Child", guest: "Guest" };

/** Settings → Users (admins): everyone in the household, adding them,
 *  turning them off, resetting a forgotten password or PIN. */
export function UsersSection() {
  const who = useOptionalProfile();
  const me = who?.profile;
  const [users, setUsers] = useState<User[] | null>(null);
  const [problem, setProblem] = useState("");
  const [adding, setAdding] = useState(false);
  const [reset, setReset] = useState<{ user: User; what: "password" | "pin" } | null>(null);
  const [accessFor, setAccessFor] = useState<User | null>(null);

  const load = useCallback(() => {
    api.users().then(
      (u) => {
        setUsers(u);
        setProblem("");
      },
      (e: Error) => setProblem(e.message),
    );
  }, []);
  useEffect(load, [load]);

  const owner = me?.kind === "owner";
  // Mirrors the server: the owner manages anyone; an admin, non-admins.
  const canManage = (u: User) => owner || (!!me?.is_admin && u.kind !== "owner" && (!u.is_admin || u.id === me.id));

  async function act(fn: () => Promise<unknown>, done: string) {
    try {
      await fn();
      toast(done);
      load();
    } catch (e) {
      setProblem((e as Error).message);
    }
  }

  return (
    <div className="cv-settings-group">
      <p className="cv-caption">
        Adults sign devices in with their email and password and pick themselves on Who's watching with their PIN. Children are profiles on
        Who's watching, with no sign-in of their own. Guests sign in on their own devices and never show on yours. Admins change libraries and
        settings; Access… sets which libraries anyone else sees, and their age limit.
      </p>
      {me?.is_admin || owner ? <ProfileLockRows /> : null}
      {problem ? (
        <div className="cv-notice cv-notice--error" role="alert">
          <p>{problem}</p>
        </div>
      ) : null}
      {users === null ? (
        <p className="cv-caption">Loading…</p>
      ) : (
        <ul className="user-list">
          {users.map((u) => (
            <li key={u.id} className={`user-row${u.disabled ? " is-off" : ""}`}>
              <Avatar name={u.name} id={u.id} size="small" />
              <div className="user-row__text">
                <strong>
                  {u.name}
                  {u.id === me?.id ? <span className="cv-caption"> (you)</span> : null}
                </strong>
                <span className="cv-caption">
                  {[
                    u.email,
                    KIND_LABELS[u.kind] + (u.parent_id ? ` of ${users.find((p) => p.id === u.parent_id)?.name ?? "someone"}` : ""),
                    u.is_admin && u.kind !== "owner" ? "Admin" : "",
                    u.expires_at ? `Until ${lastDay(u.expires_at)}` : "",
                    u.disabled ? "Turned off" : "",
                    !u.has_pin && u.kind !== "child" && u.kind !== "guest" ? "No PIN" : "",
                  ]
                    .filter(Boolean)
                    .join(" · ")}
                </span>
              </div>
              {canManage(u) ? (
                <div className="user-row__actions">
                  {!u.is_admin && u.kind !== "owner" && u.id !== me?.id ? (
                    <button className="cv-btn cv-btn--small" onClick={() => setAccessFor(u)}>
                      Access…
                    </button>
                  ) : null}
                  {owner && u.kind === "member" ? (
                    <button
                      className="cv-btn cv-btn--small"
                      onClick={() => act(() => api.updateUser(u.id, { is_admin: !u.is_admin }), u.is_admin ? `${u.name} isn't an admin now` : `${u.name} is an admin now`)}
                    >
                      {u.is_admin ? "Remove admin" : "Make admin"}
                    </button>
                  ) : null}
                  <button className="cv-btn cv-btn--small" onClick={() => setReset({ user: u, what: "pin" })}>
                    Reset PIN
                  </button>
                  {u.kind !== "child" ? (
                    <button className="cv-btn cv-btn--small" onClick={() => setReset({ user: u, what: "password" })}>
                      Reset password
                    </button>
                  ) : null}
                  {u.kind !== "owner" && u.id !== me?.id ? (
                    <button
                      className="cv-btn cv-btn--small"
                      onClick={() => act(() => api.updateUser(u.id, { disabled: !u.disabled }), u.disabled ? `${u.name} can sign in again` : `${u.name} is signed out and turned off`)}
                    >
                      {u.disabled ? "Turn on" : "Turn off"}
                    </button>
                  ) : null}
                  {u.kind !== "owner" && u.id !== me?.id ? (
                    <button
                      className="cv-btn cv-btn--small cv-btn--danger"
                      onClick={() => {
                        if (window.confirm(`Remove ${u.name}'s account? They're signed out everywhere.`)) act(() => api.deleteUser(u.id), `${u.name} removed`);
                      }}
                    >
                      Remove
                    </button>
                  ) : null}
                </div>
              ) : null}
            </li>
          ))}
        </ul>
      )}
      {me?.is_admin ? (
        <div className="cv-actions">
          <button className="cv-btn cv-btn--primary" onClick={() => setAdding(true)}>
            Add someone
          </button>
        </div>
      ) : null}
      {adding ? (
        <AddUser
          adults={(users ?? []).filter((u) => (u.kind === "owner" || u.kind === "member") && !u.disabled)}
          me={me}
          canMakeAdmin={owner}
          onClose={() => setAdding(false)}
          onAdded={(u) => {
            setAdding(false);
            toast(`${u.name} added`);
            load();
          }}
        />
      ) : null}
      {reset ? <ResetSecret user={reset.user} what={reset.what} onClose={() => setReset(null)} /> : null}
      {accessFor ? <AccessDialog user={accessFor} onClose={() => setAccessFor(null)} /> : null}
    </div>
  );
}

/** A guest's end, shown as their last day. */
function lastDay(expiresAt: string): string {
  return new Date(Date.parse(expiresAt) - 1000).toLocaleDateString(undefined, { day: "numeric", month: "long", year: "numeric" });
}

type Kind = "member" | "child" | "guest";

const KIND_HELP: Record<Kind, string> = {
  member:
    "An adult in your household: signs devices in with their email and password, and picks themselves on Who's watching with their PIN.",
  child:
    "A child in your household: no email or password, just a profile on Who's watching (a PIN is optional). No Settings, and a grown-up's PIN to leave their profile. Set what they can see with Access….",
  guest:
    "Someone outside your household: they sign in on their own devices and never show on your Who's watching. They see no library until you share one with Access….",
};

function AddUser({
  adults,
  me,
  canMakeAdmin,
  onClose,
  onAdded,
}: {
  adults: User[];
  me?: User;
  canMakeAdmin: boolean;
  onClose: () => void;
  onAdded: (u: User) => void;
}) {
  const [kind, setKind] = useState<Kind>("member");
  const [f, setF] = useState({ name: "", email: "", password: "", pin: "", is_admin: false, parent_id: me?.id ?? 0, expires: "" });
  const [problem, setProblem] = useState("");
  const [busy, setBusy] = useState(false);
  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setProblem("");
    try {
      const child = kind === "child";
      onAdded(
        await api.createUser({
          kind,
          name: f.name,
          email: child ? "" : f.email,
          password: child ? "" : f.password,
          pin: f.pin,
          is_admin: kind === "member" && f.is_admin,
          parent_id: child ? f.parent_id : undefined,
          expires: kind === "guest" && f.expires ? f.expires : undefined,
        }),
      );
    } catch (err) {
      setProblem((err as Error).message);
      setBusy(false);
    }
  }
  return (
    <Dialog
      title="Add someone"
      subtitle={KIND_HELP[kind]}
      onClose={onClose}
      footer={
        <>
          <button type="button" className="cv-btn" onClick={onClose}>
            Cancel
          </button>
          <button type="submit" form="add-user" className="cv-btn cv-btn--primary" disabled={busy}>
            {busy ? "Adding…" : "Add"}
          </button>
        </>
      }
    >
      <form id="add-user" className="account-form" onSubmit={submit}>
        <div className="access-levels" role="radiogroup" aria-label="Kind of account">
          {(["member", "child", "guest"] as const).map((k) => (
            <label key={k} className={`access-level${kind === k ? " is-on" : ""}`}>
              <input type="radio" name="kind" checked={kind === k} onChange={() => setKind(k)} />
              {k === "member" ? "Adult" : k === "child" ? "Child" : "Guest"}
            </label>
          ))}
        </div>
        <label>
          Name <input className="cv-input" value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} maxLength={60} required autoFocus />
        </label>
        {kind !== "child" ? (
          <>
            <label>
              Email <input className="cv-input" type="email" value={f.email} onChange={(e) => setF({ ...f, email: e.target.value })} required />
            </label>
            <label>
              Password (12 characters or more)
              <input className="cv-input" type="password" autoComplete="new-password" value={f.password} onChange={(e) => setF({ ...f, password: e.target.value })} minLength={12} required />
            </label>
          </>
        ) : (
          <label>
            Parent
            <select className="cv-select" value={f.parent_id} onChange={(e) => setF({ ...f, parent_id: Number(e.target.value) })}>
              {adults.map((a) => (
                <option key={a.id} value={a.id}>
                  {a.name}
                </option>
              ))}
            </select>
          </label>
        )}
        <label>
          {kind === "member" ? "PIN (4 to 8 digits)" : "PIN (optional, 4 to 8 digits)"}
          <input
            className="cv-input"
            inputMode="numeric"
            pattern="[0-9]{4,8}"
            autoComplete="off"
            value={f.pin}
            onChange={(e) => setF({ ...f, pin: e.target.value })}
            required={kind === "member"}
          />
        </label>
        {kind === "guest" ? (
          <label>
            Last day (optional)
            <input className="cv-input" type="date" value={f.expires} onChange={(e) => setF({ ...f, expires: e.target.value })} />
          </label>
        ) : null}
        {canMakeAdmin && kind === "member" ? (
          <label className="account-form__check">
            <input type="checkbox" checked={f.is_admin} onChange={(e) => setF({ ...f, is_admin: e.target.checked })} /> Admin: can change libraries, settings and other
            members
          </label>
        ) : null}
        {problem ? (
          <div className="cv-notice cv-notice--error" role="alert">
            <p>{problem}</p>
          </div>
        ) : null}
      </form>
    </Dialog>
  );
}

function ResetSecret({ user, what, onClose }: { user: User; what: "password" | "pin"; onClose: () => void }) {
  const [value, setValue] = useState("");
  const [problem, setProblem] = useState("");
  const pin = what === "pin";
  async function submit(e: FormEvent) {
    e.preventDefault();
    try {
      if (pin) await api.resetPIN(user.id, value);
      else await api.resetPassword(user.id, value);
      toast(pin ? `${user.name}'s PIN changed` : `${user.name}'s password changed; their devices are signed out`);
      onClose();
    } catch (err) {
      setProblem((err as Error).message);
    }
  }
  return (
    <Dialog
      title={pin ? `New PIN for ${user.name}` : `New password for ${user.name}`}
      subtitle={pin ? "For when they've forgotten it. Tell them the new one." : "Their devices are signed out; they sign in again with this."}
      onClose={onClose}
      footer={
        <>
          <button type="button" className="cv-btn" onClick={onClose}>
            Cancel
          </button>
          <button type="submit" form="reset-secret" className="cv-btn cv-btn--primary">
            Save
          </button>
        </>
      }
    >
      <form id="reset-secret" className="account-form" onSubmit={submit}>
        <label>
          {pin ? "New PIN (4 to 8 digits)" : "New password (12 characters or more)"}
          <input
            className="cv-input"
            type={pin ? "text" : "password"}
            inputMode={pin ? "numeric" : undefined}
            pattern={pin ? "[0-9]{4,8}" : undefined}
            minLength={pin ? 4 : 12}
            autoComplete={pin ? "off" : "new-password"}
            value={value}
            onChange={(e) => setValue(e.target.value)}
            required
            autoFocus
          />
        </label>
        {problem ? (
          <div className="cv-notice cv-notice--error" role="alert">
            <p>{problem}</p>
          </div>
        ) : null}
      </form>
    </Dialog>
  );
}

/** What one person may see: each library's access, an age limit in their
 *  region, and whether unrated titles get past it (accounts phase 2). */
function AccessDialog({ user, onClose }: { user: User; onClose: () => void }) {
  const [view, setView] = useState<AccessView | null>(null);
  const [draft, setDraft] = useState<UserAccess | null>(null);
  const [libraries, setLibraries] = useState<Library[]>([]);
  const [problem, setProblem] = useState("");
  const [saving, setSaving] = useState(false);
  useEffect(() => {
    Promise.all([api.userAccess(user.id), api.libraries()]).then(
      ([v, libs]) => {
        setView(v);
        setDraft({ libraries: v.libraries ?? {}, age_limit: v.age_limit, rating_region: v.rating_region, allow_unrated: v.allow_unrated });
        setLibraries(libs);
      },
      (e: Error) => setProblem(e.message),
    );
  }, [user.id]);
  // Another region has its own ratings: fetch its list, and drop a limit
  // that isn't one of them.
  const region = draft?.rating_region || view?.server_region || "US";
  useEffect(() => {
    if (!draft) return;
    api.userAccess(user.id, region).then(
      (v) => {
        setView((cur) => (cur ? { ...cur, scale: v.scale } : v));
        setDraft((d) => (d && d.age_limit && !v.scale.some((r) => r.rating === d.age_limit) ? { ...d, age_limit: "" } : d));
      },
      () => {},
    );
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [region, user.id]);

  async function save() {
    if (!draft) return;
    setSaving(true);
    setProblem("");
    try {
      await api.setUserAccess(user.id, draft);
      if (user.kind === "guest") await api.updateUser(user.id, { expires });
      if (user.kind === "child" && switchPIN !== user.switch_needs_pin) await api.updateUser(user.id, { switch_needs_pin: switchPIN });
      toast(`${user.name}'s access saved`);
      onClose();
    } catch (e) {
      setProblem((e as Error).message);
      setSaving(false);
    }
  }
  // Adult libraries are hidden until given access, and never a child's.
  const adult = (l: Library) => l.kind === "adult_clip" || l.kind === "adult_movie";
  const level = (l: Library) =>
    adult(l) && user.kind === "child" ? "none" : (draft?.libraries[String(l.id)] ?? (adult(l) ? "none" : (view?.default_level ?? "view")));
  // Adult titles count as 18+, so a lower limit empties an adult library.
  const limitAge = draft?.age_limit ? view?.scale.find((r) => r.rating === draft.age_limit)?.age : undefined;
  const limitUnder18 = limitAge !== undefined && limitAge < 18;
  const [switchPIN, setSwitchPIN] = useState(user.switch_needs_pin);
  const [expires, setExpires] = useState(user.expires_at ? new Date(Date.parse(user.expires_at) - 1000).toISOString().slice(0, 10) : "");
  const setLevel = (id: number, l: "none" | "view" | "edit") =>
    setDraft((d) => d && { ...d, libraries: { ...d.libraries, [String(id)]: l } });
  return (
    <Dialog
      title={`What ${user.name} can see`}
      subtitle="Hidden libraries and titles over the age limit don't show anywhere: not in lists, Home, Continue or filters, and they can't be opened by their address or played."
      onClose={onClose}
      footer={
        <>
          <button type="button" className="cv-btn" onClick={onClose}>
            Cancel
          </button>
          <button type="button" className="cv-btn cv-btn--primary" onClick={save} disabled={!draft || saving}>
            {saving ? "Saving…" : "Save"}
          </button>
        </>
      }
    >
      {problem ? (
        <div className="cv-notice cv-notice--error" role="alert">
          <p>{problem}</p>
        </div>
      ) : null}
      {!draft || !view ? (
        <p className="cv-caption">Loading…</p>
      ) : (
        <div className="access-form">
          <fieldset>
            <legend className="cv-settings-subhead">Libraries</legend>
            {libraries.length === 0 ? <p className="cv-caption">No libraries yet.</p> : null}
            {libraries.map((l) => (
              <div key={l.id} className="access-row">
                <span>
                  {l.name}
                  {adult(l) ? <span className="cv-caption"> · 18+{user.kind === "child" ? ", never for children" : ", hidden until you choose View"}</span> : null}
                  {adult(l) && user.kind !== "child" && level(l) !== "none" && limitUnder18 ? (
                    <span className="cv-caption access-warn"> · Their age limit ({draft?.age_limit}) hides everything here; set No limit to show it.</span>
                  ) : null}
                </span>
                <div className="access-levels" role="radiogroup" aria-label={`${l.name}: access`}>
                  {(view.can_edit ? (["none", "view", "edit"] as const) : (["none", "view"] as const)).map((x) => (
                    <label key={x} className={`access-level${level(l) === x ? " is-on" : ""}`}>
                      <input
                        type="radio"
                        name={`lib-${l.id}`}
                        checked={level(l) === x}
                        disabled={adult(l) && user.kind === "child"}
                        onChange={() => setLevel(l.id, x)}
                      />
                      {x === "none" ? "Hidden" : x === "view" ? "View" : "Edit"}
                    </label>
                  ))}
                </div>
              </div>
            ))}
            <p className="cv-caption">
              {view.can_edit
                ? "Edit lets them fix matches and change titles' details in that library. Scanning and library settings stay with admins."
                : user.kind === "guest"
                  ? "A guest sees only the libraries set to View here. Children and guests can't edit."
                  : "Children can't edit."}
            </p>
          </fieldset>
          {user.kind === "child" ? (
            <fieldset>
              <legend className="cv-settings-subhead">Switching</legend>
              <label className="account-form__check">
                <input type="checkbox" checked={switchPIN} onChange={(e) => setSwitchPIN(e.target.checked)} />
                Require PIN to switch users
              </label>
              <p className="cv-caption">
                On: leaving {user.name}'s profile needs a grown-up's PIN, so {user.name} can't switch to someone else's. Off: {user.name} can go
                back to Who's watching on their own.
              </p>
            </fieldset>
          ) : null}
          {user.kind === "guest" ? (
            <fieldset>
              <legend className="cv-settings-subhead">Until</legend>
              <label className="access-pair">
                Last day (empty: no end)
                <input className="cv-input" type="date" value={expires} onChange={(e) => setExpires(e.target.value)} />
              </label>
              <p className="cv-caption">After this day {user.name} is signed out and can't sign in again until you change it.</p>
            </fieldset>
          ) : null}
          <fieldset>
            <legend className="cv-settings-subhead">Age limit</legend>
            <div className="access-pair">
              <label>
                Ratings of
                <select
                  className="cv-select"
                  value={draft.rating_region}
                  onChange={(e) => setDraft({ ...draft, rating_region: e.target.value })}
                >
                  <option value="">This server's region ({view.server_region})</option>
                  {RATING_REGIONS.map(([code, name]) => (
                    <option key={code} value={code}>
                      {name}
                    </option>
                  ))}
                </select>
              </label>
              <label>
                Up to
                <select className="cv-select" value={draft.age_limit} onChange={(e) => setDraft({ ...draft, age_limit: e.target.value })}>
                  <option value="">No limit</option>
                  {view.scale.map((r) => (
                    <option key={r.rating} value={r.rating}>
                      {r.rating}
                    </option>
                  ))}
                </select>
              </label>
            </div>
            <label className="account-form__check">
              <input
                type="checkbox"
                checked={draft.allow_unrated}
                disabled={!draft.age_limit}
                onChange={(e) => setDraft({ ...draft, allow_unrated: e.target.checked })}
              />
              Allow unrated items
            </label>
            <p className="cv-caption">
              With a limit, titles with no rating (home videos, many music videos) are hidden unless this is on. Turning it on means you've checked
              those are fine for {user.name}. You can rate a title by hand in its Edit details.
            </p>
          </fieldset>
        </div>
      )}
    </Dialog>
  );
}

/** Settings → My account: your own PIN and password, switching, signing out. */
export function MyAccountSection() {
  const who = useOptionalProfile();
  if (!who) return <p className="cv-caption">Accounts aren't on.</p>;
  const me = who.profile;
  return (
    <div className="cv-settings-group">
      <div className="user-row">
        <Avatar name={me.name} id={me.id} size="small" />
        <div className="user-row__text">
          <strong>{me.name}</strong>
          <span className="cv-caption">
            {me.email} · {KIND_LABELS[me.kind]}
            {me.is_admin && me.kind !== "owner" ? " · Admin" : ""}
          </span>
        </div>
        <div className="user-row__actions">
          <button className="cv-btn cv-btn--small" onClick={who.switchProfile}>
            Switch profile
          </button>
          <button className="cv-btn cv-btn--small" onClick={who.signOut}>
            Sign this device out
          </button>
        </div>
      </div>
      <ChangeSecret what="pin" />
      <ChangeSecret what="password" />
      <h3 className="cv-settings-subhead">Your signed-in devices</h3>
      <DevicesList />
    </div>
  );
}

function ChangeSecret({ what }: { what: "pin" | "password" }) {
  const pin = what === "pin";
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [again, setAgain] = useState("");
  const [problem, setProblem] = useState("");
  async function submit(e: FormEvent) {
    e.preventDefault();
    if (next !== again) return setProblem(pin ? "The two new PINs don't match." : "The two new passwords don't match.");
    setProblem("");
    try {
      if (pin) await api.changeMyPIN(current, next);
      else await api.changeMyPassword(current, next);
      toast(pin ? "PIN changed" : "Password changed; your other devices are signed out");
      setCurrent("");
      setNext("");
      setAgain("");
    } catch (err) {
      setProblem((err as Error).message);
    }
  }
  const kind = pin ? { type: "password", inputMode: "numeric" as const, pattern: "[0-9]{4,8}", autoComplete: "off" } : { type: "password", autoComplete: "new-password" };
  return (
    <form className="account-form account-form--inline" onSubmit={submit}>
      <h3 className="cv-settings-subhead">{pin ? "Change your PIN" : "Change your password"}</h3>
      <label>
        Current {pin ? "PIN" : "password"}
        <input className="cv-input" {...kind} autoComplete={pin ? "off" : "current-password"} value={current} onChange={(e) => setCurrent(e.target.value)} required />
      </label>
      <label>
        New {pin ? "PIN (4 to 8 digits)" : "password (12 characters or more)"}
        <input className="cv-input" {...kind} minLength={pin ? 4 : 12} value={next} onChange={(e) => setNext(e.target.value)} required />
      </label>
      <label>
        New {pin ? "PIN" : "password"} again
        <input className="cv-input" {...kind} value={again} onChange={(e) => setAgain(e.target.value)} required />
      </label>
      {problem ? (
        <div className="cv-notice cv-notice--error" role="alert">
          <p>{problem}</p>
        </div>
      ) : null}
      <div className="cv-actions">
        <button className="cv-btn">{pin ? "Change PIN" : "Change password"}</button>
      </div>
    </form>
  );
}

/** Settings → Users → Who's watching: when a chosen profile goes back to
 *  "Who's watching?" (decision 11). */
function ProfileLockRows() {
  const [lock, setLock] = useState<ProfileLock | null>(null);
  useEffect(() => {
    api.profileLock().then(setLock, () => setLock(null));
  }, []);
  if (!lock) return null;
  async function save(change: Partial<ProfileLock>) {
    const before = lock;
    setLock({ ...lock!, ...change });
    try {
      setLock(await api.setProfileLock(change));
    } catch (e) {
      setLock(before);
      toast((e as Error).message, true);
    }
  }
  return (
    <>
      <Row
        label="Back to Who's watching after"
        note="No use in any CineVault tab in this browser for this long, and nothing playing, goes back to Who's watching, like a screen lock. Closing the browser always does. A child who needs a grown-up's PIN to switch stays on their profile."
      >
        <select
          className="cv-select"
          aria-label="Back to Who's watching after"
          value={lock.idle_minutes}
          onChange={(e) => save({ idle_minutes: Number(e.target.value) })}
        >
          {LOCK_CHOICES.map(([m, label]) => (
            <option key={m} value={m}>
              {label}
            </option>
          ))}
        </select>
      </Row>
      <Row
        label="Ask in every new tab"
        note="A new CineVault tab starts on Who's watching, even while another tab has someone chosen; that tab carries on. Opening a title in a new tab asks too. Works with the time above."
      >
        <Switch on={lock.every_tab} label="Ask in every new tab" onChange={(v) => save({ every_tab: v })} />
      </Row>
    </>
  );
}
