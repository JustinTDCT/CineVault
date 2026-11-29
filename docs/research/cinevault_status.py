"""CineVault's own status for each row of the feature master list.

Edit STATUS here, then run `python3 docs/research/cinevault_status.py` to
write it into feature-master-list.md, .csv and .html.

Each entry: (status, what CineVault has, what's left to call it done).
Status: D done · T built, not yet tested on the server · P partial ·
N not started · X not planned.
"""

import csv
import io
import json
import re
from pathlib import Path

UPDATED = "29 Nov 2026"

LABEL = {"D": "Done", "T": "Untested", "P": "Partial", "N": "Not started", "X": "Not planned"}

STATUS = {
    # Library & media types
    "LIB-01": ("D", "Movies and TV with seasons and episodes, matched to TMDb.", ""),
    "LIB-02": ("P", "Albums matched to MusicBrainz, covers, album joining, a play queue.", "Artist pages, playlists, shuffle and gapless playback (MUS rows)."),
    "LIB-03": ("N", "", "A photo library type: scan images, EXIF dates, albums by folder, a viewer."),
    "LIB-04": ("N", "", "A home-video library type: files kept as they are, no matching, dates from the files."),
    "LIB-05": ("T", "Matched to MusicBrainz recordings, MTV-style credits for subscribers.", "Test on .60; check the duplicate music-video titles."),
    "LIB-06": ("P", "EPUB, MOBI, AZW3 and FB2 reader, PDFs in the browser, CBZ comics.", "Test comics on the server; CBR, CB7 and CBT need libarchive-tools installed."),
    "LIB-07": ("D", "Audiobooks with chapters, resume and speed; Open Library, Google Books, Audible.", "Series pages (books in order)."),
    "LIB-08": ("N", "", "Podcast feeds: subscribe by RSS, download new episodes."),
    "LIB-09": ("N", "", "Internet radio stations by stream URL."),
    "LIB-10": ("N", "", "Comes with the photo library (LIB-03): convert HEIC for browsers."),
    "LIB-11": ("D", "Editions and versions per movie, from the Edition List; the cache knows cuts.", "Pick the version per device (transcoding-devices spec)."),
    "LIB-12": ("D", "Missing and upcoming episodes listed with each show.", "A switch to hide missing episodes."),
    "LIB-13": ("N", "", "Local extras folders (Trailers, Behind The Scenes, Deleted Scenes) and online trailers."),
    "LIB-14": ("N", "", "Split one-file albums by their CUE sheet."),
    # Metadata & organization
    "MET-01": ("T", "TMDb, TheTVDB, MusicBrainz, Open Library, Google Books, Audible, Comic Vine; the cache's combined record for subscribers.", "Test on .60; Fanart.tv artwork for free servers; settle licences for a paid product."),
    "MET-02": ("P", "IDs read from Kodi .nfo files for matching.", "Read titles, plots, artwork and other fields from .nfo as well."),
    "MET-03": ("P", "The CineVault Cache acts as one combined provider for subscribers.", "A way to add other providers (plugins)."),
    "MET-04": ("N", "", "AniDB or AniList for anime, with absolute episode numbers."),
    "MET-05": ("P", "TMDb's collection name shows above a movie's title.", "Build the collections-and-viewing-orders spec: automatic and manual collections, their pages, viewing orders."),
    "MET-06": ("D", "Edit details, lock fields or titles, choose, upload or link art, Fix Match.", "Tags (none yet)."),
    "MET-07": ("N", "", "Select many titles (the new filters help) and edit or lock them together."),
    "MET-08": ("D", "Art by URL, upload or choice from the sources.", ""),
    "MET-09": ("N", "", "A setting to show original-language titles."),
    "MET-10": ("N", "", "A metadata language per library; ask TMDb in that language."),
    "MET-11": ("T", "TMDb episode groups and TheTVDB orders per show.", "Test on .60."),
    "MET-12": ("P", "A one-season show lists its episodes without a season picker.", "Check it reads as flat everywhere (home rows, Continue)."),
    "MET-13": ("D", "Shows only exist when a scan finds their files.", ""),
    "MET-14": ("N", "", "Ignore files and folders (.cvignore or .plexignore, plus patterns per library)."),
    "MET-15": ("N", "", "Browse a library by its folders."),
    "MET-16": ("P", "Picard's MusicBrainz IDs, original-year tags, disc folders, album joining.", "AcoustID for untagged files; artist and album-artist handling."),
    "MET-17": ("N", "", "Move and rename new downloads into the library (or leave this to Sonarr and Radarr)."),
    "MET-18": ("N", "", "A search box across all libraries."),
    "MET-19": ("N", "", "Search inside a library, alongside the new filters."),
    "MET-20": ("P", "Filter a library by genre, age rating and years (29 Nov).", "Tags, and search by genre across libraries."),
    "MET-21": ("N", "", "Filter by audio language (track languages are read already)."),
    "MET-22": ("D", "Library pages load more as you scroll, with an A–Z bar.", ""),
    # Playback & streaming
    "PLY-01": ("D", "Direct play, or conversion to HLS throttled 3 minutes ahead.", ""),
    "PLY-02": ("P", "NVIDIA (NVENC).", "Intel QSV and VA-API; a transcoding section in Settings."),
    "PLY-03": ("N", "", "AMD through VA-API (Linux) and AMF."),
    "PLY-04": ("N", "", "Tone-map HDR to SDR when converting for SDR screens."),
    "PLY-05": ("P", "AV1 plays directly where the browser supports it.", "Convert AV1 for browsers that can't play it; test."),
    "PLY-06": ("N", "", "Convert to HEVC where the device plays it (transcoding-devices spec)."),
    "PLY-07": ("N", "", "Make smaller copies ahead of time."),
    "PLY-08": ("N", "", "Test each GPU encoder at startup and show the result in Settings → Playback."),
    "PLY-09": ("N", "", "Comes with remote access (REM-01)."),
    "PLY-10": ("N", "", "Comes with remote access (REM-01)."),
    "PLY-11": ("N", "", "Comes with cinema mode (PLY-18)."),
    "PLY-12": ("N", "", "Start the next episode's stream before this one ends."),
    "PLY-13": ("D", "Files label Atmos, DTS:X, DTS-HD MA and TrueHD correctly.", ""),
    "PLY-14": ("N", "", "A stats overlay in the player: direct or converted, bitrate, codecs, buffer."),
    "PLY-15": ("P", "Speed control for audiobooks.", "Speed control in the video player."),
    "PLY-16": ("N", "", "Detect intros and credits (audio fingerprints or chapters) and offer Skip."),
    "PLY-17": ("N", "", "Seek-bar preview images (trickplay)."),
    "PLY-18": ("N", "", "Trailers and pre-roll before a movie."),
    "PLY-19": ("N", "", "Ask after several episodes in a row."),
    "PLY-20": ("D", "The next episode plays when one ends.", "A countdown with Cancel."),
    "PLY-21": ("N", "", "Chromecast from the web app."),
    "PLY-22": ("N", "", "A DLNA server."),
    "PLY-23": ("N", "", "Watch together, synced (needs accounts first)."),
    "PLY-24": ("N", "", "ReplayGain or loudness levelling for music."),
    # Subtitles & tracks
    "SUB-01": ("N", "", "Embedded and external (.srt, .ass) subtitles, chosen in the player, burned in when converting. Next on the plan."),
    "SUB-02": ("N", "", "Download subtitles (OpenSubtitles)."),
    "SUB-03": ("N", "", "Sync subtitles to the audio automatically."),
    "SUB-04": ("N", "", "A timing offset in the player."),
    "SUB-05": ("N", "", "Remember subtitle and audio choices per show (needs accounts)."),
    "SUB-06": ("N", "", "Size, colour and background settings."),
    "SUB-07": ("N", "", "Readable track names (\"English · SDH\", \"Commentary\")."),
    "SUB-08": ("N", "", "Mute words using the subtitles."),
    # Music
    "MUS-01": ("N", "", "Instant mix and artist radio from genres and MusicBrainz tags."),
    "MUS-02": ("N", "", "Rule-based playlists."),
    "MUS-03": ("N", "", "Playlists, shareable between users."),
    "MUS-04": ("N", "", "Import M3U playlists."),
    "MUS-05": ("N", "A play queue for albums and audiobooks.", "Gapless playback between tracks."),
    "MUS-06": ("N", "", "Lyrics from .lrc files and tags, shown in sync."),
    "MUS-07": ("N", "", "Sound-alike recommendations (audio analysis)."),
    "MUS-08": ("N", "", "A visualizer in the music player."),
    "MUS-09": ("X", "", "Comes with mobile apps (APP-03)."),
    "MUS-10": ("N", "", "A music-only app or view."),
    # Accounts & security
    "USR-01": ("N", "", "User accounts and sign-in; libraries per user; parental controls by age rating (ratings are stored since 29 Nov). Needed before remote access."),
    "USR-02": ("N", "", "Profiles to switch between, with PINs."),
    "USR-03": ("N", "", "User groups."),
    "USR-04": ("N", "", "OIDC sign-in."),
    "USR-05": ("N", "", "LDAP."),
    "USR-06": ("N", "", "Two-factor sign-in."),
    "USR-07": ("N", "", "Sign in on a TV with a code or QR."),
    "USR-08": ("N", "", "Invite links."),
    "USR-09": ("N", "", "Interface languages (the app is English only)."),
    "USR-10": ("D", "No account needed; the cache is optional and can be turned off.", ""),
    "USR-11": ("D", "No telemetry; the cache never logs who asked for what (spec §9).", ""),
    # Home screen & personal tracking
    "HOM-01": ("P", "Spotlight, Continue across every kind of title, Recently added.", "Load only what the rows need (Home loads every title today); a Next Up row."),
    "HOM-02": ("N", "", "Remove a title from Continue."),
    "HOM-03": ("N", "", "Continue already includes the next episode; decide when Next Up is built."),
    "HOM-04": ("N", "", "Comes with collections and playlists."),
    "HOM-05": ("N", "", "Choose, order and hide Home rows."),
    "HOM-06": ("N", "", "A watchlist (needs accounts)."),
    "HOM-07": ("N", "Where playback stopped is saved.", "A watch history page."),
    "HOM-08": ("N", "", "Your own star ratings."),
    "HOM-09": ("D", "Poster overlays: TMDb rating, IMDb, Rotten Tomatoes and more for subscribers, and age ratings.", ""),
    "HOM-10": ("N", "", "Hide a title just for you."),
    "HOM-11": ("N", "", "Mark as watched or unwatched, and favourites."),
    # Social & discovery
    "SOC-01": ("N", "", "Shareable lists."),
    "SOC-02": ("X", "", "Not planned."),
    "SOC-03": ("N", "", "Predicted enjoyment from your ratings."),
    "SOC-04": ("N", "", "Recommend a title to another user (needs accounts)."),
    "SOC-05": ("X", "", "Not planned."),
    "SOC-06": ("N", "", "Trakt sync (the cache already holds a Trakt key for ratings)."),
    "SOC-07": ("N", "", "Last.fm and ListenBrainz scrobbling."),
    # Remote access & sharing
    "REM-01": ("N", "Works over the LAN.", "Remote access, after accounts (USR-01) and HTTPS."),
    "REM-02": ("N", "", "A relay for servers without port forwarding."),
    "REM-03": ("N", "", "Find the server on the home network."),
    "REM-04": ("N", "", "Share libraries with other users (needs accounts)."),
    "REM-05": ("N", "", "Expiring share links for one file."),
    "REM-06": ("N", "", "Comes with the apps."),
    "REM-07": ("N", "", "Merge libraries from several servers."),
    "REM-08": ("N", "", "Bandwidth limits per user."),
    "REM-09": ("N", "", "IPv6 remote access."),
    # Offline & downloads
    "OFF-01": ("P", "The original file can be downloaded in the browser.", "Downloads in the apps."),
    "OFF-02": ("N", "", "Keep downloads up to date."),
    "OFF-03": ("N", "", "Download smaller converted copies."),
    "OFF-04": ("N", "", "Download a whole season or album."),
    "OFF-05": ("N", "", "Downloads in desktop apps."),
    # Live TV & DVR
    **{f"LTV-0{i}": ("N", "", "Live TV and DVR aren't on the plan yet.") for i in range(1, 10)},
    # Apps & devices
    "APP-01": ("D", "The web app, with players for video, music, audiobooks, books and comics.", ""),
    "APP-02": ("N", "", "Desktop apps."),
    "APP-03": ("N", "", "iOS and Android apps."),
    "APP-04": ("N", "", "Android TV and Fire TV."),
    "APP-05": ("N", "", "Apple TV."),
    "APP-06": ("N", "", "Roku."),
    "APP-07": ("N", "", "Samsung and LG TVs."),
    "APP-08": ("N", "", "Hisense VIDAA."),
    "APP-09": ("N", "", "Xbox and PlayStation."),
    "APP-10": ("N", "", "CarPlay and Android Auto."),
    "APP-11": ("X", "", "Not planned."),
    "APP-12": ("X", "", "Not planned."),
    "APP-13": ("N", "", "A Kodi add-on."),
    "APP-14": ("N", "", "Comes with photos (LIB-03) and mobile apps."),
    "APP-15": ("N", "", "Voice assistants."),
    "APP-16": ("N", "", "Remote-friendly navigation for a TV app."),
    # Server & admin
    "ADM-01": ("P", "Settings, background jobs with progress and Stop, version and database status.", "Sessions, activity, logs and devices pages; API keys for other apps."),
    "ADM-02": ("N", "", "Stop another user's stream (needs accounts)."),
    "ADM-03": ("N", "", "Send messages to screens."),
    "ADM-04": ("N", "", "Limit streams per user."),
    "ADM-05": ("N", "", "Default settings for new users."),
    "ADM-06": ("N", "", "Let non-admins refresh metadata (needs accounts)."),
    "ADM-07": ("P", "Not-found titles retried hourly per library; the cache update check runs on a schedule.", "A Scheduled tasks page: see, run and time each task."),
    "ADM-08": ("N", "", "Backup and restore of the database and settings."),
    "ADM-09": ("X", "PostgreSQL only (decision 0001).", "Not planned."),
    "ADM-10": ("N", "", "Usage statistics."),
    "ADM-11": ("N", "", "Custom branding."),
    "ADM-12": ("P", "Settings → General shows database status; a first-run setup page.", "Check library folders and free space; a startup status screen."),
    "ADM-13": ("X", "", "Not planned: CineVault runs on a server."),
    "ADM-14": ("N", "", "A plugin system."),
    # Integrations
    "INT-01": ("N", "", "Webhooks for play, scan and new titles."),
    "INT-02": ("N", "", "Email and push notifications."),
    "INT-03": ("N", "", "Smart home triggers (from webhooks)."),
    "INT-04": ("P", "A JSON API, listed in the README.", "API keys and an OpenAPI description."),
}

HERE = Path(__file__).parent


def summary():
    counts = {k: 0 for k in LABEL}
    for s, _, _ in STATUS.values():
        counts[s] += 1
    return counts


def cell(text):
    return text.replace("|", "\\|")


def update_md():
    p = HERE / "feature-master-list.md"
    s = p.read_text()
    out = []
    for line in s.splitlines():
        if line.startswith("| ID |"):
            line = line.rstrip() + (" CineVault | What CineVault has | To finish |" if "CineVault" not in line else "")
        elif line.startswith("|---") and "CineVault" not in "".join(out[-1:]):
            pass
        m = re.match(r"\| ([A-Z]{3}-\d\d) \|", line)
        if line.startswith("|---") and out and out[-1].startswith("| ID |") and line.count("|") < out[-1].count("|"):
            line = line.rstrip() + "---|---|---|"
        if m and m.group(1) in STATUS:
            cells = [c.strip() for c in re.split(r"(?<!\\)\|", line.strip()[1:-1])][:7]  # ID..Notes
            st, has, todo = STATUS[m.group(1)]
            cells += [f"**{LABEL[st]}**", cell(has) or "—", cell(todo) or "—"]
            line = "| " + " | ".join(cells) + " |"
        out.append(line)
    s = "\n".join(out) + "\n"
    c = summary()
    block = (
        f"**CineVault ({UPDATED}):** {c['D']} done · {c['T']} built, not yet tested on the server · {c['P']} partial · "
        f"{c['N']} not started · {c['X']} not planned. The last three columns track CineVault: what it has and what's left. "
        "To change them, edit `cinevault_status.py` and run `python3 docs/research/cinevault_status.py`, which updates this file, the CSV and the HTML.\n\n"
        "**CineVault status key:** Done · Untested (built, not yet tried on the server) · Partial · Not started · Not planned."
    )
    s = re.sub(r"\*\*CineVault \(.*?\n\n\*\*CineVault status key:\*\*[^\n]*", block, s, flags=re.S)
    if "**CineVault status key:**" not in s:
        s = s.replace("\n**Status key:**", "\n" + block + "\n\n**Status key:**", 1)
    p.write_text(s)


def update_csv():
    p = HERE / "feature-master-list.csv"
    rows = list(csv.reader(io.StringIO(p.read_text())))
    head = rows[0]
    keep = head.index("CineVault") if "CineVault" in head else len(head)
    out = [head[:keep] + ["CineVault", "CineVault has", "To finish"]]
    for r in rows[1:]:
        st, has, todo = STATUS[r[0]]
        out.append(r[:keep] + [LABEL[st], has, todo])
    buf = io.StringIO()
    csv.writer(buf, lineterminator="\n").writerows(out)
    p.write_text(buf.getvalue())


def update_html():
    p = HERE / "feature-master-list.html"
    s = p.read_text()
    data = "const CV=" + json.dumps({k: list(v) for k, v in STATUS.items()}, ensure_ascii=False) + ";"
    labels = "const CVL=" + json.dumps(LABEL) + ";"
    if "const CV=" in s:
        s = re.sub(r"const CV=.*?;\nconst CVL=.*?;", lambda _: data + "\n" + labels, s, flags=re.S)
    else:
        s = s.replace("const HAS=", data + "\n" + labels + "\nconst HAS=", 1)
        s = s.replace("<th>Top vote count</th></tr>", "<th>Top vote count</th><th>CineVault</th></tr>", 1)
        s = s.replace(
            """<td class="dem">${r.v!=null?`<b>${r.v.toLocaleString()}</b><span>${esc(r.b)}</span>`:'<span>—</span>'}</td></tr>`}""",
            """<td class="dem">${r.v!=null?`<b>${r.v.toLocaleString()}</b><span>${esc(r.b)}</span>`:'<span>—</span>'}</td>${cvHTML(r)}</tr>`}
function cvHTML(r){const c=CV[r.id];if(!c)return'<td class="cv">—</td>';const[st,has,todo]=c;return`<td class="cv"><span class="pill cv-${st}">${CVL[st]}</span>${has?`<span class="note">${esc(has)}</span>`:""}${todo?`<span class="note"><b>To finish:</b> ${esc(todo)}</span>`:""}</td>`}""",
            1,
        )
        s = s.replace('colspan="6"', 'colspan="7"')
        s = s.replace(
            "</style>",
            ".cv{min-width:16em;max-width:24em}.cv .note{display:block;margin-top:.3em}"
            ".cv-D{background:#1f6f43;color:#fff}.cv-T{background:#2b5c8a;color:#fff}.cv-P{background:#8a6a1f;color:#fff}"
            ".cv-N{background:#555;color:#fff}.cv-X{background:transparent;border:1px solid #888}\n</style>",
            1,
        )
    p.write_text(s)


if __name__ == "__main__":
    ids = set(re.findall(r"^\| ([A-Z]{3}-\d\d) \|", (HERE / "feature-master-list.md").read_text(), flags=re.M))
    missing, extra = ids - STATUS.keys(), STATUS.keys() - ids
    assert not missing and not extra, (sorted(missing), sorted(extra))
    update_md()
    update_csv()
    update_html()
    print(summary())
