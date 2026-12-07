import type { RemoteMode, RemoteSettings, RemoteView } from "./api";

// Settings → Remote access: the choices in words, router steps, devices.

export const MODES: { id: RemoteMode; label: string; note: string }[] = [
  { id: "letsencrypt", label: "Let's Encrypt (recommended)", note: "A free certificate for your domain, got and renewed by this server. Let's Encrypt checks the name by DNS through a free service (no port 80), or on outside port 80." },
  { id: "upload", label: "Upload my own certificate", note: "A certificate and key you already have (PEM), for example from your domain's provider." },
  { id: "proxy", label: "A reverse proxy does HTTPS", note: "Caddy, Nginx, Traefik or similar in front of this server. List the proxy's address below so the visitor's real address is known." },
  { id: "selfsigned", label: "Self-signed", note: "Made by this server. Works with an IP address; browsers warn until you accept it once." },
  { id: "off", label: "Off: home network only", note: "No HTTPS. Anyone outside your home network is turned away." },
];

/** "One per line" lists in and out of a textarea. */
export function lines(text: string): string[] {
  return text
    .split(/[\s,;]+/)
    .map((x) => x.trim())
    .filter(Boolean);
}

/** What to set up on the router (and proxy), in steps. */
export function routerSteps(s: RemoteSettings, local: string[]): string[] {
  const here = local.find((a) => !a.includes(":")) ?? local[0] ?? "this server's address";
  const outPort = s.port || s.https_port;
  const steps: string[] = [];
  if (s.mode === "off") return ["Nothing to set up: CineVault only answers on your home network."];
  if (s.mode === "proxy") {
    steps.push(`Point your proxy at http://${here}:8456 and let it handle HTTPS for ${s.address || "your domain"}.`);
    steps.push("Have the proxy send X-Forwarded-For and X-Forwarded-Proto (most do by default), and list its address under Trusted proxies.");
    return steps;
  }
  const by = s.manual_ports ? "On your router, forward" : "CineVault asks your router to open this itself (UPnP or NAT-PMP). If it can't, forward";
  steps.push(`${by} outside port ${outPort} (TCP) to ${here} port ${s.https_port}.`);
  if (s.mode === "letsencrypt" && s.verify !== "dns") steps.push(`For Let's Encrypt's check, forward outside port 80 (TCP) to ${here} port ${s.acme_port}.`);
  if (s.dns?.keep_pointed && s.dns.name) steps.push(`${s.dns.name} is kept pointed at your home by CineVault.`);
  else if (s.address && !isIP(s.address)) steps.push(`Point ${s.address} at your home's public IP address (with your domain's DNS, or a dynamic DNS service if it changes).`);
  steps.push("If this machine has a firewall, let those ports in.");
  return steps;
}

/** "Firefox on Windows" from a browser's user agent. */
export function deviceName(agent = ""): string {
  const browser = /Edg\//.test(agent)
    ? "Edge"
    : /OPR\//.test(agent)
      ? "Opera"
      : /Firefox\//.test(agent)
        ? "Firefox"
        : /Chrome\//.test(agent)
          ? "Chrome"
          : /Safari\//.test(agent)
            ? "Safari"
            : "";
  const os = /iPhone|iPad/.test(agent)
    ? "iOS"
    : /Android/.test(agent)
      ? "Android"
      : /Windows/.test(agent)
        ? "Windows"
        : /Mac OS X|Macintosh/.test(agent)
          ? "macOS"
          : /CrOS/.test(agent)
            ? "ChromeOS"
            : /Linux/.test(agent)
              ? "Linux"
              : "";
  if (browser && os) return `${browser} on ${os}`;
  return browser || os || "A browser";
}

/** The certificate in words: "Let's Encrypt for media.example.com, until 4 Mar 2027". */
export function certLine(v: Pick<RemoteView, "certificate">): string {
  const c = v.certificate;
  if (!c.source || !c.not_after || !(c.names ?? []).length) return c.working ? "Asking Let's Encrypt…" : "No certificate yet.";
  const until = new Date(c.not_after).toLocaleDateString(undefined, { day: "numeric", month: "short", year: "numeric" });
  const from = c.source === "letsencrypt" ? "Let's Encrypt" : c.source === "selfsigned" ? "Self-signed" : `Uploaded (${c.issuer || "unknown issuer"})`;
  return `${from} for ${(c.names ?? []).join(", ")}, until ${until}`;
}

/** True for an IPv4 or IPv6 address rather than a domain name. */
export function isIP(a: string): boolean {
  return /^\d{1,3}(\.\d{1,3}){3}$/.test(a) || a.includes(":");
}

/** The free DNS services, with how to get a name and key from each. */
export const DNS_SERVICES = {
  desec: {
    label: "deSEC",
    site: "https://desec.io",
    example: "yourname.dedyn.io",
    note: "A non-profit. Free names end in .dedyn.io.",
    steps: [
      "Sign up at desec.io and ask for a free dynDNS name, like yourname.dedyn.io.",
      "Copy the token deSEC gives you (or make one under Token management).",
      "Enter the name and paste the token below.",
    ],
  },
  duckdns: {
    label: "Duck DNS",
    site: "https://www.duckdns.org",
    example: "yourname.duckdns.org",
    note: "The quickest to sign up for. Free names end in .duckdns.org.",
    steps: [
      "Sign in at duckdns.org (with Google, GitHub, Reddit or X).",
      "Add a name, like yourname.",
      "Copy the token shown at the top of the page, and paste it below with the name.",
    ],
  },
} as const;
export type DNSService = keyof typeof DNS_SERVICES;

/** A DNS record someone adds at their own domain's DNS host. */
export interface DNSRecord {
  type: "A" | "CNAME";
  name: string;
  /** The same name as most DNS hosts want it typed (without the domain). */
  short: string;
  value: string;
  why: string;
}

/** "home" from "home.example.com": what most DNS hosts want typed. */
function shortName(name: string): string {
  const parts = name.split(".");
  return parts.length > 2 ? parts.slice(0, -2).join(".") : "@";
}

/** The records an own domain needs: where the name points, and the hand-off
 *  of Let's Encrypt's check to the free name. */
export function ownDomainRecords(s: RemoteSettings, publicIP?: string): DNSRecord[] {
  const free = s.dns.name;
  if (!s.address || !free) return [];
  const out: DNSRecord[] = [];
  if (s.dns.keep_pointed) {
    out.push({ type: "CNAME", name: s.address, short: shortName(s.address), value: free, why: "Your domain follows the free name, which this server keeps pointed at your home." });
  } else {
    out.push({ type: "A", name: s.address, short: shortName(s.address), value: publicIP || "your home's public IP address", why: "Your domain points at your home." });
  }
  const check = "_acme-challenge." + s.address;
  out.push({ type: "CNAME", name: check, short: shortName(check), value: "_acme-challenge." + free, why: "Hands Let's Encrypt's check to the free name, so no key to your domain is needed and port 80 stays closed." });
  return out;
}

export type StepState = "ok" | "bad" | "wait" | "off";
export interface StatusRow {
  id: string;
  label: string;
  state: StepState;
  detail: string;
}

export const SHARED_TEXT = {
  cgnat:
    "Your internet provider shares one outside address between several homes (CGNAT), so nothing from outside can reach this server over IPv4, and no router setting changes that. Ways out: ask your provider for a public IP address (sometimes free, sometimes a small fee); use IPv6 if your provider offers it; or use a VPN such as Tailscale and add its range (100.64.0.0/10) to the home network under Advanced.",
  double:
    "There's a second router in front of yours: your router's outside address is a private one. Put the provider's router in bridge mode, or open the same port on it too.",
};

/** How each part of remote access is going, in the order it happens. */
export function statusRows(v: RemoteView): StatusRow[] {
  const s = v.settings;
  const rows: StatusRow[] = [];
  if (s.mode === "off") return rows;
  if (s.dns.provider && s.dns.keep_pointed) {
    rows.push(
      v.dns.error
        ? { id: "name", label: "Your name", state: "bad", detail: v.dns.error }
        : v.dns.ip
          ? { id: "name", label: "Your name", state: "ok", detail: `${s.dns.name} points to this home (${v.dns.ip}).` }
          : { id: "name", label: "Your name", state: "wait", detail: `Pointing ${s.dns.name} at this home…` },
    );
  }
  if (v.handoff) {
    rows.push(
      v.handoff.ok
        ? { id: "handoff", label: "Your domain's records", state: "ok", detail: `${v.handoff.from} hands the check to ${v.handoff.to}.` }
        : { id: "handoff", label: "Your domain's records", state: "bad", detail: v.handoff.problem || "The hand-off record isn't there yet." },
    );
  }
  if (s.mode !== "proxy") {
    const out = s.port || s.https_port;
    if (s.manual_ports) {
      rows.push({ id: "router", label: "Router", state: "off", detail: `Opened by hand: forward outside port ${out} to this server's port ${s.https_port}.` });
    } else if (v.router.working) {
      rows.push({ id: "router", label: "Router", state: "wait", detail: "Asking the router to open the port…" });
    } else if (v.router.method) {
      const ports = (v.router.ports ?? []).map((p) => `${p.outside} → ${p.inside}`).join(", ");
      rows.push({ id: "router", label: "Router", state: "ok", detail: `Opened with ${v.router.method}: outside ${ports}.` });
    } else {
      rows.push({ id: "router", label: "Router", state: "bad", detail: v.router.error || "The router hasn't opened the port." });
    }
  }
  if (v.shared) rows.push({ id: "shared", label: "Your internet connection", state: "bad", detail: SHARED_TEXT[v.shared] });
  if (s.mode === "letsencrypt") {
    const c = v.certificate;
    rows.push(
      c.working
        ? { id: "cert", label: "Certificate", state: "wait", detail: "Asking Let's Encrypt (this takes a minute or two by DNS)…" }
        : c.not_after && c.source === "letsencrypt"
          ? { id: "cert", label: "Certificate", state: "ok", detail: certLine(v) }
          : c.error
            ? { id: "cert", label: "Certificate", state: "bad", detail: c.error }
            : { id: "cert", label: "Certificate", state: "wait", detail: "Not got yet." },
    );
  }
  return rows;
}
