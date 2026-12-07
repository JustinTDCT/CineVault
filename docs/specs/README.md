# Feature specs

| Spec | Status | Summary |
|---|---|---|
| [Editions & Versions](editions-and-versions.md) | Draft 4, decisions complete, built | One item per movie or album, with multiple cuts (editions) and qualities (versions) merged together and chosen at play time. |
| [Collections & Viewing Orders](collections-and-viewing-orders.md) | Draft 2, decisions complete, phase 1 built | Server-wide collections that mix movies and TV, with multiple custom orders and placeholders for titles not owned. |
| [CineVault Cache (subscription)](cinevault-cache-subscription.md) | Draft 2, 4 open questions, client built and running | Free core plus a paid metadata cache that researches editions and what each one changes. |
| [Accounts, households and sharing](accounts-and-sharing.md) | Draft 3, decisions complete, phases 1–4 built | Owner, household, children and hidden guest accounts; linking to a friend's server, where the owner's limits and the friend's household limits both apply, search spans both, and video streams straight from the owner's server. |
| [Subtitle downloads](subtitle-downloads.md) | Draft 1, decisions complete, built (not yet tried with OpenSubtitles) | Bazarr-style subtitle search and download for subscribers, through the CineVault Cache: automatic for missing languages, Find subtitles… by hand, per-library languages, sync to the audio. |
| [Watched marks and the watchlist](watched-and-watchlist.md) | Draft 1, decisions complete, built and tried on .60 | The title menu's per-person actions: watched and unwatched (by hand, and at 95%), the watchlist, Remove from Continue, play history, and speed in the video player. |
| [Duplicates](duplicates.md) | Draft 1, decisions complete, built, on .60 (not tried yet) | The Duplicates page: copies, trimmed copies and different cuts found from pHashes, per library or all; Ignore, Merge or Delete each group, with a failed delete merged and kept listed to delete by hand. |
| [Channels](channels.md) | Draft 1, decisions complete, phase 1 built and tried on .60 | Subscribers' channels: rules over any libraries played back to back, live (one schedule for everyone) or on demand, with numbers and a Guide; personal, shared and server-wide; other apps (M3U, XMLTV) planned. |
| [Remote access and HTTPS](remote-access.md) | Draft 1, decisions complete, phase 1 built | HTTPS from outside (Let's Encrypt, upload, reverse proxy or self-signed) on your own domain or IP, no relay; failed sign-ins slowed, Settings only from home, home subnets, signed-in devices. |
| [Transcoding devices](transcoding-devices.md) | Draft 1, partly built | Choosing the GPU, integrated graphics or CPU for conversion; how playback decides between direct play and HLS. |
