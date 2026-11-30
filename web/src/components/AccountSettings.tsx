import { useCallback, useEffect, useState, type FormEvent } from "react";
import { api, type User } from "../api";
import { Avatar, useOptionalProfile } from "../pages/AuthGate";
import { Dialog } from "./Dialog";
import { toast } from "./Toast";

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
        Everyone here signs devices in with their email and password, and picks themselves on Who's watching with their PIN. Admins can change
        libraries and settings; members watch, listen and read. Which libraries each person sees, and age limits, come next.
      </p>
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
                  {u.email} · {KIND_LABELS[u.kind]}
                  {u.is_admin && u.kind !== "owner" ? " · Admin" : ""}
                  {u.disabled ? " · Turned off" : ""}
                  {!u.has_pin && u.kind !== "child" ? " · No PIN" : ""}
                </span>
              </div>
              {canManage(u) ? (
                <div className="user-row__actions">
                  {owner && u.kind !== "owner" ? (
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
                  <button className="cv-btn cv-btn--small" onClick={() => setReset({ user: u, what: "password" })}>
                    Reset password
                  </button>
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
    </div>
  );
}

function AddUser({ canMakeAdmin, onClose, onAdded }: { canMakeAdmin: boolean; onClose: () => void; onAdded: (u: User) => void }) {
  const [f, setF] = useState({ name: "", email: "", password: "", pin: "", is_admin: false });
  const [problem, setProblem] = useState("");
  const [busy, setBusy] = useState(false);
  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setProblem("");
    try {
      onAdded(await api.createUser(f));
    } catch (err) {
      setProblem((err as Error).message);
      setBusy(false);
    }
  }
  return (
    <Dialog
      title="Add someone"
      subtitle="They sign devices in with this email and password, and choose themselves on Who's watching with the PIN. Give them both; they can change them in Settings → My account."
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
        <label>
          Name <input className="cv-input" value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} maxLength={60} required autoFocus />
        </label>
        <label>
          Email <input className="cv-input" type="email" value={f.email} onChange={(e) => setF({ ...f, email: e.target.value })} required />
        </label>
        <label>
          Password (12 characters or more)
          <input className="cv-input" type="password" autoComplete="new-password" value={f.password} onChange={(e) => setF({ ...f, password: e.target.value })} minLength={12} required />
        </label>
        <label>
          PIN (4 to 8 digits)
          <input className="cv-input" inputMode="numeric" pattern="[0-9]{4,8}" autoComplete="off" value={f.pin} onChange={(e) => setF({ ...f, pin: e.target.value })} required />
        </label>
        {canMakeAdmin ? (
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
