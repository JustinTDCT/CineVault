# Channels

**Status:** Draft 1, decisions complete (the owner, 6 Dec 2026). **Phase 1 built 6 Dec** (migrations 0047, 0048) and **tried on .60 by the owner 6 Dec** (a 90's music video channel, live and on demand). §11 is what was built, §12 what phase 1 leaves out.
**Feature list:** LTV-07, virtual channels from your own library (622 votes on Plex; Plex, Jellyfin and Emby don't have it, people add ErsatzTV or Tunarr). LTV-06 (channel groups, numbering) in part.

A channel plays your own libraries back to back like a TV station: an all-music-video channel that runs like MTV, an 80s channel, a cartoons channel, a films-and-music-videos mix. Each one is built from rules over the libraries you already have, mixing any kinds, and plays **live** (everyone sees the same thing at the same time) or **on demand**.

## 1. Decisions

| # | Question | Decision |
|---|---|---|
| 1 | Live or on demand? | **Both.** Live by default; On demand beside it (§5). |
| 2 | Who gets it? | **Subscribers only** (CineVault Cache). Without an active subscription channels don't show and their schedules stop, but **nothing is deleted**: renewing brings every channel back as it was. |
| 3 | Who makes channels? | **Anyone** makes their own. They can **share** one (with Everyone, or Picked people); others see it in Settings → Channels and **Add** it. **Admins** can make **server-wide** channels, shown to everyone automatically (each person can hide one). **Linked servers** that are also subscribed can get shared channels too (§8). |
| 4 | Age limits and access | A channel's rating is the **highest rating of anything it can play**. A person sees a channel only if they can see every library it draws from and its rating is within their limit; otherwise it's hidden, like a library. A **"Rated up to…"** rule keeps a channel (a kids' channel) under a rating, so new titles can't push it over. The same check applies to someone adding a shared channel. To adjust later if needed. |
| 5 | Songs and books | **Songs play** with the album cover and track details on screen. **Audiobooks and ebooks are left out.** |
| 6 | Does it count as watching? | **Background TV:** it never marks anything watched or touches Continue or Resume. Whether plays go in **History** is a **switch on each channel** (off by default). |
| 7 | Filler and padding | **Back to back** in phase 1; no filler, no padding to the hour. |
| 8 | Other apps (M3U and XMLTV for Plex, Jellyfin, VLC, TV apps) | **Planned for now, not built**: the schedule is designed to feed it (§9). |
| 9 | Sharing a channel | Shared with **Everyone** or **Picked people**. Guests are never in "Everyone"; they're offered a channel only when picked by name. |
| 10 | A channel someone else made | Adding it **follows** the maker's changes (it can be hidden or removed). **Make a copy** gives an editable channel of your own. |
| 11 | Server-wide channels | Shown to everyone automatically (who may see them); each person can hide one. |
| 12 | Live and shared channels | Live is **one schedule per channel**: Bob's live channel shows Joe the same thing if Joe adds it. |
| 13 | A channel that runs out | A fresh shuffle each time round, no repeats until everything has played once, and never the same item twice in a row. |
| 14 | Numbers | **Channel numbers, one list for the server.** Admins number server-wide channels; personal channels take the next free number. Each person can reorder their own Guide. |
| 15 | Where it lives | One **Channels** line in the side menu opens the **Guide** (which has **+ New channel**). Each person **pins** the channels they want; pinned ones sit under Channels in a group that **folds away** (changed 6 Dec, so channels don't fill the side menu; pins in `channel_pins`, migration 0048; folded or not is kept per person in the browser). **Settings → Channels** lists channels shared with you, to Add. |
| 16 | When | **Phase 1 next** (it needs nothing new from HTTPS), then HTTPS, remote access and linked servers; sharing channels between servers comes with linked servers. |

## 2. A channel

- **Name, number, logo** (uploaded, or letters made from its name), and who made it.
- **For:** just me; shared with Everyone or Picked people; or (admins) everyone on this server.
- **Sources:** any libraries of these kinds, mixed: films (and personal videos, adult films where the person may see them), TV, music videos, music. Or narrower: collections, shows, artists, albums.
- **Rules** (any combination, several groups joined by "or", such as "80s music videos" or "80s films"): genre, years or decade, age rating (and **Rated up to…**), length, edition, unwatched only (by the channel's maker), and later tags. Each rule group can weight how often its items come up.
- **Order:** shuffle (default); release order; shows in episode order (a whole show in turn, or **rotate**: each slot plays the next episode of a different show); albums in track order.
- **Settings:** Record plays in History (off); which edition or version plays (the best for the player, as now).
- **Its rating** is worked out from what it can play (decision 4) and shown on it.

## 3. The schedule (playout)

- The server keeps each live channel's schedule for the next **48 hours**, extending it as time passes, and rebuilds the not-yet-started part when the rules change or a library scan adds or removes something. A deleted file is skipped at play time.
- Each entry: start time, the file (version), the title (and episode or track), and its length (from the file). Shows in order remember which episode is next; shuffles remember what has played this time round (decision 13).
- **Stored**, so every viewer (and later other apps) gets the same answer to "what's on at 9:13": `channel_schedule(channel_id, starts_at, version_id, title_id, episode_id, track_id, seconds)`.
- Built in a background job, after scans and on rule changes; never in a request.
- A lapsed subscription stops building schedules; renewing starts them again from now (decision 2).

## 4. Watching live

- Opening a channel asks what's on now and how far in; the player starts that file at that point (direct play or converted, as now) and goes straight on to the next entry when it ends. The bar shows the channel's number and logo, what's on, and what's next.
- **Songs** show the album cover, song, artist and album (decision 5), with the next song shown near the end.
- **Music videos** show the MTV-style credits (the cache's, else artist, song, album and year from the library) at the start and end, and for 10 seconds after tuning in live part way through (owner, 6 Dec).
- **Up and down** (and a channel list in the player) change channel; numbers can be typed.
- Nothing is marked watched; plays go to History only when the channel says so, with source "channel" (decision 6).
- **The Guide:** a grid of every channel the person has, by time, now to 48 hours ahead; pick a slot to tune in now (live) or see what's coming.

## 5. On demand

- **On demand** beside Live plays the channel's rules from a fresh shuffle of the person's own, starting at the beginning of an item.
- It remembers where the person got to, so On demand carries on next time; **Start fresh** reshuffles; **Live** goes back to the shared schedule.
- Kept per person and channel: `channel_ondemand(user_id, channel_id, sequence, position)`.

## 6. Sharing and adding

- **Settings → Channels:** your channels (edit, share, delete), channels shared with you (**Add**), server-wide ones (**Hide** / **Show**), and the numbering (admins).
- Adding someone's channel follows their changes; **Make a copy** makes one of your own (new number, your rules). If the maker deletes it or stops sharing it, it goes from the people who added it.
- Every person still sees only channels that pass decision 4 for them.

## 7. Subscriptions

Channels need the server to be subscribed. Without it: the Channels group, the Guide and Settings → Channels don't show, schedules stop, the API answers 402. Channels, rules, numbers, shares and On demand places stay in the database untouched and come back on renewal.

## 8. Linked servers (with linked servers, after HTTPS)

When Bob's server shares a channel with mine (both subscribed): Bob's server builds the schedule and the video streams from Bob's server, as linked-server playback will. Bob's limits for my server and my household's limits both apply (accounts spec). It appears in my Settings → Channels to Add, with a number from my server's list.

## 9. Other apps (planned, not built)

So Plex, Jellyfin, VLC or a TV app can tune in: an M3U playlist of channels (number, name, logo, stream address) and an XMLTV guide from the stored schedule, both behind a token; and one continuous stream per channel, made by the server joining the entries into one HLS stream (converting where files differ). Phase 1 keeps the schedule stored and numbered so this needs only the stream and the two lists.

## 10. Phases

1. **Channels in CineVault:** channels with sources, rules and order; numbers; live schedule; watching live and On demand; songs with covers; the Guide; personal, shared (Everyone, Picked people) and server-wide channels; Add, Hide, Make a copy; subscriber gating; History switch.
2. **Between servers:** with linked servers.
3. **Other apps:** M3U, XMLTV and the continuous stream.
4. **Extras if wanted:** filler between items, padding to the hour, time blocks (Saturday-morning cartoons, a 9pm film).

## 11. Built in phase 1 (6 Dec)

- `internal/channels`: rules, orders, rounds (a seeded shuffle per round, the item that ended a round never starting the next), `Extend` (back to back from a time) and `Now`.
- Migration 0047: `channels` (number unique per server, scope, share_with, rules, cursor, rating, counts, stale), `channel_picks`, `channel_members` (added / hidden), `channel_items`, `channel_schedule`, `channel_ondemand`.
- The server's channel loop builds stale channels' items and extends every schedule to 48 hours, every 10 minutes, after scans and on save; a changed channel keeps the item playing and replaces what follows.
- API: `GET/POST /api/channels`, `GET/PUT/DELETE /api/channels/{id}`, `POST /api/channels/preview`, `GET /api/channels/guide`, `GET /api/channels/people`, `POST /api/channels/{id}/copy`, `PUT /api/channels/{id}/member`, `GET /api/channels/{id}/now`, `GET/POST /api/channels/{id}/ondemand`, `POST /api/channels/{id}/played`. 402 without a subscription (the list answers `subscribed: false`).
- Web: the side menu's Channels group, the Guide, a channel's page (On now, Watch live, On demand, Edit, Make a copy, Remove or Hide), the editor (with a live count of what it plays), the channel player (Live / On demand, Skip, Start fresh, ▲ ▼, songs with cover and details), Settings → Channels (Shared with you → Add, Your channels, Hidden → Show).

Changes from the owner's first use (6 Dec):
- Music videos show the MTV-style credits on a channel, live and on demand (§4).
- The side menu has one **Channels** line (the Guide) with each person's **pinned** channels under it, in a group that folds (decision 15; `channel_pins`, migration 0048).
- Nothing plays in the background: a channel is a timetable, and tuning in opens the scheduled file where the timetable says.

## 12. Not in phase 1 yet

- Uploaded logos (letters from the name for now); each person reordering their own Guide.
- Filters by collection, show, artist or album, unwatched only, and weights per rule group.
- A song with no cover shows black behind its details.

## 13. Open questions

None yet; the details of the rule editor and the Guide will be shown as screens for the owner to react to before they're finished.
