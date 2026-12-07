import type { RemoteMode, RemoteSettings, RemoteView } from "./api";

// Settings → Remote access: the choices in words, router steps, devices.

export const MODES: { id: RemoteMode; label: string; note: string }[] = [
  { id: "letsencrypt", label: "Let's Encrypt (recommended)", note: "A free certificate for your domain, got and renewed by this server. Needs a domain name and outside port 80 forwarded for its check." },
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
  steps.push(`On your router, forward outside port ${outPort} (TCP) to ${here} port ${s.https_port}.`);
  if (s.mode === "letsencrypt") steps.push(`For Let's Encrypt's check, forward outside port 80 (TCP) to ${here} port ${s.acme_port}.`);
  if (s.address && !isIP(s.address)) steps.push(`Point ${s.address} at your home's public IP address (with your domain's DNS, or a dynamic DNS service if it changes).`);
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
  if (!c.source || !c.not_after) return c.working ? "Asking Let's Encrypt…" : "No certificate yet.";
  const until = new Date(c.not_after).toLocaleDateString(undefined, { day: "numeric", month: "short", year: "numeric" });
  const from = c.source === "letsencrypt" ? "Let's Encrypt" : c.source === "selfsigned" ? "Self-signed" : `Uploaded (${c.issuer || "unknown issuer"})`;
  return `${from} for ${(c.names ?? []).join(", ")}, until ${until}`;
}

/** True for an IPv4 or IPv6 address rather than a domain name. */
export function isIP(a: string): boolean {
  return /^\d{1,3}(\.\d{1,3}){3}$/.test(a) || a.includes(":");
}
