import { describe, expect, it } from "vitest";
import type { RemoteSettings } from "./api";
import { certLine, deviceName, lines, routerSteps } from "./remote";
import { parseRoute } from "./router";

const base: RemoteSettings = { mode: "letsencrypt", address: "media.example.com", https_port: 8443, acme_port: 8480, home_networks: [], trusted_proxies: [], admin_home_only: false };

describe("remote access", () => {
  it("has its Settings page", () => {
    expect(parseRoute("/settings/remote")).toEqual({ page: "settings", section: "remote" });
  });
  it("reads lists one per line or with commas", () => {
    expect(lines(" 100.64.0.0/10\n\n192.168.5.2, 10.1.1.1 10.2.2.0/24;10.3.3.3 ")).toEqual(["100.64.0.0/10", "192.168.5.2", "10.1.1.1", "10.2.2.0/24", "10.3.3.3"]);
  });
  it("says what to set up on the router", () => {
    const le = routerSteps({ ...base, port: 443 }, ["fe80::1", "10.150.125.60"]);
    expect(le[0]).toBe("On your router, forward outside port 443 (TCP) to 10.150.125.60 port 8443.");
    expect(le[1]).toContain("outside port 80 (TCP) to 10.150.125.60 port 8480");
    const self = routerSteps({ ...base, mode: "selfsigned", address: "203.0.113.7" }, ["10.0.0.2"]);
    expect(self.some((s) => s.includes("port 80"))).toBe(false);
    expect(self.some((s) => s.includes("public IP"))).toBe(false);
    expect(routerSteps({ ...base, mode: "proxy" }, ["10.0.0.2"])[0]).toContain("http://10.0.0.2:8456");
    expect(routerSteps({ ...base, mode: "off" }, [])[0]).toContain("home network");
  });
  it("names devices and certificates", () => {
    expect(deviceName("Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Safari/537.36")).toBe("Chrome on Windows");
    expect(deviceName("Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1")).toBe("Safari on iOS");
    expect(deviceName("Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0")).toBe("Firefox on Linux");
    expect(deviceName("")).toBe("A browser");
    expect(certLine({ certificate: { source: "", working: true } })).toBe("Asking Let's Encrypt…");
    expect(certLine({ certificate: { source: "letsencrypt", names: ["media.example.com"], not_after: "2027-03-04T00:00:00Z" } })).toMatch(/^Let's Encrypt for media.example.com, until /);
  });
});
