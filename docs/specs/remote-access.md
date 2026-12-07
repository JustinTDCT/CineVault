# Remote access and HTTPS

Draft 1, 6 Dec 2026. Decisions complete; phase 1 built.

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
10. **UPnP** (opening the router's ports automatically): a switch, on by default, in phase 2.

## What it does (phase 1)

**Settings → Remote access** (admins):
- **HTTPS**: the five choices, each explained.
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
| `GET /api/me/devices`, `DELETE /api/me/devices/{id}` | Your devices |
| `GET /api/devices`, `DELETE /api/devices/{id}` | Everyone's (admins) |

## Phases

- **Phase 1 (built 6 Dec)**: everything above.
- **Phase 2**: UPnP and NAT-PMP port opening (a switch, on by default); the DNS-01 check with common DNS providers' APIs (Cloudflare first) for people who can't open port 80; a "check from outside" button (opt-in, through the cache).
- **Later**: two-factor sign-in for outside; a maximum remote quality per person (PLY-09, REM-08); linked servers (REM-10).
