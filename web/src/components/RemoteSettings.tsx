import { useCallback, useEffect, useState } from "react";
import { api, type Device, type RemoteSettings as Settings, type RemoteView } from "../api";
import { DNS_SERVICES, MODES, certLine, deviceName, lines, ownDomainRecords, routerSteps, statusRows, type DNSService, type StepState } from "../remote";
import { timeAgo } from "../format";
import { toast } from "./Toast";

/** Settings → Remote access (admins): "Set it up for me" by default, every
 *  choice under Advanced; then who counts as home and signed-in devices. */
export function RemoteSettingsSection() {
  const [view, setView] = useState<RemoteView | null>(null);
  const [form, setForm] = useState<Settings | null>(null);
  const [token, setToken] = useState("");
  const [problem, setProblem] = useState("");
  const [busy, setBusy] = useState(false);

  const show = useCallback((v: RemoteView, reset = true) => {
    setView(v);
    if (reset) {
      setForm({ ...v.settings, dns: v.settings.dns ?? {} });
      setToken("");
    }
  }, []);
  useEffect(() => {
    api.remote().then(show, (e: Error) => setProblem(e.message));
  }, [show]);
  // While something is under way, look again.
  useEffect(() => {
    if (!view) return;
    const busyNow = view.certificate.working || view.router.working || (view.settings.dns?.keep_pointed && !view.dns.ip && !view.dns.error);
    if (!busyNow) return;
    const t = window.setTimeout(() => api.remote().then((v) => show(v, false), () => {}), 2500);
    return () => window.clearTimeout(t);
  }, [view, show]);

  if (problem) return <p className="cv-notice cv-notice--error">{problem}</p>;
  if (!view || !form) return <p className="cv-caption">Loading…</p>;

  const save = async (next: Settings, msg = "Remote access is saved.") => {
    setBusy(true);
    try {
      show(await api.saveRemote(next, token ? token : undefined));
      toast(msg);
    } catch (e) {
      toast((e as Error).message, true);
    } finally {
      setBusy(false);
    }
  };
  const advanced = !!form.advanced;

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

      <label className="remote-choice remote-choice--inline remote-advanced">
        <input type="checkbox" checked={advanced} onChange={(e) => setForm({ ...form, advanced: e.target.checked })} />
        Advanced: show every choice (your own certificate, a reverse proxy, ports, the port-80 check)
      </label>

      {advanced ? (
        <AdvancedSettings view={view} form={form} setForm={setForm} token={token} setToken={setToken} busy={busy} save={save} show={show} />
      ) : (
        <SimpleSetup view={view} form={form} setForm={setForm} token={token} setToken={setToken} busy={busy} save={save} />
      )}

      <Progress view={view} show={show} />

      <fieldset className="remote-set">
        <legend>From outside</legend>
        <label className="remote-choice remote-choice--inline">
          <input type="checkbox" checked={form.admin_home_only} onChange={(e) => setForm({ ...form, admin_home_only: e.target.checked })} />
          Settings and admin changes only from the home network
        </label>
        <p className="cv-caption">From outside, CineVault only answers over HTTPS, and an address with 20 failed sign-ins waits 30 minutes.</p>
        {!advanced ? (
          <div className="cv-actions">
            <button type="button" className="cv-btn" disabled={busy || form.admin_home_only === view.settings.admin_home_only} onClick={() => save({ ...view.settings, admin_home_only: form.admin_home_only })}>
              Save
            </button>
          </div>
        ) : null}
      </fieldset>

      <h3 className="cv-settings-subhead">Signed-in devices</h3>
      <DevicesList all />
    </div>
  );
}

interface FormProps {
  view: RemoteView;
  form: Settings;
  setForm: (s: Settings) => void;
  token: string;
  setToken: (t: string) => void;
  busy: boolean;
  save: (s: Settings, msg?: string) => Promise<void>;
}

/** The free DNS service: which one, the name, the key. */
function DNSFields({ view, form, setForm, token, setToken, own }: Pick<FormProps, "view" | "form" | "setForm" | "token" | "setToken"> & { own: boolean }) {
  const svc = (form.dns.provider || "desec") as DNSService;
  const info = DNS_SERVICES[svc];
  const setDNS = (patch: Partial<Settings["dns"]>) => setForm({ ...form, dns: { ...form.dns, provider: svc, ...patch } });
  return (
    <div className="remote-dns">
      <div className="remote-pick" role="radiogroup" aria-label="Free DNS service">
        {(Object.keys(DNS_SERVICES) as DNSService[]).map((k) => (
          <button key={k} type="button" role="radio" aria-checked={svc === k} className={`remote-pick__item${svc === k ? " is-on" : ""}`} onClick={() => setDNS({ provider: k })}>
            <strong>{DNS_SERVICES[k].label}</strong>
            <small>{DNS_SERVICES[k].note}</small>
          </button>
        ))}
      </div>
      <ol className="remote-steps">
        {info.steps.map((s) => (
          <li key={s}>{s}</li>
        ))}
      </ol>
      <p className="cv-caption">
        <a href={info.site} target="_blank" rel="noreferrer">
          Open {info.label}
        </a>
        {own ? " — this free name is only used for Let's Encrypt's check (and to follow your home's address if it changes)." : null}
      </p>
      <div className="remote-row">
        <label className="cv-field">
          <span>Your free name</span>
          <input className="cv-input" value={form.dns.name ?? ""} onChange={(e) => setDNS({ name: e.target.value })} placeholder={info.example} />
        </label>
        <label className="cv-field">
          <span>Token</span>
          <input
            className="cv-input"
            type="password"
            autoComplete="off"
            value={token}
            onChange={(e) => setToken(e.target.value)}
            placeholder={view.dns.token_set && view.settings.dns?.provider === svc ? "Saved (paste to replace)" : "Paste it here"}
          />
        </label>
      </div>
    </div>
  );
}

/** "Set it up for me": a free name, or your own domain, then one button. */
function SimpleSetup({ view, form, setForm, token, setToken, busy, save }: FormProps) {
  const [own, setOwn] = useState(() => !!view.settings.address && !!view.settings.dns?.name && view.settings.address !== view.settings.dns.name);
  const on = view.settings.mode !== "off";
  const turnOn = () => {
    const dns = { ...form.dns, provider: form.dns.provider || "desec", keep_pointed: own ? !!form.dns.keep_pointed : true };
    let name = (dns.name ?? "").trim().toLowerCase();
    if (dns.provider === "duckdns" && name && !name.includes(".")) name += ".duckdns.org";
    void save(
      { ...form, mode: "letsencrypt", verify: "dns", staging: false, address: own ? form.address : name, dns: { ...dns, name } },
      "Saved. CineVault is setting it up; this page shows how it's going.",
    );
  };
  const records = own ? ownDomainRecords({ ...form, dns: { ...form.dns, name: form.dns.name } }, view.dns.ip || view.router.external_ip) : [];
  return (
    <>
      <p className="remote-lead">Let people reach CineVault from outside your home. Video goes straight from this server to them; nothing passes through a CineVault server.</p>
      <fieldset className="remote-set">
        <legend>1. The address people use</legend>
        <div className="remote-pick" role="radiogroup" aria-label="Address">
          <button type="button" role="radio" aria-checked={!own} className={`remote-pick__item${!own ? " is-on" : ""}`} onClick={() => setOwn(false)}>
            <strong>A free name</strong>
            <small>Like yourname.dedyn.io. Easiest; follows your home's address when it changes.</small>
          </button>
          <button type="button" role="radio" aria-checked={own} className={`remote-pick__item${own ? " is-on" : ""}`} onClick={() => setOwn(true)}>
            <strong>My own domain</strong>
            <small>Like home.example.com. You add two records where your domain's DNS is.</small>
          </button>
        </div>
        {own ? (
          <div className="remote-row">
            <label className="cv-field">
              <span>Your domain name</span>
              <input className="cv-input" value={form.address} onChange={(e) => setForm({ ...form, address: e.target.value })} placeholder="home.example.com" />
            </label>
            <label className="cv-field">
              <span>Your home's internet address</span>
              <select className="cv-input" value={form.dns.keep_pointed ? "changes" : "same"} onChange={(e) => setForm({ ...form, dns: { ...form.dns, keep_pointed: e.target.value === "changes" } })}>
                <option value="same">Stays the same (static)</option>
                <option value="changes">Changes now and then (most homes)</option>
              </select>
            </label>
          </div>
        ) : null}
      </fieldset>
      <fieldset className="remote-set">
        <legend>{own ? "2. A free name for Let's Encrypt's check" : "2. Your free name"}</legend>
        <DNSFields view={view} form={form} setForm={setForm} token={token} setToken={setToken} own={own} />
      </fieldset>
      <fieldset className="remote-set">
        <legend>3. Your router</legend>
        <p className="cv-caption">CineVault asks your router to open outside port {form.port || form.https_port} to this server (UPnP or NAT-PMP). Most home routers allow it.</p>
        <label className="remote-choice remote-choice--inline">
          <input type="checkbox" checked={!!form.manual_ports} onChange={(e) => setForm({ ...form, manual_ports: e.target.checked })} />
          I've forwarded the port on my router myself (outside {form.port || form.https_port} → this server's port {form.https_port}, TCP)
        </label>
      </fieldset>
      {own && records.length ? (
        <fieldset className="remote-set">
          <legend>4. Add these at your domain's DNS host</legend>
          <table className="remote-records">
            <thead>
              <tr>
                <th>Type</th>
                <th>Name</th>
                <th>Points to</th>
              </tr>
            </thead>
            <tbody>
              {records.map((r) => (
                <tr key={r.name}>
                  <td>{r.type}</td>
                  <td>
                    <code>{r.short}</code>
                    <small>{r.name}</small>
                  </td>
                  <td>
                    <code>{r.value}</code>
                    <small>{r.why}</small>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          <p className="cv-caption">Most DNS hosts (GoDaddy, Namecheap…) want only the short name in the Name box. Changes can take a few minutes to show.</p>
        </fieldset>
      ) : null}
      <div className="cv-actions">
        <button type="button" className="cv-btn cv-btn--primary" onClick={turnOn} disabled={busy}>
          {busy ? "Saving…" : on ? "Save" : "Turn on remote access"}
        </button>
        {on ? (
          <button type="button" className="cv-btn" disabled={busy} onClick={() => save({ ...view.settings, mode: "off" }, "Remote access is off: home network only.")}>
            Turn off
          </button>
        ) : null}
      </div>
    </>
  );
}

const MARK: Record<StepState, string> = { ok: "✓", bad: "✗", wait: "…", off: "–" };

/** How it's going, step by step. */
function Progress({ view, show }: { view: RemoteView; show: (v: RemoteView, reset?: boolean) => void }) {
  const rows = statusRows(view);
  if (!rows.length) return null;
  const s = view.settings;
  return (
    <div className="remote-status">
      <ul className="remote-progress">
        {rows.map((r) => (
          <li key={r.id} className={`remote-progress__row is-${r.state}`}>
            <span className="remote-progress__mark" aria-hidden="true">
              {MARK[r.state]}
            </span>
            <span>
              <strong>{r.label}</strong> {r.detail}
            </span>
          </li>
        ))}
      </ul>
      <div className="cv-actions">
        <button
          type="button"
          className="cv-btn cv-btn--small"
          onClick={async () => {
            try {
              show(await api.retryRemote(), false);
            } catch (e) {
              toast((e as Error).message, true);
            }
          }}
        >
          Check again
        </button>
        {s.mode === "letsencrypt" ? (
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
    </div>
  );
}

/** Every choice. */
function AdvancedSettings({ view, form, setForm, token, setToken, busy, save, show }: FormProps & { show: (v: RemoteView, reset?: boolean) => void }) {
  const [homeText, setHomeText] = useState(view.settings.home_networks.join("\n"));
  const [proxyText, setProxyText] = useState(view.settings.trusted_proxies.join("\n"));
  const [cert, setCert] = useState("");
  const [key, setKey] = useState("");
  const set = (patch: Partial<Settings>) => setForm({ ...form, ...patch });
  const num = (v: string) => (v.trim() === "" ? undefined : Number(v) || 0);
  const useDNS = form.mode === "letsencrypt" ? (form.verify || (form.dns.provider ? "dns" : "http")) === "dns" : !!form.dns.provider;

  return (
    <>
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
            <>
              <div className="remote-row">
                <label className="cv-field">
                  <span>Email for expiry notices (optional)</span>
                  <input className="cv-input" value={form.email ?? ""} onChange={(e) => set({ email: e.target.value })} placeholder="you@example.com" />
                </label>
                <label className="cv-field">
                  <span>How Let's Encrypt checks the name</span>
                  <select className="cv-input" value={useDNS ? "dns" : "http"} onChange={(e) => set({ verify: e.target.value as "dns" | "http" })}>
                    <option value="dns">By DNS, through a free DNS service (no port 80)</option>
                    <option value="http">On port 80 (forwarded to this server)</option>
                  </select>
                </label>
                {!useDNS ? (
                  <label className="cv-field">
                    <span>Port for the port-80 check</span>
                    <input className="cv-input remote-port" inputMode="numeric" value={form.acme_port} onChange={(e) => set({ acme_port: num(e.target.value) ?? 8480 })} />
                  </label>
                ) : null}
              </div>
              <label className="remote-choice remote-choice--inline">
                <input type="checkbox" checked={!!form.staging} onChange={(e) => set({ staging: e.target.checked })} />
                Use Let's Encrypt's test service (for trying it out; browsers won't trust it)
              </label>
            </>
          ) : null}
        </fieldset>
      ) : null}

      {form.mode !== "off" ? (
        <fieldset className="remote-set">
          <legend>Free DNS service</legend>
          <label className="remote-choice remote-choice--inline">
            <input
              type="checkbox"
              checked={!!form.dns.provider}
              onChange={(e) => set({ dns: e.target.checked ? { ...form.dns, provider: form.dns.provider || "desec" } : { provider: "" } })}
            />
            Use deSEC or Duck DNS (for the DNS check, and to keep a name pointed at a home address that changes)
          </label>
          {form.dns.provider ? (
            <>
              <DNSFields view={view} form={form} setForm={setForm} token={token} setToken={setToken} own={form.address !== form.dns.name} />
              <label className="remote-choice remote-choice--inline">
                <input type="checkbox" checked={!!form.dns.keep_pointed} onChange={(e) => set({ dns: { ...form.dns, keep_pointed: e.target.checked } })} />
                Keep the free name pointed at this home's address (dynamic DNS)
              </label>
              {view.handoff ? (
                <p className="cv-caption">
                  Your domain needs a CNAME record: <code>{view.handoff.from}</code> → <code>{view.handoff.to}</code>.
                </p>
              ) : null}
            </>
          ) : null}
        </fieldset>
      ) : null}

      {form.mode !== "off" && form.mode !== "proxy" ? (
        <fieldset className="remote-set">
          <legend>Router</legend>
          <label className="remote-choice remote-choice--inline">
            <input type="checkbox" checked={!form.manual_ports} onChange={(e) => set({ manual_ports: !e.target.checked })} />
            Open the port on the router automatically (UPnP or NAT-PMP)
          </label>
          <ol className="remote-steps">
            {routerSteps(form, view.local_addresses).map((s) => (
              <li key={s}>{s}</li>
            ))}
          </ol>
        </fieldset>
      ) : null}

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
        <div className="remote-status remote-status--plain">
          <p>
            <strong>Certificate:</strong> {certLine(view)}
          </p>
          <p>
            <strong>Listening:</strong> {view.listening.https ? `HTTPS on ${view.listening.https}` : "not for HTTPS"}
            {view.listening.acme ? `; the port-80 check on ${view.listening.acme}` : ""}
          </p>
          {view.listening.https_error ? <p className="remote-error">{view.listening.https_error}</p> : null}
          {view.listening.acme_error ? <p className="remote-error">{view.listening.acme_error}</p> : null}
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
      </fieldset>

      <div className="cv-actions">
        <button
          type="button"
          className="cv-btn cv-btn--primary"
          disabled={busy}
          onClick={() => save({ ...form, verify: form.mode === "letsencrypt" ? (useDNS ? "dns" : "http") : "", home_networks: lines(homeText), trusted_proxies: lines(proxyText) })}
        >
          {busy ? "Saving…" : "Save"}
        </button>
      </div>
    </>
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
