# Feature spec: Accounts, households and sharing

Status: Draft 3 · 29 Nov 2026 · decisions complete · phases 1 to 4 built, with ratings for every library (migrations 0023 to 0028) · Related: [feature list](../research/feature-master-list.md) rows USR-01, USR-02, USR-08, USR-12 to USR-14, REM-01, REM-04, REM-10, ADM-15 · [earlier version notes](../research/earlier-version-notes.md)

## Decisions log

| # | Question | Decision (29 Nov 2026) |
|---|---|---|
| 1 | Can someone without a CineVault server use mine? | **Yes, as a guest account** I create on my server. Guests are hidden from my household: they never appear in profile pickers, user switching or household activity, in the web app or in later apps (mobile, Roku, Fire TV). |
| 2 | Can a friend I share with share my server on to others? | **No.** A linked server passes my content only to its own household; guests can't invite anyone. |
| 3 | Where do my titles appear on a linked server? | **A separate section** ("From Justin's server"). **Search covers both**: the friend's own titles first, mine after, and a title in both shows the friend's copy first. |
| 4 | Who streams the video? | **My server, directly** to the friend's apps. My conversion and bandwidth limits apply to the link. |
| 5 | What does my server learn about the friend's household? | **The minimum:** an anonymous, stable ID per viewer (for resume points), whether the viewer may see unrated titles, and that viewer's age limit. No names. More can be added later. |
| 6 | Can I see what's watched through a share? | **Yes.** Every play is recorded against its source: my household (per person), each guest, each linked server (as a whole). So I can tell what nobody in my household watches but someone I share with does, and what nobody watches at all. |
| 7 | Titles with no age rating? | **Hidden when shared.** Sharing is by library; a title with no rating (from TMDb, the cache or set by hand) is hidden from the link until it gets one, then appears. Each link has an **Allow titles with no rating** switch, off by default, for libraries such as home movies. The same rule and switch apply to guests and to household accounts with an age limit. |
| 8 | Viewers in other countries? | **Each limit is checked in its own country's ratings, and a title must pass every one.** A title with no rating in that country counts as unrated (decision 7). |
| 9 | Names in reports? | **Guests by name** (they're my accounts); **linked servers only as the link** ("Bob's server"). |
| 10 | Who decides whether a viewer sees unrated titles? | **Both sides.** The sharing owner allows unrated titles **per shared library** (home movies yes, movies no). Each account has its own **Allow unrated items** switch, set only by someone above it (the owner, an admin, a parent; never a child, never the account itself if it has an age limit). An unrated title shows only when the library allows it **and** the viewer's account does. With the switch on, the parent takes responsibility for what unrated titles their child sees. |
| 11 | Signing in at home? | **Every device signs in once** with email and password and stays signed in (30 days). It then **always opens on "Who's watching?"**, Netflix style: picking a profile needs that profile's PIN, so nobody can carry on as the previous person. The chosen profile lasts until the browser closes or 2 hours without use; "Switch profile" goes back to the picker. *Changed 1 Dec 2026:* the time is a setting, Settings → Users → **Back to Who's watching after** (5, 10, 15 or 30 minutes, 1, 2 (default) or 4 hours, or never), counted across every CineVault tab in the browser and paused while anything plays, like a screen lock; and **Ask in every new tab** (off by default) makes a new tab start on the picker while other tabs carry on. Both work together. A child who needs a grown-up's PIN to switch (decision 16) keeps their profile: neither applies, and their profile lasts at least 2 hours without use. |
| 12 | Sign-in name? | **Email and password.** |
| 13 | Existing installs? | **The owner keeps everything:** the first account made on an existing server is the owner, with its watch progress, Home layout and settings. Making it needs the one-time setup code the server prints in its log, so nobody else on the network can claim the server first. |
| 14 | How is it built? | **In layers, each tested on the server:** (1) owner, household members, sign-in, "Who's watching?" with PINs, every API call checked; (2) library permissions and age limits; (3) children and guests; (4) each person's own progress and Home layout. |
| 15 | Progress for a title on both servers? | **Each copy keeps its own place:** watching Bob's copy of a film doesn't move where my copy resumes, since the two can be different cuts or lengths. Finishing Bob's copy does mark mine watched (built with linked servers). |
| 16 | Can a child leave their profile alone? | **Each child has a Require PIN to switch users switch, set by a grown-up, on by default.** On: leaving needs a grown-up's PIN. Off: the child can go back to Who's watching; any other profile still needs its own PIN. |
| 17 | Books, comics and music have no film certificate; how are they rated? | **Four ways, most specific first:** (1) a rating set by hand, for one title or for everything a library page shows (by artist or author, series, genre, "Not rated"…); (2) what the files say: a song or music video marked explicit (its edition, an iTunes advisory tag, "(Explicit)" in its name) counts as "Explicit music counts as" (18+ unless changed), every song of an album marked clean makes it All ages, a comic's ComicInfo.xml AgeRating gives its age; (3) the sources: the CineVault Cache's age for a subscriber, then Google Books (mature, Young Adult, Juvenile) and Open Library (young adult and children's subjects); (4) the library's **Titles with no rating count as** (Hidden by default, or an age). Explicit songs are hidden from an album, and explicit files from a title, for anyone whose limit is below explicit; clean "not explicit" never lowers a music video's age. Files that say neither get the mark other servers' copies of the same recording carry, or the cache's research found (recordings by audio fingerprint, migration 0030). |

## 1. Goal

One server owner, their household, people they share with, and other CineVault owners they link to, each seeing exactly what the owner allows. Age limits follow a viewer everywhere: a child limited to PG-13 on a friend's server gets PG-13 on mine too.

## 2. Who's who

| Kind | Lives on | Created by | Notes |
|---|---|---|---|
| **Owner** | My server | Setup (first run) | One per server. Registers the server (USR-13); the only one who can change links, guests and server settings. |
| **Household member** | My server | Owner | Adults in my home. Can be made admins. |
| **Child** | My server | Owner or a household admin | A household member with safeguards (§4). |
| **Guest** | My server | Owner | Someone without their own server. Hidden from the household (§3). |
| **Linked server** | Their server | Them, after accepting my invite | Another CineVault owner (Bob). I set what the link allows; Bob's server passes it to Bob's household (§5). |

Every account has a name, an email and password (USR-12 rules; not a child, who never signs a device in), a 4–8 digit PIN for "Who's watching?" (USR-02; required for every adult, optional for a child or a guest), avatar (USR-14) and its own profile settings: overlays, playback defaults, autoplay per media type (see the earlier notes), and the Home layout (Customize Home: their own, `/api/me/home`, or else the server's default, `/api/settings/home`).

## 3. Guests are invisible to the household

- Not listed in "Who's watching?", fast user switching, or any app's profile picker. A guest signs in with email and password on their own device.
- Their plays don't show in household rows (Continue, Recently watched) or household activity. The owner sees them under **Sharing → Guests**, and in reports (§7) as their own source.
- A guest has library permissions like anyone else (None, View; never Edit), starting with no library until one is shared, and an optional age limit and last day (after it, signed out and refused). A stream limit comes with play tracking (§7).
- A guest can't create accounts or invite anyone.

## 4. Library permissions and age limits

- Per library and per account: **None** (hidden entirely), **View**, or **Edit** (fix matches and change its titles' details; scanning and library settings stay with admins; household only). The owner and admins see and edit everything.
- **Age limit** per account: the highest rating allowed in the account's rating region, for example PG-13 (US) or 12 (GB). Titles above it are hidden everywhere: libraries, Home, search, collections, Continue. Ratings come from `titles.content_ratings` (migration 0022), which hold every country's rating, so each viewer is checked in their own region.
- **Titles with no rating** in the viewer's region are hidden from accounts with an age limit and from guests, unless that account's **Allow unrated items** switch is on (off by default). Once a title gets a rating, from TMDb, the cache or by hand, it's checked like any other and appears if it passes.
- **Who sets Allow unrated items:** only someone above the account: the owner, a household admin, or a child's parent. An account with an age limit can't change it for itself. With it on, a parent accepts that unrated titles (home movies, say) bypass the child's age limit, so checking that they're suitable is on them.
- **Ratings by hand:** Edit details on a title sets its rating for the server's region, saved and locked like other edited fields, so home movies and other titles no source rates can be shared.
- Children also get: no Settings, no Edit, no changing their own PIN or signing the device out, and leaving the child's profile needs any household adult's PIN unless the child's **Require PIN to switch users** is off (decision 16); optional time limits later.

## 5. Linking servers

**Setting up.** I create an invitation for Bob in Sharing → Linked servers, choosing what it allows. Bob pastes the invitation into his server, which then holds a key for my server; I can pause or remove the link at any time, and Bob can leave it.

**What I set per link** (Bob can't change any of it):
- Which libraries Bob's server sees (a library can never be Edit over a link).
- A **ceiling** age rating: nothing above it reaches Bob's household, whatever his own settings say.
- **Allow titles with no rating, per shared library:** off by default, so a library's unrated titles stay hidden until they're rated. Turn it on for, say, the home movies library shared with my cousin, and leave it off for Movies. I can change it, like everything here, by editing how I share.
- Downloads allowed or not; maximum streams at once; maximum quality or bitrate; an optional expiry.

**What Bob's server does:**
- Shows my libraries as a separate section, under my server's name, to the household members Bob allows.
- Applies Bob's own limits too: if his child is limited to PG-13, my R-rated titles are hidden from her. My unrated home movies reach her only if I allow unrated titles for that library **and** Bob has turned on Allow unrated items for her account.
- Searches my server alongside his own: his titles first, then mine; when both have a title (same TMDb or other ID), his copy leads and mine is listed as "Also on Justin's server".

**How limits are enforced.** Bob's server asks my server for lists, search results and playback on behalf of one viewer, sending that viewer's anonymous ID, whether their account allows unrated items, age limit and rating region. **My server checks every request itself:** a title must pass my ceiling for the link (in my rating region) and the viewer's limit (in the viewer's region), so a misbehaving or out-of-date server can't loosen either. A title unrated in either region is shown only if the link allows unrated titles for that library and the viewer's account allows unrated items. Titles are filtered before anything is returned, so a hidden title is never listed, searched or playable.

**No re-sharing.** Content from a link is only offered to Bob's household members: never to Bob's guests or Bob's own links. My stream limit for the link is the backstop.

**Streaming.** My server gives Bob's app a short-lived playback ticket, and the app streams straight from my server: direct play or my conversion, within the link's quality and stream limits. This needs my server reachable from outside: HTTPS (ADM-15) and remote access (REM-01), phases 1–2 built 6–7 Dec ([remote-access.md](remote-access.md)).

## 6. Privacy

- My server never learns names, emails or devices in Bob's household: only the anonymous viewer ID, age limit and region per request. The ID is stable per viewer per link, so resume points work, and means nothing outside the link.
- Bob's server learns nothing about my household.
- Guests see only what their permissions allow, and nothing about other accounts.

## 7. Tracking plays

Every play is recorded: title, version, when, how long, and its **source**: a household member, a guest, or a linked server (as a whole; the anonymous viewer IDs are kept only for resume). This gives the owner:

- **Activity:** live streams, with linked ones shown as "Bob's server".
- **Reports:** per title, plays by my household vs. by guests vs. by each link; "Not watched by the household, watched by someone I share with"; "Not watched by anyone since…" for clearing space.

## 8. Data (first sketch)

- `users`: kind (owner, member, child, guest), parent, name, email, password hash, PIN hash, avatar, rating region, age limit, allow unrated items, admin flag, disabled, expires.
- `library_access`: user, library, level (none, view, edit).
- `server_links`: name, direction (I share / shared with me), key, status (invited, active, paused, removed), ceiling rating and region, download, max streams, max bitrate, expires; plus the libraries shared, each with allow unrated titles.
- `link_viewers`: link, anonymous viewer ID, first and last seen (for resume points).
- `plays` (built, 0026): title (and its name, kept if the title goes), version, user (and their name, kept if they're removed), source (household, guest; link later), started, last saved, seconds. One row per sitting: saves under 30 minutes apart, at most a minute counted per save.
- Progress (resume points) is per person (0026); link viewers come with linked servers. Each person's own Home layout is `users.home_layout` (none: the server's default).

## 9. Build order

1. **Accounts:** owner (from first-run setup), household members and children, sign-in, PINs and switching, password rules, permissions and age limits. Existing installs: the first sign-in creates the owner, who keeps all current settings and progress.
2. **Guests**, hidden from the household (§3).
3. **HTTPS and remote access** (ADM-15, REM-01): phases 1–2 built 6–7 Dec (phase 2: "Set it up for me", Let's Encrypt by DNS, dynamic DNS, router ports by UPnP/NAT-PMP), see [remote-access.md](remote-access.md).
4. **Linked servers:** invitations, browsing, search, streaming, enforcement (§5).
5. **Plays and reports** (§7). Recording starts with step 1, so there's history by the time reports are built.

## 10. Open questions

None. Decisions 7 to 17 settled the rest on 29 Nov 2026.
