import { createContext, useCallback, useContext, useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { api, AUTH_EVENT, type AuthState, type MyAccess, type ProfileCard, type User } from "../api";
import { DEFAULT_LOCK, askInThisTab, lastActive, lockApplies, somethingPlaying, tabProfile, timeToLock } from "../profileLock";

/** Who's watching, for the rest of the app: the chosen profile, and how to
 *  switch or sign out. */
export interface ProfileContextValue {
  profile: User;
  /** What the profile may see; null while it loads. */
  access: MyAccess | null;
  switchProfile: () => void;
  signOut: () => void;
}

/** Whether the profile may change titles in a library: admins anywhere,
 *  others with Edit on it (Settings → Users → Access). */
export function canEditLibrary(who: ProfileContextValue | null, libraryId: number): boolean {
  if (!who) return true; // accounts off
  if (who.profile.is_admin || who.access?.all) return true;
  return who.access?.libraries[String(libraryId)] === "edit";
}

export const ProfileContext = createContext<ProfileContextValue | null>(null);

/** The chosen profile; only inside the gate. */
export function useProfile(): ProfileContextValue {
  const v = useContext(ProfileContext);
  if (!v) throw new Error("useProfile outside AuthGate");
  return v;
}

/** The chosen profile, or null outside the gate (tests, previews). */
export function useOptionalProfile(): ProfileContextValue | null {
  return useContext(ProfileContext);
}

/** What the gate shows, from the server's answer (decision 11): setup with
 *  the code from the log, sign-in, "Who's watching?", or the app. */
export function gateView(s: AuthState | null): "loading" | "setup" | "signin" | "profiles" | "app" {
  if (!s) return "loading";
  if (s.setup_needed) return "setup";
  if (!s.signed_in) return "signin";
  return s.profile ? "app" : "profiles";
}

/** Before the app: make the owner, sign this device in, or choose who's
 *  watching. A device always opens on "Who's watching?" (the profile lasts
 *  until the browser closes), so nobody carries on as the last person. */
export function AuthGate({ children }: { children: ReactNode }) {
  const [state, setState] = useState<AuthState | null>(null);
  const [access, setAccess] = useState<MyAccess | null>(null);
  const [error, setError] = useState("");
  const profileId = state?.profile?.id;
  useEffect(() => {
    setAccess(null);
    if (profileId) api.myAccess().then(setAccess, () => setAccess(null));
  }, [profileId]);

  const refresh = useCallback(async () => {
    try {
      setState(await api.authState());
      setError("");
    } catch (e) {
      setError((e as Error).message);
    }
  }, []);

  useEffect(() => {
    refresh();
    // Any call the server refuses for want of a sign-in or a profile brings
    // the gate back.
    const on = () => refresh();
    window.addEventListener(AUTH_EVENT, on);
    return () => window.removeEventListener(AUTH_EVENT, on);
  }, [refresh]);

  // Leaving a child's profile asks for a grown-up's PIN first, unless their
  // Require PIN to switch users is off.
  const [leaving, setLeaving] = useState(false);
  const switchProfile = useCallback(async () => {
    if (state?.profile?.kind === "child" && state.profile.switch_needs_pin) {
      setLeaving(true);
      return;
    }
    await api.switchProfile().catch(() => {});
    refresh();
  }, [refresh, state]);
  const signOut = useCallback(async () => {
    await api.signOut().catch(() => {});
    refresh();
  }, [refresh]);

  // Settings → Users → Who's watching (decision 11): a new tab may ask
  // again, and every tab goes back to "Who's watching?" after the lock time
  // with no use in any of them and nothing playing.
  const lock = state?.lock ?? DEFAULT_LOCK;
  const profile = state?.profile;
  const [pickedHere, setPickedHere] = useState(() => tabProfile.get());
  const chosen = useCallback((s: AuthState) => {
    if (s.profile) {
      tabProfile.set(s.profile.id);
      setPickedHere(String(s.profile.id));
      lastActive.set(Date.now());
    }
    setState(s);
  }, []);
  useEffect(() => {
    // Without "every new tab", a tab that opens on a profile counts as
    // having picked it, so turning the setting on later doesn't ask in it.
    if (profile && !lock.every_tab && pickedHere !== String(profile.id)) {
      tabProfile.set(profile.id);
      setPickedHere(String(profile.id));
    }
  }, [profile, lock.every_tab, pickedHere]);
  useEffect(() => {
    if (!profile || !lockApplies(profile) || lock.idle_minutes <= 0) return;
    let last = 0;
    const used = () => {
      const now = Date.now();
      if (now - last > 5000) {
        last = now;
        lastActive.set(now);
      }
    };
    used();
    const events = ["pointerdown", "pointermove", "keydown", "wheel", "touchstart", "scroll"];
    for (const e of events) window.addEventListener(e, used, { passive: true });
    const timer = window.setInterval(async () => {
      const now = Date.now();
      if (somethingPlaying()) {
        lastActive.set(now);
        return;
      }
      if (timeToLock(lock, profile, lastActive.get(now), now, false)) {
        window.clearInterval(timer);
        await api.switchProfile().catch(() => {});
        refresh();
      }
    }, 15_000);
    return () => {
      for (const e of events) window.removeEventListener(e, used);
      window.clearInterval(timer);
    };
  }, [profile, lock, refresh]);

  if (error && !state) {
    return (
      <Screen title="CineVault">
        <div className="cv-notice cv-notice--error" role="alert">
          <p>{error}</p>
        </div>
        <button className="cv-btn" onClick={refresh}>
          Try again
        </button>
      </Screen>
    );
  }
  switch (gateView(state)) {
    case "loading":
      return <div className="gate" aria-busy="true" />;
    case "setup":
      return <SetupOwner onDone={chosen} />;
    case "signin":
      return <SignIn onDone={refresh} />;
    case "profiles":
      return <WhoIsWatching onChosen={chosen} onSignOut={signOut} />;
  }
  // "Every new tab": this tab hasn't picked anyone yet. The profile stays
  // chosen in other tabs; picking here needs a PIN as always.
  if (askInThisTab(lock, profile, pickedHere)) {
    return <WhoIsWatching onChosen={chosen} onSignOut={signOut} />;
  }
  return (
    <ProfileContext.Provider value={{ profile: state!.profile!, access, switchProfile, signOut }}>
      {/* A new profile starts the app afresh. */}
      <div key={state!.profile!.id} style={{ display: "contents" }}>
        {children}
      </div>
      {leaving ? (
        <LeaveChild
          onCancel={() => setLeaving(false)}
          onLeft={() => {
            setLeaving(false);
            refresh();
          }}
        />
      ) : null}
    </ProfileContext.Provider>
  );
}

function Screen({ title, sub, children, wide }: { title: string; sub?: ReactNode; children: ReactNode; wide?: boolean }) {
  return (
    <div className="gate">
      <div className={`gate__card${wide ? " gate__card--wide" : ""}`}>
        <div className="cv-brand gate__brand" aria-hidden="true">
          CINE<span className="cv-wordmark-bar"></span>VAULT
        </div>
        <h1 className="cv-page-title gate__title">{title}</h1>
        {sub ? <p className="cv-sub gate__sub">{sub}</p> : null}
        {children}
      </div>
    </div>
  );
}

function Field({ label, children, note }: { label: string; children: ReactNode; note?: string }) {
  // The note sits outside the label, so a field's name is just its label.
  return (
    <div className="gate__field">
      <label className="gate__field">
        <span className="gate__label">{label}</span>
        {children}
      </label>
      {note ? <span className="cv-caption">{note}</span> : null}
    </div>
  );
}

/** First run: the owner's account, with the setup code from the server's log. */
function SetupOwner({ onDone }: { onDone: (s: AuthState) => void }) {
  const [f, setF] = useState({ code: "", name: "", email: "", password: "", password2: "", pin: "", pin2: "" });
  const [problem, setProblem] = useState("");
  const [busy, setBusy] = useState(false);
  const set = (k: keyof typeof f) => (e: { target: { value: string } }) => setF({ ...f, [k]: e.target.value });
  async function submit(e: FormEvent) {
    e.preventDefault();
    if (f.password !== f.password2) return setProblem("The two passwords don't match.");
    if (f.pin !== f.pin2) return setProblem("The two PINs don't match.");
    setBusy(true);
    setProblem("");
    try {
      onDone(await api.setupOwner({ code: f.code, name: f.name, email: f.email, password: f.password, pin: f.pin }));
    } catch (err) {
      setProblem((err as Error).message);
      setBusy(false);
    }
  }
  return (
    <Screen
      title="Set up CineVault"
      sub={
        <>
          Make the owner's account. The owner keeps this server's libraries, settings and watch progress, and adds everyone else. The setup code is in
          the server's log: look for <code>setup_code</code>.
        </>
      }
    >
      <form className="gate__form" onSubmit={submit}>
        <Field label="Setup code">
          <input className="cv-input" value={f.code} onChange={set("code")} placeholder="K7QM-2XRP" autoComplete="off" required autoFocus />
        </Field>
        <Field label="Your name">
          <input className="cv-input" value={f.name} onChange={set("name")} maxLength={60} autoComplete="name" required />
        </Field>
        <Field label="Email">
          <input className="cv-input" type="email" value={f.email} onChange={set("email")} autoComplete="email" required />
        </Field>
        <div className="gate__pair">
          <Field label="Password" note="12 characters or more">
            <input className="cv-input" type="password" value={f.password} onChange={set("password")} autoComplete="new-password" minLength={12} required />
          </Field>
          <Field label="Password again">
            <input className="cv-input" type="password" value={f.password2} onChange={set("password2")} autoComplete="new-password" required />
          </Field>
        </div>
        <div className="gate__pair">
          <Field label="PIN" note="4 to 8 digits, for Who's watching">
            <input className="cv-input" type="password" inputMode="numeric" pattern="[0-9]{4,8}" value={f.pin} onChange={set("pin")} autoComplete="off" required />
          </Field>
          <Field label="PIN again">
            <input className="cv-input" type="password" inputMode="numeric" pattern="[0-9]{4,8}" value={f.pin2} onChange={set("pin2")} autoComplete="off" required />
          </Field>
        </div>
        {problem ? (
          <div className="cv-notice cv-notice--error" role="alert">
            <p>{problem}</p>
          </div>
        ) : null}
        <button className="cv-btn cv-btn--primary gate__submit" disabled={busy}>
          {busy ? "Setting up…" : "Make the owner's account"}
        </button>
      </form>
    </Screen>
  );
}

function SignIn({ onDone }: { onDone: () => void }) {
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [problem, setProblem] = useState("");
  const [busy, setBusy] = useState(false);
  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setProblem("");
    try {
      await api.signIn(email, password);
      onDone();
    } catch (err) {
      setProblem((err as Error).message);
      setBusy(false);
    }
  }
  return (
    <Screen title="Sign in" sub="Sign this device in once; after that, it opens on Who's watching.">
      <form className="gate__form" onSubmit={submit}>
        <Field label="Email">
          <input className="cv-input" type="email" value={email} onChange={(e) => setEmail(e.target.value)} autoComplete="username" required autoFocus />
        </Field>
        <Field label="Password">
          <input className="cv-input" type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="current-password" required />
        </Field>
        {problem ? (
          <div className="cv-notice cv-notice--error" role="alert">
            <p>{problem}</p>
          </div>
        ) : null}
        <button className="cv-btn cv-btn--primary gate__submit" disabled={busy}>
          {busy ? "Signing in…" : "Sign in"}
        </button>
      </form>
    </Screen>
  );
}

/** A profile's colour, the same on every device. */
export function avatarTone(id: number): number {
  return (id * 7) % 6;
}

export function Avatar({ name, id, size = "large" }: { name: string; id: number; size?: "large" | "small" }) {
  return (
    <span className={`avatar avatar--${size} avatar--tone${avatarTone(id)}`} aria-hidden="true">
      {(name.trim()[0] ?? "?").toUpperCase()}
    </span>
  );
}

/** "Who's watching?": every household profile; choosing one asks its PIN. */
function WhoIsWatching({ onChosen, onSignOut }: { onChosen: (s: AuthState) => void; onSignOut: () => void }) {
  const [profiles, setProfiles] = useState<ProfileCard[] | null>(null);
  const [picked, setPicked] = useState<ProfileCard | null>(null);
  const [problem, setProblem] = useState("");
  useEffect(() => {
    api.profiles().then(setProfiles, (e: Error) => setProblem(e.message));
  }, []);
  async function choose(p: ProfileCard, pin = "") {
    if (p.has_pin && !pin) {
      setPicked(p);
      return;
    }
    onChosen(await api.chooseProfile(p.id, pin));
  }
  return (
    <Screen title="Who's watching?" wide>
      {problem ? (
        <div className="cv-notice cv-notice--error" role="alert">
          <p>{problem}</p>
        </div>
      ) : null}
      {picked ? (
        <PinPad profile={picked} onCancel={() => setPicked(null)} onSubmit={(pin) => choose(picked, pin)} />
      ) : (
        <ul className="profiles" aria-label="Profiles">
          {(profiles ?? []).map((p) => (
            <li key={p.id}>
              <button type="button" className="profile" onClick={() => choose(p).catch((e: Error) => setProblem(e.message))}>
                <Avatar name={p.name} id={p.id} />
                <span className="profile__name">{p.name}</span>
              </button>
            </li>
          ))}
        </ul>
      )}
      <button type="button" className="cv-linkish gate__signout" onClick={onSignOut}>
        Sign this device out
      </button>
    </Screen>
  );
}

/** A grown-up's PIN, to leave a child's profile. */
function LeaveChild({ onCancel, onLeft }: { onCancel: () => void; onLeft: () => void }) {
  return (
    <div className="gate gate--over" role="dialog" aria-modal="true" aria-label="Leave this profile">
      <div className="gate__card gate__card--wide">
        <h1 className="cv-page-title gate__title">Grown-ups only</h1>
        <PinPad
          profile={{ id: 0, name: "a grown-up", kind: "member", has_pin: true }}
          prompt="A grown-up's PIN to leave this profile"
          onCancel={onCancel}
          onSubmit={async (pin) => {
            await api.switchProfile(pin);
            onLeft();
          }}
          cancelLabel="Stay here"
        />
      </div>
    </div>
  );
}

/** A PIN pad: type on a keyboard, or press the keys with a mouse or a TV
 *  remote. Wrong PINs clear it and say so. */
function PinPad({
  profile,
  onCancel,
  onSubmit,
  prompt,
  cancelLabel = "Back to profiles",
}: {
  profile: ProfileCard;
  onCancel: () => void;
  onSubmit: (pin: string) => Promise<void>;
  prompt?: string;
  cancelLabel?: string;
}) {
  const [pin, setPin] = useState("");
  const [problem, setProblem] = useState("");
  const [busy, setBusy] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => input.current?.focus(), []);
  async function submit(value = pin) {
    if (value.length < 4 || busy) return;
    setBusy(true);
    setProblem("");
    try {
      await onSubmit(value);
    } catch (e) {
      setProblem((e as Error).message);
      setPin("");
      setBusy(false);
      input.current?.focus();
    }
  }
  const press = (d: string) => {
    const next = (pin + d).slice(0, 8);
    setPin(next);
  };
  return (
    <div className="pinpad">
      {profile.id ? <Avatar name={profile.name} id={profile.id} /> : null}
      <p className="pinpad__who">{prompt ?? `Enter ${profile.name}'s PIN`}</p>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          submit();
        }}
      >
        <input
          ref={input}
          className="cv-input pinpad__input"
          type="password"
          inputMode="numeric"
          autoComplete="off"
          aria-label={prompt ?? `${profile.name}'s PIN`}
          value={pin}
          maxLength={8}
          onChange={(e) => setPin(e.target.value.replace(/\D/g, "").slice(0, 8))}
          disabled={busy}
        />
        <div className="pinpad__keys">
          {["1", "2", "3", "4", "5", "6", "7", "8", "9"].map((d) => (
            <button key={d} type="button" className="pinpad__key" onClick={() => press(d)} disabled={busy}>
              {d}
            </button>
          ))}
          <button type="button" className="pinpad__key pinpad__key--small" onClick={() => setPin(pin.slice(0, -1))} disabled={busy} aria-label="Delete">
            ⌫
          </button>
          <button type="button" className="pinpad__key" onClick={() => press("0")} disabled={busy}>
            0
          </button>
          <button type="submit" className="pinpad__key pinpad__key--go" disabled={busy || pin.length < 4} aria-label="OK">
            OK
          </button>
        </div>
      </form>
      {problem ? (
        <p className="pinpad__problem" role="alert">
          {problem}
        </p>
      ) : null}
      <button type="button" className="cv-linkish" onClick={onCancel}>
        {cancelLabel}
      </button>
    </div>
  );
}
