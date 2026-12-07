import { useCallback, useEffect, useState } from "react";
import { api, type Device, type RemoteSettings as Settings, type RemoteView } from "../api";
import { MODES, certLine, deviceName, lines, routerSteps } from "../remote";
import { timeAgo } from "../format";
import { toast } from "./Toast";

/** Settings → Remote access (admins): HTTPS, the address people use, what
 *  counts as home, and every signed-in device. */
export function RemoteSettingsSection() {
  const [view, setView] = useState<RemoteView | null>(null);
  const [form, setForm] = useState<Settings | null>(null);
  const [homeText, setHomeText] = useState("");
  const [proxyText, setProxyText] = useState("");
  const [cert, setCert] = useState("");
  const [key, setKey] = useState("");
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");

  const show = useCallback((v: RemoteView, reset = true) => {
    setView(v);
    if (reset) {
      setForm(v.settings);
      setHomeText(v.settings.home_networks.join("\n"));
      setProxyText(v.settings.trusted_proxies.join("\n"));
    }
  }, []);
  useEffect(() => {
    api.remote().then(show, (e: Error) => setProblem(e.message));
  }, [show]);
  // While Let's Encrypt is being asked, look again.
  useEffect(() => {
    if (!view?.certificate.working) return;
    const t = window.setTimeout(() => api.remote().then((v) => show(v, false), () => {}), 2000);
    return () => window.clearTimeout(t);
  }, [view, show]);

  if (problem) return <p className="cv-notice cv-notice--error">{problem}</p>;
  if (!view || !form) return <p className="cv-caption">Loading…</p>;
  const set = (patch: Partial<Settings>) => setForm({ ...form, ...patch });
  const num = (v: string) => (v.trim() === "" ? undefined : Number(v) || 0);

  const save = async () => {
    setBusy(true);
    try {
      show(await api.saveRemote({ ...form, home_networks: lines(homeText), trusted_proxies: lines(proxyText) }));
      toast("Remote access is saved.");
    } catch (e) {
      toast((e as Error).message, true);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="remote-settings">
      <p className={`cv-notice${view.you_are_home ? "" : " cv-notice--warn"}`}>
        You're connecting from {view.your_address || "an unknown address"}, which counts as {view.you_are_home ? "home" : "outside your home network"}.
        {view.url ? (
          <>
            {" "}
            From outside, people use <a href={view.url}>{view.url}</a>.
          </>
        ) : null}
      </p>

      <fieldset className="remote-set">
        <legend>HTTPS</legend>
        {MODES.map((m) => (
          <label key={m.id} className="remote-choice">
            <input type="radio" name="mode" checked={form.mode === m.id} onChange={() => set({ mode: m.id })} />
            <span>
              <strong>{m.label}</strong>
              <small>{m.note}</small>
            </span>
          </label>
        ))}
      </fieldset>

      {form.mode !== "off" ? (
        <fieldset className="remote-set">
          <legend>The address people use</legend>
          <div className="remote-row">
            <label className="cv-field">
              <span>{form.mode === "letsencrypt" ? "Domain name" : "Domain name or IP address"}</span>
              <input className="cv-input" value={form.address} onChange={(e) => set({ address: e.target.value })} placeholder="media.example.com" />
            </label>
            <label className="cv-field">
              <span>Outside port</span>
              <input className="cv-input remote-port" inputMode="numeric" value={form.port ?? ""} onChange={(e) => set({ port: num(e.target.value) })} placeholder={String(form.https_port)} />
            </label>
            {form.mode !== "proxy" ? (
              <label className="cv-field">
                <span>HTTPS port on this server</span>
                <input className="cv-input remote-port" inputMode="numeric" value={form.https_port} onChange={(e) => set({ https_port: num(e.target.value) ?? 8443 })} />
              </label>
            ) : null}
          </div>
          {form.mode === "letsencrypt" ? (
            <div className="remote-row">
              <label className="cv-field">
                <span>Email for expiry notices (optional)</span>
                <input className="cv-input" value={form.email ?? ""} onChange={(e) => set({ email: e.target.value })} placeholder="you@example.com" />
              </label>
              <label className="cv-field">
                <span>Port for Let's Encrypt's check</span>
                <input className="cv-input remote-port" inputMode="numeric" value={form.acme_port} onChange={(e) => set({ acme_port: num(e.target.value) ?? 8480 })} />
              </label>
              <label className="remote-choice remote-choice--inline">
                <input type="checkbox" checked={!!form.staging} onChange={(e) => set({ staging: e.target.checked })} />
                Use Let's Encrypt's test service (for trying it out; browsers won't trust it)
              </label>
            </div>
          ) : null}
        </fieldset>
      ) : null}

      <fieldset className="remote-set">
        <legend>Set up</legend>
        <ol className="remote-steps">
          {routerSteps(form, view.local_addresses).map((s) => (
            <li key={s}>{s}</li>
          ))}
        </ol>
      </fieldset>

      {form.mode === "upload" ? (
        <fieldset className="remote-set">
          <legend>Your certificate</legend>
          <label className="cv-field remote-pem">
            <span>Certificate, with its chain (PEM)</span>
            <textarea className="cv-textarea" rows={5} value={cert} onChange={(e) => setCert(e.target.value)} placeholder="-----BEGIN CERTIFICATE-----" />
          </label>
          <label className="cv-field remote-pem">
            <span>Private key (PEM)</span>
            <textarea className="cv-textarea" rows={4} value={key} onChange={(e) => setKey(e.target.value)} placeholder="-----BEGIN PRIVATE KEY-----" />
          </label>
          <button
            type="button"
            className="cv-btn"
            disabled={!cert || !key}
            onClick={async () => {
              try {
                show(await api.uploadCertificate(cert, key), false);
                setCert("");
                setKey("");
                toast("The certificate is kept. Save to use it.");
              } catch (e) {
                toast((e as Error).message, true);
              }
            }}
          >
            Upload
          </button>
        </fieldset>
      ) : null}

      {view.settings.mode !== "off" && view.settings.mode !== "proxy" ? (
        <div className="remote-status">
          <p>
            <strong>Certificate:</strong> {certLine(view)}
          </p>
          {view.certificate.error ? <p className="remote-error">{view.certificate.error}</p> : null}
          <p>
            <strong>Listening:</strong> {view.listening.https ? `HTTPS on ${view.listening.https}` : "not for HTTPS"}
            {view.listening.acme ? `; Let's Encrypt's check on ${view.listening.acme}` : ""}
          </p>
          {view.listening.https_error ? <p className="remote-error">{view.listening.https_error}</p> : null}
          {view.listening.acme_error ? <p className="remote-error">{view.listening.acme_error}</p> : null}
          {view.settings.mode === "letsencrypt" ? (
            <button
              type="button"
              className="cv-btn cv-btn--small"
              disabled={view.certificate.working}
              onClick={async () => {
                try {
                  show(await api.renewCertificate(), false);
                } catch (e) {
                  toast((e as Error).message, true);
                }
              }}
            >
              {view.certificate.working ? "Asking Let's Encrypt…" : "Get a certificate now"}
            </button>
          ) : null}
        </div>
      ) : null}

      <fieldset className="remote-set">
        <legend>Home network</legend>
        <p className="cv-caption">These always count as home: {view.always_home.join(", ")}. Add others, one per line: an address, or a subnet like 100.64.0.0/10 for Tailscale.</p>
        <textarea className="cv-textarea" rows={3} value={homeText} onChange={(e) => setHomeText(e.target.value)} placeholder="100.64.0.0/10" aria-label="More home addresses" />
        <label className="cv-field remote-pem">
          <span>Trusted proxies (their X-Forwarded-For is believed)</span>
          <textarea className="cv-textarea" rows={2} value={proxyText} onChange={(e) => setProxyText(e.target.value)} placeholder="192.168.1.10" />
        </label>
        <label className="remote-choice remote-choice--inline">
          <input type="checkbox" checked={form.admin_home_only} onChange={(e) => set({ admin_home_only: e.target.checked })} />
          Settings and admin changes only from the home network
        </label>
        <p className="cv-caption">From outside, CineVault only answers over HTTPS, and an address with 20 failed sign-ins waits 30 minutes.</p>
      </fieldset>

      <div className="cv-actions">
        <button type="button" className="cv-btn cv-btn--primary" onClick={save} disabled={busy}>
          {busy ? "Saving…" : "Save"}
        </button>
      </div>

      <h3 className="cv-settings-subhead">Signed-in devices</h3>
      <DevicesList all />
    </div>
  );
}

/** Signed-in devices: the person's own (My account), or everyone's (admins). */
export function DevicesList({ all = false }: { all?: boolean }) {
  const [devices, setDevices] = useState<Device[] | null>(null);
  const load = useCallback(() => {
    (all ? api.devices() : api.myDevices()).then(setDevices, () => setDevices([]));
  }, [all]);
  useEffect(load, [load]);
  if (!devices) return <p className="cv-caption">Loading…</p>;
  if (!devices.length) return <p className="cv-caption">No devices signed in.</p>;
  return (
    <ul className="device-list">
      {devices.map((d) => (
        <li key={d.id} className="device-row">
          <div>
            <strong>
              {deviceName(d.user_agent)}
              {all && d.user_name ? ` · ${d.user_name}` : ""}
            </strong>
            {d.this ? <span className="cv-chip cv-chip--accent device-this">This device</span> : null}
            <p className="cv-caption">
              Last used {timeAgo(d.last_seen_at)} from {d.last_ip || "an unknown address"} ({d.last_home ? "home" : "outside"}) · signed in {timeAgo(d.created_at)}
            </p>
          </div>
          {!d.this ? (
            <button
              type="button"
              className="cv-btn cv-btn--small"
              onClick={async () => {
                try {
                  await (all ? api.signOutDevice(d.id) : api.signOutMyDevice(d.id));
                  toast("That device is signed out.");
                  load();
                } catch (e) {
                  toast((e as Error).message, true);
                }
              }}
            >
              Sign out
            </button>
          ) : null}
        </li>
      ))}
    </ul>
  );
}
