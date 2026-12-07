# Remote access and HTTPS

Draft 2, 7 Dec 2026. Decisions complete; phases 1 and 2 built.

Reaching your server from outside the home, safely, without depending on anyone else's servers. Covers ADM-15 (HTTPS) and REM-01 (remote streaming); linked servers (REM-10) build on it.

## Decisions (owner, 6 Dec)

1. **HTTPS: Let's Encrypt by default**, with **Upload my own certificate**, **A reverse proxy does HTTPS** or **Self-signed** to choose instead. **Off** means home network only.
2. **The address is yours**: your domain name or IP address, and the outside port. No CineVault-provided names.
3. **No relay and no CineVault-run server** in the path. Not depending on someone else's servers is the point (unlike Plex). REM-02 (a relay) stays off the plan.
4. **From outside: HTTPS only.** Failed sign-ins are slowed per address. A **Settings only from home** switch. A list of extra addresses and subnets that count as **home**. A **signed-in devices** list with Sign out.
5. **HTTPS listens on port 8443** on the server (changeable); the router maps any outside port to it.

Chosen by Claude when asked "do whatever you think is best":

6. **Let's Encrypt's check is HTTP-01.** Outside port 80 is forwarded to port **8480** on the server (changeable), which answers the check and sends everything else to HTTPS. A DNS-01 check (for people who can't open port 80) comes in phase 2.
7. **A Let's Encrypt certificate is only for domain names.** An IP address gets Self-signed or an uploaded certificate. Saving Let's Encrypt with an IP is refused with a reason.
8. **Testing reachability**: getting the certificate proves port 80 reaches the server. An opt-in "check from outside" through the CineVault Cache may come later; it's never required.
9. **Home** is the private ranges (127.0.0.0/8, 10/8, 172.16/12, 192.168/16, 169.254/16, ::1, fc00::/7, fe80::/10) plus the ones listed. A **trusted proxy** list says whose X-Forwarded-For and X-Forwarded-Proto are believed; nobody else's are.
10. **UPnP** (opening the router's ports automatically): a switch, on by default (built in phase 2, with NAT-PMP).

Owner, 7 Dec: **anyone should be able to use this**, homes with dynamic addresses included, through dynamic DNS, with advanced choices for people with static IPs and their own domains, and **no CineVault middleman**: connections are direct, peer to peer. Not everyone is technical. Asked "what's the safest way?" for Let's Encrypt (its checking addresses aren't published and change, so port 80 can't be limited to them):

11. **The DNS check, with no port 80, is the default.** The check's TXT record goes to a **free DNS service** CineVault talks to itself: **deSEC** (non-profit, .dedyn.io names) or **Duck DNS** (.duckdns.org), the first two. Its key is kept in `tls/dns.token` (mode 600), never shown again or sent to the browser.
12. **An own domain hands the check to the free name with a CNAME** (`_acme-challenge.home.example.com` → `_acme-challenge.yourname.dedyn.io`), so no key to the domain's DNS host is needed. GoDaddy's API keys, for instance, reach the whole account and can't be limited to one record. CineVault checks the CNAME before asking Let's Encrypt and says what to add.
13. **Dynamic DNS through the same service**: CineVault keeps the free name pointed at the home's address (checked every 10 minutes); the service itself reports the address (deSEC's checkipv4.dedyn.io, Duck DNS's update reply), so no address-lookup service is involved. An own domain on a dynamic address points at the free name with a CNAME.
14. **"Set it up for me" is the default view**; everything else is under **Advanced**.
15. **CGNAT** (an internet provider sharing one address between homes): detected and explained; no relay. Ways out: a public IP from the provider, IPv6, or a VPN such as Tailscale.
16. **Linked servers check each other's reachability** on request (later, with linked servers): a test from outside with no CineVault service.

## What it does

### "Set it up for me" (phase 2, the default view)

1. **The address people use**: **A free name** (yourname.dedyn.io or yourname.duckdns.org), or **My own domain** with whether the home's address stays the same or changes.
2. **The free name**: deSEC or Duck DNS, each with its three sign-up steps, a link, the name and the token.
3. **Your router**: CineVault opens outside port (8443 by default) → this server's 8443 with UPnP, else NAT-PMP, renews it every 20 minutes and closes it when remote access is turned off. **I've forwarded the port on my router myself** turns that off.
4. **Own domain only**: the records to add at the domain's DNS host, with the short names most hosts want (`home`, `_acme-challenge.home`): an A record to the home's address (static) or a CNAME to the free name (changing), and the check's CNAME.
5. **Turn on remote access** (Let's Encrypt, checked by DNS). A list then shows each step: ✓ the name points here, ✓ the domain's records, ✓ the router port (with UPnP or NAT-PMP), ✗ a shared address (CGNAT or a second router, explained), ✓ the certificate; **Check again** and **Get a certificate now**.

The router's outside address shows whether the home shares its address: in 100.64.0.0/10 is CGNAT; a private one is a second router in front; a public one that differs from the address the DNS service saw is CGNAT too.

### Advanced (phase 1, with phase 2's choices added)

**Settings → Remote access** (admins):
- **HTTPS**: the five choices, each explained. Let's Encrypt has **How Let's Encrypt checks the name**: by DNS (default with a DNS service) or on port 80.
- **Free DNS service**: deSEC or Duck DNS, the name, the token, and **Keep the free name pointed at this home's address**.
- **Router**: **Open the port on the router automatically** (on by default).
- **The address people use**: domain or IP, outside port, the HTTPS port on this server. For Let's Encrypt: an optional email for expiry notices, the check's port, and "Use Let's Encrypt's test service".
- **Set up**: the router steps in words, using this server's own address. For example: forward outside 443 to 10.150.125.60:8443, and outside 80 to 10.150.125.60:8480. For a proxy, where to point it.
- **Your certificate** (Upload): certificate with chain and private key, PEM. They're checked to match before they're kept.
- **Status**: the certificate (who issued it, for which names, until when, the last error) and what's listening. **Get a certificate now** for Let's Encrypt.
- **Home network**: always-home ranges shown; extra ones and trusted proxies one per line; **Settings and admin changes only from the home network**.
- **Signed-in devices**: everyone's, with Sign out.

**My account → Your signed-in devices**: your own, with Sign out (not the one you're on; use Sign this device out for that).

Rules for a visitor from outside the home network:
- **Over plain HTTP**: the web app is redirected to the HTTPS address; the API answers 403 `https_required`. With Off, outside visitors get nothing.
- **Failed sign-ins**: after 20 from one address, that address waits 30 minutes (on top of the per-account limit). Home isn't affected.
- **Settings only from home**: admin calls from outside answer 403. It can't be turned on from outside, so you can't lock yourself out.
- **Cookies** are marked Secure over HTTPS.

Certificates:
- Kept in the data directory under `tls/`, mode 600.
- Let's Encrypt is renewed 30 days before expiry (checked twice a day). A failure is shown and retried, never fatal.
- The ACME client is CineVault's own (`pkg/acme`, standard library only).
- Self-signed lasts two years, covers the server's names and addresses, and is remade when they change.

The plain HTTP listener on 8456 stays as it is for the home network.

Devices: each signed-in device records its last address, whether that was home, and its browser (migration 0049).

## API

| Call | |
|---|---|
| `GET /api/settings/remote` | Settings, URL, certificate, listeners, always-home ranges, this server's addresses, your address and whether it's home |
| `PUT /api/settings/remote` | Save; refused with a reason if it doesn't make sense |
| `POST /api/settings/remote/certificate` | `{"certificate", "key"}` (PEM) for Upload |
| `POST /api/settings/remote/renew` | Ask Let's Encrypt now |
| `POST /api/settings/remote/retry` | Open the router's ports and point the name here again now |

`PUT /api/settings/remote` also takes `"verify": "dns" \| "http"`, `"dns": {"provider": "desec" \| "duckdns", "name", "keep_pointed"}`, `"manual_ports"`, `"advanced"`, and `"dns_token"` (kept apart; left out keeps the saved one, "" removes it). GET adds `dns` (`token_set`, `ip`, `pointed_at`, `error`; never the token), `router` (`method`, `external_ip`, `ports`, `error`), `shared` (`cgnat` or `double`) and `handoff` (`from`, `to`, `ok`, `problem`).
| `GET /api/me/devices`, `DELETE /api/me/devices/{id}` | Your devices |
| `GET /api/devices`, `DELETE /api/devices/{id}` | Everyone's (admins) |

## Phases

- **Phase 1 (built 6 Dec)**: everything above.
- **Phase 2 (built 7 Dec)**: the DNS check through deSEC or Duck DNS, the CNAME hand-off for own domains, dynamic DNS, UPnP and NAT-PMP, CGNAT and second-router detection, "Set it up for me".
- **Phase 3**: more DNS services (Cloudflare for people whose domain is there); PCP (NAT-PMP's successor) and IPv6 (AAAA records, pinholes); linked servers checking each other's reachability; certificate fingerprints in invites so apps and linked servers trust a server directly.
- **Later**: two-factor sign-in for outside; a maximum remote quality per person (PLY-09, REM-08); linked servers (REM-10).
