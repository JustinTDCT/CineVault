import type { ScoredSubtitle, SubtitleSettings, SubtitleSettingsView } from "./subtitleDownloads";
import type { SubtitleTrack } from "./subtitles";
import type { ProfileLock } from "./profileLock";
import type { Layout } from "./overlays";
import { viewParams, type BrowseView } from "./browse";
// Types mirror the Go JSON in internal/catalog and internal/server.

export type MediaType = "movie" | "tv" | "music" | "musicvideo" | "audiobook" | "book" | "comic" | "picture";

/** A kind of library: its media type, or for films personal videos, adult
 *  clips or adult movies. Adult kinds are always 18+; personal videos and
 *  adult clips aren't looked up online. */
export type LibraryKind = MediaType | "personal" | "adult_clip" | "adult_movie";

export interface Library {
  id: number;
  name: string;
  /** Pictures libraries: where camera uploads will go (scaffold). */
  upload_folder?: string;
  /** Personal videos and adult clips (Home videos spec): folders as
   *  events, and recorded-on dates. Both on by default. */
  video_events?: boolean;
  video_dates?: boolean;
  /** Books and audiobooks: a Series tab (on by default). */
  book_series?: boolean;
  /** How far back Recommended's "Recently released" reaches, in days; unset is 30. */
  released_days?: number;
  media_type: MediaType;
  /** The kind of library; older servers leave it out (then it's media_type). */
  kind?: LibraryKind;
  paths: string[];
  created_at: string;
  /** What the files say wins over lookups, which then only fill gaps. */
  prefer_local_metadata: boolean;
  /** What its posters show; null for the default layout of its kind. */
  poster_overlays?: Layout | null;
  /** How often titles not found are looked up again, in days; 0 never. */
  retry_not_found_days?: number;
  /** What its titles with no rating count as (0 all ages, 13 for 13+);
   *  null: hidden from accounts with an age limit. */
  unrated_min_age?: number | null;
  /** Analysis tasks it turns on or off itself; the rest follow the server. */
  analysis?: Record<string, boolean>;
  /** When its last whole scan ended. */
  scanned_at?: string;
  /** Its titles show in Home's Spotlight and Recently added. */
  on_home?: boolean;
  /** Languages subtitles are downloaded in; null: the server's. */
  subtitle_languages?: string[] | null;
}

/** A collection's counts for the person asking. */
export interface CollectionCounts {
  movies: number;
  shows: number;
  owned: number;
  missing: number;
}

/** A collection in the list (GET /api/collections). */
export interface CollectionCard {
  id: number;
  name: string;
  description?: string;
  tmdb_collection_id?: number;
  display: "both" | "card" | "members";
  poster_url?: string;
  counts: CollectionCounts;
}

export interface CollectionOrderItem {
  entry_id?: number;
  section?: string;
}

export interface CollectionOrder {
  id: number;
  name: string;
  items: CollectionOrderItem[];
}

export interface Collection {
  id: number;
  name: string;
  description: string;
  tmdb_collection_id?: number;
  display: "both" | "card" | "members";
  default_order: string;
  poster_url?: string;
  backdrop_url?: string;
  orders: CollectionOrder[];
}

/** One thing in a collection: owned (a title) or "Not in library". */
export interface CollectionEntry {
  id: number;
  kind: "movie" | "tv";
  tmdb_id?: number;
  title_id?: number;
  name: string;
  year?: number;
  release_date?: string;
  poster_url?: string;
  overview?: string;
}

export interface CollectionItem {
  section?: string;
  entry?: CollectionEntry;
  /** The title that owns the entry; missing: not in any library. */
  title?: Title;
}

/** GET /api/collections/{id}. */
export interface CollectionPage {
  collection: Collection;
  orders: { id: string; name: string }[];
  order: string;
  items: CollectionItem[];
  counts: CollectionCounts;
  can_edit: boolean;
}

/** A library's space as of its last scan (GET /api/libraries/usage). */
export interface LibrarySpace {
  library_id: number;
  titles: number;
  files: number;
  bytes: number;
  /** Bytes of files another library has too, by another path. */
  shared_bytes: number;
  scanned_at?: string;
}

export interface SpaceUsed {
  libraries: LibrarySpace[];
  /** Every library, each file once. */
  files: number;
  bytes: number;
}

/** One task on Settings → Analysis. */
export interface AnalysisTask {
  id: string;
  /** The kinds of library it applies to. */
  media_types: LibraryKind[];
  default: boolean;
  /** False for tasks shown but not done yet. */
  built: boolean;
  /** Collects data in the background that other tasks use (pHash, frames). */
  gather?: boolean;
  /** The gather task a feature uses; while that's off, the feature runs only when started. */
  needs?: string;
  /** Sub-choices such as Deep scan, each with the server's setting. */
  options?: { id: string; default: boolean; on: boolean }[];
  /** The server's setting. */
  on: boolean;
}

export interface FingerprintStatus {
  enabled: boolean;
  /** Why nothing is being fingerprinted, when it isn't. */
  waiting?: string;
  files?: Record<string, number>;
  worker?: { last_run?: string; last_error?: string; done: number };
}

export interface PHashStatus {
  /** files, hashed, deep, failed, waiting */
  files?: Record<string, number>;
  worker?: { last_run?: string; last_error?: string; done: number; current?: string; deep?: boolean; waiting?: string };
}

export interface AnalysisSettings {
  tasks: AnalysisTask[];
  fingerprints?: FingerprintStatus;
  phash?: PHashStatus;
}

/** One way to number a show's episodes. */
export interface EpisodeOrder {
  id: string;
  name: string;
  source: string;
  note?: string;
}

/** What to keep when a library is deleted, for a rebuild over the same files. */
export interface Keep {
  details: boolean;
  art: boolean;
  progress: boolean;
  overlays: boolean;
}

/** What deleting a library did. */
export interface Deleted {
  titles: number;
  /** Titles with something waiting for their files. */
  kept: number;
  kept_overlays: boolean;
}

/** Folders inside a folder on the server, for the folder picker. */
export interface FolderList {
  path: string;
  /** "" at the root. */
  parent: string;
  folders: string[];
  more?: boolean;
  /** Shortcuts: /mnt, /media and others that exist. */
  places: string[];
}

/** Where details come from, server-wide (Settings → General). */
export interface MetadataSources {
  /** Look audiobooks up on Audible by the ASIN their files carry. Off by default. */
  audible: boolean;
}

/** What deleted libraries left waiting. */
export interface Kept {
  titles: number;
  overlays: { library_name: string; media_type: MediaType }[];
}

export interface Version {
  id: number;
  path: string;
  size_bytes: number;
  label?: string;
  container?: string;
  video_codec?: string;
  width?: number;
  height?: number;
  hdr?: string;
  audio_codec?: string;
  audio_channels?: number;
  duration_seconds?: number;
  bitrate?: number;
  edition_locked: boolean;
  missing: boolean;
  /** Last episode in a multi-episode file (S01E01-E02). */
  last_episode?: number;
  /** Chapter marks (audiobooks). */
  chapters?: Chapter[];
  /** Comics: number of pages. */
  page_count?: number;
  /** Marked explicit (true) or clean (false); absent when it says neither. */
  explicit?: boolean;
  /** The age rating inside the file (a comic's ComicInfo.xml). */
  file_age?: number;
}

export interface Chapter {
  start: number; // seconds
  end: number;
  name: string;
}

/** Where playback of a title stopped; version_id is 0 when it hasn't been played. */
export interface Progress {
  version_id: number;
  position_seconds: number;
  /** Books: the exact spot (an EPUB CFI). */
  locator?: string;
  updated_at: string;
}

export interface Edition {
  id: number;
  edition_type_id: string;
  display_name: string;
  short_label: string;
  runtime_seconds?: number;
  /** Set for editions the CineVault Cache told us about. With no versions it's one the library doesn't have. */
  from_cache?: boolean;
  cache?: EditionCache;
  versions: Version[];
}

/** What the CineVault Cache says about an edition. */
export interface EditionCache {
  /** "withdrawn" shows as No longer verified. */
  status: "published" | "withdrawn";
  display_name?: string;
  runtime_min?: number;
  runtime_sources?: string[];
  difference_short?: string;
  difference_full?: { change: "added" | "removed" | "changed" | "extended" | "shortened"; text: string; sources: string[] }[];
  confidence?: "high" | "medium" | "low";
  /** How well each fact is backed (cache decision 24). Absent on older records. */
  facts?: Partial<Record<"exists" | "runtime" | "differences", CacheFact>>;
}

/** One fact's backing: settled by an authoritative source, confirmed by two or more, or one source. */
export interface CacheFact {
  status: "authoritative" | "confirmed" | "single";
  sources?: string[];
}

export interface CacheSource {
  id: string;
  name: string;
  url: string;
}

export type CacheState = "none" | "pending" | "cached" | "not_found" | "error";

export interface CacheSettings {
  /** The master switch: off, the server never contacts the cache. */
  enabled: boolean;
  check_interval: "1h" | "6h" | "24h" | "168h" | "manual";
  share: boolean;
}

/** GET /api/health: what this server is running and can do. */
export interface Health {
  status: "ok" | "degraded";
  version: string;
  commit?: string;
  database: { reachable: boolean; schema_version: number; error?: string };
  metadata: { tmdb_configured: boolean; comicvine_configured: boolean };
  playback: { ready: boolean; encoder?: string; device?: string; note?: string };
  transcode: {
    ffmpeg: { found: boolean; path: string; version?: string; hwaccels: string[]; encoders: { name: string; codec: string; kind: string; device_name?: string; usable: boolean; error?: string }[]; error?: string };
    gpus: { index: number; name: string; driver: string; memory_mib: number }[] | null;
  };
}

export interface CacheStatus {
  /** The cache is on and a subscriber token is set. */
  configured: boolean;
  url: string;
  /** Where the token comes from; its last characters. The token itself is never sent. */
  token_source?: "environment" | "saved";
  token_hint?: string;
  subscription?: { status: "active" | "lapsed" | "cancelled"; server_label?: string; expires_at?: string };
  /** Why the subscription couldn't be checked. */
  problem?: string;
  settings: CacheSettings;
  last_check?: string;
  last_error?: string;
  last_share?: string;
  last_share_error?: string;
  checking: boolean;
  counts: Partial<Record<CacheState, number>>;
}

export type ReportField = "exists" | "runtime" | "difference_short" | "difference_full" | "content_rating" | "other";

/** A rating site's score, from the CineVault Cache (cache decision 16). */
export interface Score {
  source: string;
  value: number;
  max: number;
  votes?: number;
  via?: string;
}

/** Artwork from the cache: logos, disc art, backgrounds… */
export interface ArtImage {
  kind: string;
  url: string;
  lang?: string;
  likes?: number;
  season?: number;
  source: string;
}

/** What a subscriber's cache record adds to a title (decision 0004). */
export interface CacheExtra {
  ratings?: { updated_at: string; scores: Score[] };
  artwork?: { images: ArtImage[] };
  awards?: string;
  network?: string;
  status?: string;
  writers?: string[];
  creators?: string[];
  studios?: string[];
  countries?: string[];
  languages?: string[];
  content_ratings?: { country: string; rating: string }[];
  label?: string;
  pages?: number;
  isbns?: string[];
  external_ids?: Record<string, string>;
}

/** A metadata source's key in Settings → Metadata; never the key itself. */
export interface MetadataKey {
  id: string;
  name: string;
  what: string;
  env: string;
  get_url: string;
  from: "yours" | "env" | "builtin" | "";
  hint: string;
  has_builtin: boolean;
}

export interface Title {
  /** The age rating for the server's rating region: "R", "TV-MA", "15",
   *  "13+", "All ages", "Explicit". */
  content_rating?: string;
  /** Where it came from: "hand", "tmdb", "cache", "files", "googlebooks",
   *  "openlibrary" or "library". */
  content_rating_from?: string;
  cache_extra?: CacheExtra;
  id: number;
  library_id: number;
  media_type: MediaType;
  /** Its library's kind (when not just its media type). */
  library_kind?: LibraryKind;
  /** Personal videos and adult clips: when and where recorded, and the
   *  folder (event) it's in. */
  home_video?: HomeVideo;
  name: string;
  sort_name: string;
  year?: number;
  tmdb_id?: number;
  original_title?: string;
  overview?: string;
  tagline?: string;
  release_date?: string;
  runtime_minutes?: number;
  poster_url?: string;
  backdrop_url?: string;
  imdb_id?: string;
  genres: string[];
  rating?: number;
  collection_name?: string;
  /** "review": a close match waits for a person to confirm it in Fix Match. */
  match_status: "unmatched" | "matched" | "not_found" | "error" | "review";
  match_error?: string;
  /** Music videos and albums: who performs it. */
  artist?: string;
  /** Albums: a track file whose cover art stands for the album, and how many tracks have files. */
  cover_version_id?: number;
  track_count?: number;
  /** Audiobooks: series, number in it, narrator. */
  series?: string;
  series_index?: number;
  narrator?: string;
  /** TV shows: seasons and episodes that have files. */
  season_count?: number;
  episode_count?: number;
  /** Movies and shows: the CineVault Cache's state for this title. */
  cache_state?: CacheState;
  /** The cache withdrew its record: No longer verified. */
  cache_withdrawn?: boolean;
  cache_sources?: CacheSource[];
  /** Movies and shows: the top of the bill from TMDb, and the directors (a show's creators). */
  cast?: CastMember[];
  directors?: string[];
  /** When the newest file arrived. */
  added_at: string;
  /** Where playback or reading stopped; absent when never started. */
  progress?: TitleProgress;
  /** The person's own marks: watched (a show: every episode with a file),
   *  how many of a show's episodes are, and on their watchlist. */
  watched?: boolean;
  watched_episodes?: number;
  on_watchlist?: boolean;
  /** Music videos: the MusicBrainz match, its album and year, and the cache's
   *  credits (sent only to subscribed servers) for the MTV-style overlay. */
  mbid?: string;
  album?: string;
  album_year?: number;
  credits?: TitleCredits;
  /** Albums: MusicBrainz release group; books, audiobooks: Open Library work; comics: Comic Vine volume. */
  mb_release_group_id?: string;
  ol_work_id?: string;
  comicvine_id?: number;
  /** Books and audiobooks: IDs the files carry, a Google Books volume, and where the match came from. */
  asin?: string;
  isbn?: string;
  google_books_id?: string;
  match_source?: string;
  /** A show's episode order when not TMDb's aired one ("tmdb-group:…", "tvdb:dvd"). */
  episode_order?: string;
  publisher?: string;
  /** No lookup or cache record changes a locked title. */
  locked?: boolean;
  /** Fields edited by hand, kept as they are. */
  locked_fields?: string[];
  /** A person chose this poster or background (Edit). */
  poster_custom?: boolean;
  backdrop_custom?: boolean;
  editions: Edition[];
}

/** A change to a title's details; every field sent is locked. */
export interface TitleEdit {
  name?: string;
  year?: number;
  artist?: string;
  overview?: string;
  genres?: string[];
  series?: string;
  series_index?: number;
  narrator?: string;
  publisher?: string;
  /** "" sorts by the name again. */
  sort_name?: string;
  original_title?: string;
  tagline?: string;
  directors?: string[];
  /** The age rating for the server's rating region; "" takes it away. */
  content_rating?: string;
}

export interface TitleLocks {
  locked: boolean;
  fields: string[];
}

/** A music video's on-screen credits from the CineVault Cache. */
export interface TitleCredits {
  song: string;
  artist: string;
  album?: string;
  year?: number;
  label?: string;
  director?: string;
  confidence?: string;
}

/** Music (Music spec): a song ready to play. */
export interface Song {
  track_id: number;
  version_id: number;
  title_id: number;
  library_id: number;
  name: string;
  artist: string;
  album_artist: string;
  album: string;
  year?: number;
  disc: number;
  number: number;
  seconds: number;
  poster_url?: string;
  plays?: number;
  added_at: string;
}
export interface SongsPage {
  songs: Song[];
  total: number;
}
export type SongSort = "name" | "artist" | "album" | "year" | "added" | "length" | "plays" | "random" | "track";
export interface ArtistSection {
  id: "albums" | "eps" | "live" | "compilations" | "other";
  label: string;
  albums: Title[];
}
export interface ArtistPageData {
  name: string;
  artist_id: number;
  photo_url?: string;
  photo_from?: string;
  bio?: string;
  bio_url?: string;
  sections: ArtistSection[];
  appears_on: Title[];
  most_played: Song[];
  songs: number;
  looking_up: boolean;
}
export type PlaylistScope = "personal" | "shared" | "server";
export interface Playlist {
  id: number;
  name: string;
  description: string;
  owner_id?: number;
  owner_name?: string;
  scope: PlaylistScope;
  share_with: "everyone" | "picked";
  picks: number[];
  songs: number;
  seconds: number;
  covers?: string[];
  updated_at: string;
  mine: boolean;
  editable: boolean;
  added?: boolean;
  hidden?: boolean;
}
export interface PlaylistsPage {
  playlists: Playlist[];
  offered: Playlist[];
  hidden: Playlist[];
}
export interface PlaylistItem {
  id: number;
  track_id: number;
  song?: Song;
}
export interface PlaylistView {
  playlist: Playlist;
  items: PlaylistItem[];
  unavailable: number;
}
export interface PlaylistInput {
  name: string;
  description?: string;
  scope?: PlaylistScope;
  share_with?: "everyone" | "picked";
  picks?: number[];
  track_ids?: number[];
}
export interface ImportResult extends PlaylistView {
  matched: number;
  missed: string[];
}

/** Settings → Remote access (Remote access spec). */
export type RemoteMode = "off" | "letsencrypt" | "upload" | "proxy" | "selfsigned";
export interface RemoteSettings {
  mode: RemoteMode;
  address: string;
  port?: number;
  https_port: number;
  acme_port: number;
  email?: string;
  staging?: boolean;
  home_networks: string[];
  trusted_proxies: string[];
  admin_home_only: boolean;
  verify?: "http" | "dns" | "";
  dns: { provider?: "" | "desec" | "duckdns"; name?: string; keep_pointed?: boolean };
  manual_ports?: boolean;
  advanced?: boolean;
}
export interface RemoteView {
  settings: RemoteSettings;
  url?: string;
  certificate: { source: string; names?: string[]; issuer?: string; not_after?: string; error?: string; tried_at?: string; working?: boolean };
  listening: { https?: string; acme?: string; https_error?: string; acme_error?: string };
  always_home: string[];
  local_addresses: string[];
  your_address: string;
  you_are_home: boolean;
  dns: { token_set: boolean; ip?: string; pointed_at?: string; error?: string };
  router: { on: boolean; method?: string; external_ip?: string; ports?: { outside: number; inside: number }[]; error?: string; checked_at?: string; working?: boolean };
  shared?: "" | "cgnat" | "double";
  handoff?: { from: string; to: string; ok: boolean; problem?: string };
}
/** A signed-in device. */
export interface Device {
  id: number;
  user_id: number;
  user_name?: string;
  created_at: string;
  last_seen_at: string;
  last_ip?: string;
  last_home: boolean;
  user_agent?: string;
  this?: boolean;
}

/** A channel's rules (Channels spec §2). */
export interface ChannelGroup {
  libraries: number[];
  genres?: string[];
  year_from?: number;
  year_to?: number;
  min_minutes?: number;
  max_minutes?: number;
}
export type ChannelOrder = "shuffle" | "release" | "episodes" | "rotate";
export interface ChannelRules {
  groups: ChannelGroup[];
  rated_up_to?: string;
  include_unrated?: boolean;
  order: ChannelOrder;
}
export type ChannelScope = "personal" | "shared" | "server";

export interface Channel {
  id: number;
  number: number;
  name: string;
  owner_id?: number;
  owner_name?: string;
  scope: ChannelScope;
  share_with: "everyone" | "picked";
  picks: number[];
  rules: ChannelRules;
  record_history: boolean;
  rating?: string;
  item_count: number;
  total_seconds: number;
  mine: boolean;
  added?: boolean;
  hidden?: boolean;
  editable: boolean;
  /** Pinned to the person's side menu. */
  pinned?: boolean;
}

export interface ChannelsList {
  subscribed: boolean;
  channels: Channel[];
  offered: Channel[];
  hidden: Channel[];
  /** The server's region's ratings, mildest first (for "Rated up to"). */
  scale?: { rating: string; age: number }[];
}

/** One slot of a channel's schedule. */
export interface ChannelEntry {
  channel_id: number;
  start: string;
  seconds: number;
  version_id: number;
  title_id: number;
  library_id: number;
  media_type: MediaType;
  title: string;
  year?: number;
  season?: number;
  episode?: number;
  episode_name?: string;
  song?: string;
  artist?: string;
  album?: string;
  explicit?: boolean;
}

export interface NowPlaying {
  channel: Channel;
  now?: ChannelEntry;
  offset_seconds: number;
  next: ChannelEntry[];
  empty?: string;
}

export interface ChannelSave {
  name: string;
  number?: number;
  scope: ChannelScope;
  share_with: "everyone" | "picked";
  picks: number[];
  rules: ChannelRules;
  record_history: boolean;
}

/** A file of a duplicate group (the Duplicates page). */
export interface DupFile {
  version_id: number;
  title_id: number;
  title_name: string;
  year?: number;
  media_type: MediaType;
  library_id: number;
  library_name: string;
  edition?: string;
  season?: number;
  episode?: number;
  path: string;
  size_bytes: number;
  width?: number;
  height?: number;
  hdr?: string;
  video_codec?: string;
  bitrate?: number;
  duration_seconds?: number;
  missing?: boolean;
  /** No longer in the library: deleted, or gone in a scan. */
  gone?: boolean;
}

export type DupKind = "same" | "trimmed" | "cut" | "picture";

export interface DupDecision {
  action: "ignore" | "merge" | "delete";
  state: "done" | "delete_failed";
  keep_version_id?: number;
  failures?: { version_id: number; path: string; error: string }[];
  note?: string;
  decided_at: string;
}

export interface DupGroup {
  key: string;
  kind: DupKind;
  /** How much of the shorter file the longer holds (Deep scans), 0 to 1. */
  shared?: number;
  files: DupFile[];
  keep_version_id: number;
  can_merge: boolean;
  merge_note?: string;
  can_delete: boolean;
  decision?: DupDecision;
  version_ids: number[];
}

export interface DupRun {
  id: number;
  library_ids: number[];
  started_at: string;
  finished_at?: string;
  error?: string;
  files: number;
  deep_files: number;
  unhashed: number;
}

export interface DuplicatesPage {
  run?: DupRun;
  running: boolean;
  groups: DupGroup[];
}

/** One sitting in the play history. */
export interface Play {
  id: number;
  /** Absent when the title has since been deleted. */
  title_id?: number;
  library_id?: number;
  title_name: string;
  media_type?: MediaType | "";
  edition?: string;
  season_number?: number;
  episode_number?: number;
  episode_name?: string;
  user_id?: number;
  viewer_name: string;
  source: "household" | "guest" | "link";
  started_at: string;
  last_at: string;
  seconds: number;
}

/** A page of plays; next is where the following page starts. */
export interface PlaysPage {
  plays: Play[];
  everyone: boolean;
  next?: string;
}

export interface CastMember {
  name: string;
  character?: string;
  profile_url?: string;
}

/** Saved progress with what's needed to show how far along it is. */
export interface TitleProgress extends Progress {
  /** Videos and audio: the file's length. */
  duration_seconds?: number;
  /** Comics: the issue's page count (position_seconds is the page, from 0). */
  page_count?: number;
  /** Shows: the episode the file belongs to. */
  season_number?: number;
  episode_number?: number;
  episode_name?: string;
  /** Removed from Continue; playing it again brings it back. */
  off_continue?: boolean;
}

export interface Episode {
  id: number;
  season: number;
  number: number;
  name?: string;
  overview?: string;
  air_date?: string;
  runtime_minutes?: number;
  still_url?: string;
  rating?: number;
  /** Set when this episode is inside another episode's file: that episode's number. */
  part_of?: number;
  /** The person marked it, or played it to the end. */
  watched?: boolean;
  /** Empty when the library has no file for this episode. */
  versions: Version[];
}

export interface Track {
  id: number;
  disc: number;
  number: number; // 0 when unknown
  name: string;
  /** Set when it differs from the album artist. */
  artist?: string;
  /** Comic issues: when it came out ("1988-03-01"), how exact, and from
   *  where (file: its ComicInfo.xml; comicvine). */
  release_date?: string;
  release_precision?: "day" | "month" | "year";
  release_from?: "file" | "comicvine";
  versions: Version[];
}

/** One edition of an album (Original, Deluxe...) with its tracks. */
export interface AlbumEdition {
  edition_id: number;
  tracks: Track[];
}

export interface Season {
  number: number; // 0 is Specials
  name?: string;
  overview?: string;
  poster_url?: string;
  air_date?: string;
  episodes: Episode[];
}

export interface ScanResult {
  /** The library scanned (in a scan job's result). */
  library?: Library;
  files_seen: number;
  added: number;
  updated: number;
  unchanged: number;
  missing: number;
  errors: { path: string; error: string }[];
  match: MatchResult | null;
}

/** A scan, match or rematch running in the background (GET /api/jobs). */
export interface Job {
  id: number;
  library_id: number;
  library_name: string;
  media_type: MediaType;
  kind: "scan" | "match" | "rematch";
  state: "queued" | "running" | "done" | "failed" | "stopped";
  /** What it's doing now, e.g. "Matching on MusicBrainz". */
  step: string;
  done: number;
  /** 0 while not known yet. */
  total: number;
  queued_at: string;
  started_at?: string;
  finished_at?: string;
  /** A scan's ScanResult, or a match's MatchResult. */
  result?: ScanResult | MatchResult;
  error?: string;
}

export interface MatchResult {
  matched: number;
  not_found: number;
  errors: number;
  /** Close matches held for a person to confirm. */
  review?: number;
  episodes?: number;
  messages: string[];
  error?: string;
}

export interface ClientCaps {
  containers: string[];
  video: string[];
  audio: string[];
}

export interface PlayResponse {
  mode: "direct" | "hls";
  url: string;
  session_id?: string;
  reasons: string[];
  device?: string;
  encoder?: string;
}

export class ApiError extends Error {
  constructor(
    message: string,
    readonly status: number,
    /** For a 401: "signin_required" or "profile_required". */
    readonly code = "",
  ) {
    super(message);
  }
}

/** Fired on window when the server says this device must sign in again or
 *  choose who's watching; the sign-in gate listens for it. */
export const AUTH_EVENT = "cinevault:auth";

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response;
  try {
    res = await fetch(path, {
      method,
      headers: body !== undefined ? { "Content-Type": "application/json" } : undefined,
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });
  } catch {
    throw new ApiError("Can't reach the CineVault server. Check that it's running.", 0);
  }
  const data = await res.json().catch(() => null);
  if (!res.ok) {
    const msg = data && typeof data.error === "string" ? data.error : `The server answered ${res.status}.`;
    const code = data && typeof data.code === "string" ? data.code : "";
    if (res.status === 401 && code && !path.startsWith("/api/auth/")) {
      window.dispatchEvent(new CustomEvent(AUTH_EVENT, { detail: code }));
    }
    throw new ApiError(msg, res.status, code);
  }
  return data as T;
}

/** An entry of the Edition List (GET /api/edition-types). */
export interface EditionType {
  id: string;
  display_name: string;
  short_label: string;
  media_types: string[];
  sort_order: number;
  is_default: boolean;
  hidden?: boolean;
}

/** A change to where files are filed (editions spec §5); batch_id undoes it. */
export interface MoveResult {
  batch_id?: number;
  /** Where the files are now; after an undo, where they went back to. */
  title_id: number;
  /** The title the files came from was emptied and removed (merged away). */
  removed?: boolean;
}

export interface MergeFile {
  version_id: number;
  edition_type_id: string;
  edition: string;
  label?: string;
  duration_seconds?: number;
}

export interface MergeSide {
  title_id: number;
  name: string;
  year?: number;
  files: MergeFile[];
}

/** Two titles in a library matched to the same film: lose's files would move into keep. */
export interface MergeOffer {
  keep: MergeSide;
  lose: MergeSide;
}

/** A title files can move into, with the editions it has files for. */
export interface MoveTarget {
  title_id: number;
  name: string;
  year?: number;
  editions: string[];
}

/** POST /api/titles/{id}/files/move: into left out keeps the files in the
 *  title, 0 splits them off; version_ids left out moves them all. */
export interface MoveFiles {
  version_ids?: number[];
  into?: number;
  edition?: string;
}

/** One picture in a Pictures library (GET /api/libraries/{id}/pictures). */
export interface Picture {
  title_id: number;
  version_id: number;
  name: string;
  /** Its folder in the library ("" for the top). */
  folder: string;
  format: string;
  width?: number;
  height?: number;
  size_bytes: number;
  /** When it was taken, as the camera's clock showed it (no time zone). */
  taken_at: string;
  /** No date inside the picture: taken_at is the file's date. */
  taken_from_file?: boolean;
  camera?: string;
  orientation?: number;
  latitude?: number;
  longitude?: number;
  /** The nearest town ("Toronto, Ontario, Canada"), from CineVault's own copy of GeoNames. */
  place?: string;
  /** The heading it's under for the sort asked for. */
  group: string;
  /** Phase 2 (Pictures spec): a clip and its length; the pair's other files; a person's turn and edits. */
  video?: boolean;
  duration_seconds?: number;
  files?: { version_id: number; format: string; video?: boolean }[];
  rotate?: number;
  edited?: boolean;
  taken_precision?: "time" | "day" | "month" | "year";
}

export interface PicturePoint {
  title_id: number;
  version_id: number;
  lat: number;
  lon: number;
  name: string;
  taken_at: string;
  video?: boolean;
  rotate?: number;
}
/** GET /api/settings/updates: whether GitHub's main has commits this build hasn't. */
export interface UpdateStatus {
  version: string;
  commit?: string;
  branch: string;
  repo: string;
  checking: boolean;
  checked_at?: string;
  available: boolean;
  behind: number;
  changes?: { sha: string; title: string; when?: string }[];
  unknown?: string;
  dirty?: boolean;
  error?: string;
}

/** A library's Recommended rows (GET /api/libraries/{id}/recommended). */
export interface RecArtist {
  name: string;
  title_id: number;
  plays: number;
  poster_url?: string;
}
/** A home video's details (Home videos spec). */
export interface HomeVideo {
  /** The clock as it showed ("2019-07-04T14:32:00Z", no real zone). */
  recorded_at?: string;
  recorded_precision?: "time" | "day" | "month" | "year";
  /** file (its tags), name (its file name) or hand. */
  recorded_from?: "file" | "name" | "hand";
  place?: string;
  latitude?: number;
  longitude?: number;
  camera?: string;
  folder?: string;
  /** The event (folder) name; none when loose or events are off. */
  event?: string;
}

/** A book or audiobook series (Book series spec). */
export interface BookSeries {
  name: string;
  author?: string;
  count: number;
  highest?: number;
  /** Its first book, for the cover. */
  first?: Title;
}

/** A series' books in order. */
export interface SeriesPageData {
  name: string;
  author?: string;
  books: Title[];
  /** The book to continue with; none when all are finished. */
  next_id?: number;
  /** Whole numbers from 1 to the highest that aren't in the library. */
  missing: number[];
}

export interface AuthorPageData {
  name: string;
  books: Title[];
}

/** A folder of videos shown as an event. */
export interface VideoEvent {
  folder: string;
  name: string;
  parent?: string;
  count: number;
  first?: string;
  last?: string;
  title_id: number;
  poster_url?: string;
}

export interface VideoEditInput {
  title_ids: number[];
  recorded?: string;
  recorded_reset?: boolean;
  place?: Town;
  place_clear?: boolean;
  place_reset?: boolean;
}

export interface RecRowView {
  id: string;
  label: string;
  kind: "titles" | "artists" | "playlists" | "pictures" | "events";
  genre?: string;
  events?: VideoEvent[];
  titles?: Title[];
  artists?: RecArtist[];
  playlists?: Playlist[];
  pictures?: Picture[];
}
export interface RecLayoutRow {
  id: string;
  on: boolean;
  label?: string;
}
export interface RecLayoutView {
  rows: RecLayoutRow[];
  own: boolean;
}

export interface Town {
  city: string;
  region?: string;
  country: string;
  country_code: string;
  lat: number;
  lon: number;
}
export interface PictureEditInput {
  title_ids: number[];
  taken?: string;
  taken_reset?: boolean;
  place?: Town;
  place_clear?: boolean;
  place_reset?: boolean;
  rotate?: number;
}
export interface MapSettings {
  tiles: "off" | "osm" | "custom";
  url?: string;
  attribution?: string;
}

export type PictureSort = "taken" | "type" | "place" | "folder" | "name";

/** A page of a library, from GET /api/libraries/{id}/browse. */
export interface FacetCount {
  value: string;
  count: number;
}

/** What a library's titles can be filtered by, with how many have each. */
export interface Facets {
  genres: FacetCount[];
  ratings: FacetCount[];
  year_min?: number;
  year_max?: number;
}

export interface BrowsePage {
  titles: Title[];
  more: boolean;
  /** On the first page only, sorted by title: titles per letter ("#" first). */
  letters?: { letter: string; count: number }[];
  /** On the first page only: how many titles pass the filters. */
  total: number;
  /** On the first page only: what the library can be filtered by. */
  facets?: Facets;
}

/** An account (never its password or PIN). */
export interface User {
  id: number;
  kind: "owner" | "member" | "child" | "guest";
  name: string;
  email?: string;
  is_admin: boolean;
  has_pin: boolean;
  disabled: boolean;
  created_at: string;
  /** A child's parent. */
  parent_id?: number;
  /** A guest's end (the moment after their last day). */
  expires_at?: string;
  /** A child's "Require PIN to switch users". */
  switch_needs_pin: boolean;
}

/** GET /api/auth/state: what to show first. */
export interface AuthState {
  setup_needed: boolean;
  signed_in: boolean;
  profile?: User;
  /** When the app goes back to "Who's watching?" (Settings → Users). */
  lock?: ProfileLock;
}

/** A profile on "Who's watching?". */
export interface ProfileCard {
  id: number;
  name: string;
  kind: User["kind"];
  has_pin: boolean;
}

/** What an account may see (Settings → Users → Access). */
export interface UserAccess {
  /** By library ID; a library not listed is "view". */
  libraries: Record<string, "none" | "view" | "edit">;
  age_limit: string;
  /** "" uses the server's rating region. */
  rating_region: string;
  allow_unrated: boolean;
}

/** GET/PUT /api/users/{id}/access. */
export interface AccessView extends UserAccess {
  server_region: string;
  /** The region's ratings, mildest first. */
  scale: { rating: string; age: number }[];
  /** False for the owner and admins, who see everything. */
  applies: boolean;
  /** A library's level when not set: "none" for guests. */
  default_level: "none" | "view";
  /** False for children and guests. */
  can_edit: boolean;
}

/** GET /api/me/access: what the current profile may see. */
export interface MyAccess {
  all: boolean;
  libraries: Record<string, "none" | "view" | "edit">;
  age_limit: string;
  rating_region: string;
}

/** Making an account (or the owner, with the setup code). */
export interface AccountForm {
  code?: string;
  name: string;
  email: string;
  password: string;
  pin: string;
  is_admin?: boolean;
  /** "member" (default), "child" or "guest". */
  kind?: "member" | "child" | "guest";
  parent_id?: number;
  /** A guest's last day, YYYY-MM-DD. */
  expires?: string;
}

/** One row of Home, as GET /api/home sends it. */
export interface HomeRow {
  /** "spotlight", "continue", "recent", "libraries" or "library:<id>". */
  id: string;
  titles?: Title[];
  library_id?: number;
  total?: number;
}

/** GET /api/home: the rows that are on, in order, and each library's size. */
export interface HomeData {
  rows: HomeRow[];
  counts: Record<string, { titles: number; multi_edition: number }>;
}

/** GET/PUT /api/settings/home (the server's default) and /api/me/home (your own):
 *  every row, on or off, in order. own: you have your own layout, not the default. */
export interface HomeLayout {
  rows: { id: string; on: boolean; label?: string }[];
  own?: boolean;
}

/** GET/PUT /api/settings/display. */
export interface DisplaySettings {
  rating_region: string;
  /** What music and music videos marked explicit count as: 13 to 21. */
  explicit_age?: number;
}

/** A search result Fix Match can match a title to. */
export interface MatchCandidate {
  id: string;
  title: string;
  subtitle?: string;
  year?: number;
  overview?: string;
  poster_url?: string;
  /** The title's present match. */
  current?: boolean;
}

/** GET /api/titles/{id}/match: a search of the title's source. */
export interface MatchSearch {
  source: string;
  name: string;
  artist: string;
  year: number;
  locked: boolean;
  candidates: MatchCandidate[];
}

/** An image the Edit dialog offers for a poster or background. */
export interface ArtOption {
  url: string;
  thumb_url: string;
  source: string;
  label?: string;
  width?: number;
  height?: number;
}

/** GET /api/titles/{id}/art: what the title shows and what its source has. */
export interface ArtChoices {
  kind: ArtKind;
  current?: string;
  custom: boolean;
  options: ArtOption[];
  error?: string;
}

export type ArtKind = "poster" | "background";

export const api = {
  libraries: () => request<Library[]>("GET", "/api/libraries"),
  createLibrary: (
    name: string,
    kind: LibraryKind,
    paths: string[],
    more: {
      prefer_local_metadata?: boolean;
      retry_not_found_days?: number;
      unrated_min_age?: number | null;
      analysis?: Record<string, boolean>;
      on_home?: boolean;
      subtitle_languages?: string[] | null;
    } = {},
  ) => request<Library>("POST", "/api/libraries", { name, kind, paths, ...more }),
  titles: (libraryId: number) => request<Title[]>("GET", `/api/libraries/${libraryId}/titles`),
  pictures: (libraryId: number, sort: PictureSort, asc: boolean, offset: number, limit: number) =>
    request<{ total: number; items: Picture[] }>(
      "GET",
      `/api/libraries/${libraryId}/pictures?sort=${sort}&order=${asc ? "asc" : "desc"}&offset=${offset}&limit=${limit}`,
    ),
  /** A page of a library from a letter on ("" for the start). */
  browse: (libraryId: number, view: BrowseView, offset: number, limit: number) => {
    const q = viewParams(view);
    q.set("offset", String(offset));
    q.set("limit", String(limit));
    return request<BrowsePage>("GET", `/api/libraries/${libraryId}/browse?${q}`);
  },
  authState: () => request<AuthState>("GET", "/api/auth/state"),
  profileLock: () => request<ProfileLock>("GET", "/api/settings/profile-lock"),
  setProfileLock: (l: Partial<ProfileLock>) => request<ProfileLock>("PUT", "/api/settings/profile-lock", l),
  setupOwner: (f: AccountForm) => request<AuthState>("POST", "/api/auth/setup", f),
  signIn: (email: string, password: string) => request<AuthState>("POST", "/api/auth/login", { email, password }),
  signOut: () => request<null>("POST", "/api/auth/logout"),
  profiles: () => request<ProfileCard[]>("GET", "/api/auth/profiles"),
  chooseProfile: (userId: number, pin: string) => request<AuthState>("POST", "/api/auth/profile", { user_id: userId, pin }),
  /** Leaving a child's profile needs a grown-up's PIN. */
  switchProfile: (pin?: string) => request<null>("POST", "/api/auth/switch", pin ? { pin } : undefined),
  users: () => request<User[]>("GET", "/api/users"),
  createUser: (f: AccountForm) => request<User>("POST", "/api/users", f),
  updateUser: (
    id: number,
    up: { name?: string; email?: string; is_admin?: boolean; disabled?: boolean; expires?: string; switch_needs_pin?: boolean },
  ) =>
    request<User>("PATCH", `/api/users/${id}`, up),
  deleteUser: (id: number) => request<null>("DELETE", `/api/users/${id}`),
  resetPassword: (id: number, password: string) => request<null>("PUT", `/api/users/${id}/password`, { password }),
  resetPIN: (id: number, pin: string) => request<null>("PUT", `/api/users/${id}/pin`, { pin }),
  me: () => request<User>("GET", "/api/me"),
  myAccess: () => request<MyAccess>("GET", "/api/me/access"),
  userAccess: (id: number, region = "") =>
    request<AccessView>("GET", `/api/users/${id}/access${region ? `?region=${encodeURIComponent(region)}` : ""}`),
  setUserAccess: (id: number, a: UserAccess) => request<AccessView>("PUT", `/api/users/${id}/access`, a),
  changeMyPassword: (current: string, password: string) => request<null>("PUT", "/api/me/password", { current, password }),
  changeMyPIN: (current: string, pin: string) => request<null>("PUT", "/api/me/pin", { current, pin }),
  home: () => request<HomeData>("GET", "/api/home"),
  homeLayout: () => request<HomeLayout>("GET", "/api/settings/home"),
  myHome: () => request<HomeLayout>("GET", "/api/me/home"),
  setMyHome: (l: HomeLayout) => request<HomeLayout>("PUT", "/api/me/home", { rows: l.rows.map((r) => ({ id: r.id, on: r.on })) }),
  resetMyHome: () => request<HomeLayout>("DELETE", "/api/me/home"),
  setHomeLayout: (l: HomeLayout) =>
    request<HomeLayout>("PUT", "/api/settings/home", { rows: l.rows.map((r) => ({ id: r.id, on: r.on })) }),
  spaceUsed: () => request<SpaceUsed>("GET", "/api/libraries/usage"),
  collections: () => request<CollectionCard[]>("GET", "/api/collections"),
  collection: (id: number, order?: string) =>
    request<CollectionPage>("GET", `/api/collections/${id}${order ? `?order=${encodeURIComponent(order)}` : ""}`),
  createCollection: (name: string, description: string, titleIds: number[]) =>
    request<CollectionPage>("POST", "/api/collections", { name, description, title_ids: titleIds }),
  editCollection: (id: number, e: { name?: string; description?: string; display?: string; default_order?: string }) =>
    request<CollectionPage>("PATCH", `/api/collections/${id}`, e),
  deleteCollection: (id: number) => request<void>("DELETE", `/api/collections/${id}`),
  addToCollection: (id: number, titleIds: number[]) => request<CollectionPage>("POST", `/api/collections/${id}/entries`, { title_ids: titleIds }),
  removeFromCollection: (id: number, entryId: number) => request<CollectionPage>("DELETE", `/api/collections/${id}/entries/${entryId}`),
  /** A new custom order, starting as a copy of `from`. */
  newCollectionOrder: (id: number, name: string, from: string) => request<CollectionPage>("POST", `/api/collections/${id}/orders`, { name, from }),
  saveCollectionOrder: (id: number, orderId: number, name: string, items: CollectionOrderItem[]) =>
    request<CollectionPage>("PUT", `/api/collections/${id}/orders/${orderId}`, { name, items }),
  deleteCollectionOrder: (id: number, orderId: number) => request<CollectionPage>("DELETE", `/api/collections/${id}/orders/${orderId}`),
  chooseCollectionOrder: (id: number, order: string) => request<CollectionPage>("PUT", `/api/collections/${id}/choice`, { order }),
  collectionSettings: () => request<{ auto: boolean }>("GET", "/api/settings/collections"),
  setCollectionSettings: (auto: boolean) => request<{ auto: boolean }>("PUT", "/api/settings/collections", { auto }),
  subtitleSettings: () => request<SubtitleSettingsView>("GET", "/api/settings/subtitles"),
  setSubtitleSettings: (s: SubtitleSettings) => request<SubtitleSettingsView>("PUT", "/api/settings/subtitles", s),
  retrySubtitles: () => request<void>("POST", "/api/settings/subtitles/retry"),
  /** Subtitles for a file from the CineVault Cache, scored for it. */
  findSubtitles: (versionId: number, languages: string[]) =>
    request<{ results: ScoredSubtitle[]; min_auto_score: number }>(
      "GET",
      `/api/versions/${versionId}/subtitles/search${languages.length ? `?languages=${encodeURIComponent(languages.join(","))}` : ""}`,
    ),
  downloadSubtitle: (versionId: number, result: ScoredSubtitle) =>
    request<{ id: number; language: string }>("POST", `/api/versions/${versionId}/subtitles/downloads`, result),
  removeSubtitle: (versionId: number, downloadId: number) => request<void>("DELETE", `/api/versions/${versionId}/subtitles/downloads/${downloadId}`),
  analysis: () => request<AnalysisSettings>("GET", "/api/settings/analysis"),
  setAnalysis: (set: Record<string, boolean>) => request<AnalysisSettings>("PUT", "/api/settings/analysis", set),
  runAnalysis: (run: { task: string; library_id?: number; title_id?: number; deep?: boolean }) =>
    request<{ queued: number }>("POST", "/api/settings/analysis/run", run),
  display: () => request<DisplaySettings>("GET", "/api/settings/display"),
  setDisplay: (d: Partial<DisplaySettings>) => request<DisplaySettings>("PUT", "/api/settings/display", d),
  /** Rates, by hand, every title the library page shows with these filters. */
  rateTitles: (libraryId: number, view: BrowseView, rating: string) =>
    request<{ rated: number }>("POST", `/api/libraries/${libraryId}/rate?${viewParams({ ...view, from: "" })}`, { rating }),
  tracks: (titleId: number) => request<AlbumEdition[]>("GET", `/api/titles/${titleId}/tracks`),
  progress: (titleId: number) => request<Progress>("GET", `/api/titles/${titleId}/progress`),
  /** Saves a listening position; keepalive lets it finish while the page closes. */
  saveProgress: (titleId: number, versionId: number, seconds: number) => {
    fetch(`/api/titles/${titleId}/progress`, {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ version_id: versionId, position_seconds: Math.max(0, seconds) }),
      keepalive: true,
    }).catch(() => {});
  },
  /** Saves a reading position: the fraction read and the exact spot. */
  saveReading: (titleId: number, versionId: number, fraction: number, locator: string) => {
    fetch(`/api/titles/${titleId}/progress`, {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ version_id: versionId, position_seconds: Math.min(1, Math.max(0, fraction || 0)), locator }),
      keepalive: true,
    }).catch(() => {});
  },
  cache: () => request<CacheStatus>("GET", "/api/cache"),
  saveCacheSettings: (s: CacheSettings) => request<CacheSettings>("PUT", "/api/cache/settings", s),
  checkCache: () => request<{ started: boolean }>("POST", "/api/cache/check"),
  /** Checks and saves a subscriber token; note is set when it couldn't be checked. */
  saveCacheToken: (token: string) => request<{ note: string }>("PUT", "/api/cache/token", { token }),
  clearCacheToken: () => request<null>("DELETE", "/api/cache/token"),
  health: () => request<Health>("GET", "/api/health"),
  title: (titleId: number) => request<Title>("GET", `/api/titles/${titleId}`),
  /** Marks a title watched or not; for a show, some episodes (none: all). Answers the title as it is now. */
  setWatched: (titleId: number, watched: boolean, episodeIds?: number[]) =>
    request<Title>("PUT", `/api/titles/${titleId}/watched`, { watched, episode_ids: episodeIds }),
  setWatchlist: (titleId: number, on: boolean) => request<Title>("PUT", `/api/titles/${titleId}/watchlist`, { on }),
  removeFromContinue: (titleId: number) => request<Title>("DELETE", `/api/titles/${titleId}/continue`),
  titlePlays: (titleId: number, before = "") =>
    request<PlaysPage>("GET", `/api/titles/${titleId}/plays${before ? `?before=${encodeURIComponent(before)}` : ""}`),
  myPlays: (everyone: boolean, before = "") =>
    request<PlaysPage>("GET", `/api/me/plays?${new URLSearchParams({ ...(everyone ? { everyone: "1" } : {}), ...(before ? { before } : {}) })}`),
  myWatchlist: () => request<{ titles: Title[] }>("GET", "/api/me/watchlist"),
  pictureMap: (libraryId: number) => request<PicturePoint[]>("GET", `/api/libraries/${libraryId}/pictures/map`),
  editPictures: (e: PictureEditInput) => request<{ changed: number }>("PUT", "/api/pictures/edit", e),
  places: (q: string) => request<Town[]>("GET", `/api/places?q=${encodeURIComponent(q)}`),
  events: (libraryId: number) => request<VideoEvent[]>("GET", `/api/libraries/${libraryId}/events`),
  eventVideos: (libraryId: number, folder: string) =>
    request<Title[]>("GET", `/api/libraries/${libraryId}/events/videos?folder=${encodeURIComponent(folder)}`),
  bookSeries: (libraryId: number) => request<BookSeries[]>("GET", `/api/libraries/${libraryId}/series`),
  seriesBooks: (libraryId: number, name: string) =>
    request<SeriesPageData>("GET", `/api/libraries/${libraryId}/series/books?name=${encodeURIComponent(name)}`),
  authorBooks: (libraryId: number, name: string) =>
    request<AuthorPageData>("GET", `/api/libraries/${libraryId}/authors/books?name=${encodeURIComponent(name)}`),
  editVideos: (e: VideoEditInput) => request<{ changed: number }>("PUT", "/api/videos/edit", e),
  updates: () => request<UpdateStatus>("GET", "/api/settings/updates"),
  checkUpdates: () => request<UpdateStatus>("POST", "/api/settings/updates/check"),
  setUpdateChecking: (checking: boolean) => request<UpdateStatus>("PUT", "/api/settings/updates", { checking }),
  recommended: (libraryId: number) => request<{ rows: RecRowView[] }>("GET", `/api/libraries/${libraryId}/recommended`),
  recLayout: (libraryId: number, def = false) =>
    request<RecLayoutView>("GET", `/api/libraries/${libraryId}/recommended/layout${def ? "?default=1" : ""}`),
  saveRecDefault: (libraryId: number, rows: RecLayoutRow[]) =>
    request<RecLayoutView>("PUT", `/api/libraries/${libraryId}/recommended/layout`, { rows: rows.map(({ id, on }) => ({ id, on })) }),
  saveRecMine: (libraryId: number, rows: RecLayoutRow[] | null) =>
    rows
      ? request<RecLayoutView>("PUT", `/api/libraries/${libraryId}/recommended/mine`, { rows: rows.map(({ id, on }) => ({ id, on })) })
      : request<RecLayoutView>("DELETE", `/api/libraries/${libraryId}/recommended/mine`),
  libraryCollections: (libraryId: number) => request<CollectionCard[]>("GET", `/api/collections?library=${libraryId}`),
  maps: () => request<MapSettings>("GET", "/api/maps"),
  saveMaps: (m: MapSettings) => request<MapSettings>("PUT", "/api/settings/maps", m),
  songs: (libraryId: number, q: { sort?: SongSort; desc?: boolean; q?: string; artist?: string; title?: number; offset?: number; limit?: number } = {}) => {
    const p = new URLSearchParams();
    for (const [k, v] of Object.entries(q)) if (v !== undefined && v !== "" && v !== false) p.set(k, String(v));
    return request<SongsPage>("GET", `/api/libraries/${libraryId}/songs?${p}`);
  },
  artist: (libraryId: number, name: string) => request<ArtistPageData>("GET", `/api/libraries/${libraryId}/artists/${encodeURIComponent(name)}`),
  songPlayed: (versionId: number, seconds: number) => request<void>("POST", `/api/versions/${versionId}/played`, { seconds }),
  playlists: () => request<PlaylistsPage>("GET", "/api/playlists"),
  playlist: (id: number) => request<PlaylistView>("GET", `/api/playlists/${id}`),
  createPlaylist: (p: PlaylistInput) => request<PlaylistView>("POST", "/api/playlists", p),
  savePlaylist: (id: number, p: PlaylistInput) => request<PlaylistView>("PUT", `/api/playlists/${id}`, p),
  deletePlaylist: (id: number) => request<{ ok: boolean }>("DELETE", `/api/playlists/${id}`),
  addToPlaylist: (id: number, trackIds: number[], position?: number) => request<PlaylistView>("POST", `/api/playlists/${id}/items`, { track_ids: trackIds, position }),
  removeFromPlaylist: (id: number, itemId: number) => request<PlaylistView>("DELETE", `/api/playlists/${id}/items/${itemId}`),
  orderPlaylist: (id: number, itemIds: number[]) => request<PlaylistView>("PUT", `/api/playlists/${id}/order`, { item_ids: itemIds }),
  copyPlaylist: (id: number) => request<PlaylistView>("POST", `/api/playlists/${id}/copy`),
  playlistMember: (id: number, state: "added" | "hidden" | "") => request<{ ok: boolean }>("PUT", `/api/playlists/${id}/member`, { state }),
  playlistPeople: () => request<{ id: number; name: string; kind: string }[]>("GET", "/api/playlists/people"),
  importPlaylist: (name: string, m3u: string) => request<ImportResult>("POST", "/api/playlists/import", { name, m3u }),
  remote: () => request<RemoteView>("GET", "/api/settings/remote"),
  saveRemote: (s: RemoteSettings, dnsToken?: string) => request<RemoteView>("PUT", "/api/settings/remote", dnsToken === undefined ? s : { ...s, dns_token: dnsToken }),
  retryRemote: () => request<RemoteView>("POST", "/api/settings/remote/retry"),
  uploadCertificate: (certificate: string, key: string) => request<RemoteView>("POST", "/api/settings/remote/certificate", { certificate, key }),
  renewCertificate: () => request<RemoteView>("POST", "/api/settings/remote/renew"),
  myDevices: () => request<Device[]>("GET", "/api/me/devices"),
  signOutMyDevice: (id: number) => request<{ ok: boolean }>("DELETE", `/api/me/devices/${id}`),
  devices: () => request<Device[]>("GET", "/api/devices"),
  signOutDevice: (id: number) => request<{ ok: boolean }>("DELETE", `/api/devices/${id}`),
  channels: () => request<ChannelsList>("GET", "/api/channels"),
  channel: (id: number) => request<Channel>("GET", `/api/channels/${id}`),
  saveChannel: (c: ChannelSave, id?: number) => request<Channel>(id ? "PUT" : "POST", id ? `/api/channels/${id}` : "/api/channels", c),
  deleteChannel: (id: number) => request<{ ok: boolean }>("DELETE", `/api/channels/${id}`),
  copyChannel: (id: number) => request<Channel>("POST", `/api/channels/${id}/copy`),
  pinChannel: (id: number, pinned: boolean) => request<{ pinned: boolean }>("PUT", `/api/channels/${id}/pin`, { pinned }),
  channelMember: (id: number, state: "added" | "hidden" | "") => request<{ ok: boolean }>("PUT", `/api/channels/${id}/member`, { state }),
  previewChannel: (rules: ChannelRules) => request<{ items: number; seconds: number; rating?: string }>("POST", "/api/channels/preview", { rules }),
  channelPeople: () => request<{ id: number; name: string; kind: string }[]>("GET", "/api/channels/people"),
  channelNow: (id: number) => request<NowPlaying>("GET", `/api/channels/${id}/now`),
  channelGuide: (hours = 6) => request<{ from: string; hours: number; rows: { channel: Channel; entries: ChannelEntry[] }[] }>("GET", `/api/channels/guide?hours=${hours}`),
  channelOnDemand: (id: number, action?: "next" | "fresh" | "save", position?: number) =>
    action
      ? request<{ entry: ChannelEntry; position_seconds: number }>("POST", `/api/channels/${id}/ondemand`, { action, position_seconds: position ?? 0 })
      : request<{ entry: ChannelEntry; position_seconds: number }>("GET", `/api/channels/${id}/ondemand`),
  channelPlayed: (id: number, versionId: number) => request<{ recorded: boolean }>("POST", `/api/channels/${id}/played`, { version_id: versionId }),
  duplicates: () => request<DuplicatesPage>("GET", "/api/duplicates"),
  findDuplicates: (libraryIds: number[]) => request<{ run_id: number }>("POST", "/api/duplicates/run", { library_ids: libraryIds }),
  decideDuplicates: (key: string, action: "ignore" | "merge" | "delete", keepVersionId: number) =>
    request<DupGroup>("POST", "/api/duplicates/decide", { key, action, keep_version_id: keepVersionId }),
  showDuplicatesAgain: (key: string) => request<{ ok: boolean }>("POST", "/api/duplicates/forget", { key }),
  /** Fix Match: search the title's source; without a query, by the title's own name. */
  matchSearch: (titleId: number, q?: { name: string; artist: string; year: string }) =>
    request<MatchSearch>("GET", `/api/titles/${titleId}/match${q ? `?${new URLSearchParams(q)}` : ""}`),
  applyMatch: (titleId: number, id: string, q: { name: string; artist: string; year: number }) =>
    request<null>("POST", `/api/titles/${titleId}/match`, { id, ...q }),
  /** Match one title again automatically (Refresh metadata). */
  refreshMatch: (titleId: number) => request<MatchResult>("POST", `/api/titles/${titleId}/refresh`),
  art: (titleId: number, kind: ArtKind) => request<ArtChoices>("GET", `/api/titles/${titleId}/art?kind=${kind}`),
  setArt: (titleId: number, kind: ArtKind, url: string) => request<null>("PUT", `/api/titles/${titleId}/art`, { kind, url }),
  clearArt: (titleId: number, kind: ArtKind) => request<null>("DELETE", `/api/titles/${titleId}/art?kind=${kind}`),
  /** Uploads an image file as the poster or background. */
  uploadArt: async (titleId: number, kind: ArtKind, file: Blob) => {
    const res = await fetch(`/api/titles/${titleId}/art/upload?kind=${kind}`, { method: "POST", body: file, headers: { "Content-Type": file.type || "application/octet-stream" } });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) throw new ApiError((data as { error?: string }).error ?? `Upload failed (${res.status})`, res.status);
    return data as { url: string };
  },
  editionTypes: (mediaType: string) => request<EditionType[]>("GET", `/api/edition-types?media_type=${encodeURIComponent(mediaType)}`),
  moveFiles: (titleId: number, m: MoveFiles) => request<MoveResult>("POST", `/api/titles/${titleId}/files/move`, m),
  undoMove: (titleId: number, batchId: number) => request<MoveResult>("POST", `/api/titles/${titleId}/moves/${batchId}/undo`),
  mergeOffers: (titleId: number) => request<MergeOffer[]>("GET", `/api/titles/${titleId}/merge-offers`),
  moveTargets: (titleId: number, q: string) => request<MoveTarget[]>("GET", `/api/titles/${titleId}/move-targets?q=${encodeURIComponent(q)}`),
  keepApart: (titleId: number, other: number) => request<null>("POST", `/api/titles/${titleId}/keep-apart`, { other }),
  editTitle: (titleId: number, e: TitleEdit) => request<null>("PATCH", `/api/titles/${titleId}`, e),
  setLocks: (titleId: number, l: TitleLocks) => request<TitleLocks>("PUT", `/api/titles/${titleId}/locks`, l),
  setOverlays: (libraryId: number, layout: Layout | null) => request<Library>("PUT", `/api/libraries/${libraryId}/overlays`, layout ?? null),
  deleteLibrary: (libraryId: number, keep: Keep) => request<Deleted>("DELETE", `/api/libraries/${libraryId}`, { keep }),
  kept: () => request<Kept>("GET", "/api/kept"),
  metadataKeys: () => request<MetadataKey[]>("GET", "/api/settings/metadata-keys"),
  setMetadataKey: (id: string, value: string) =>
    request<MetadataKey[]>("PUT", `/api/settings/metadata-keys/${encodeURIComponent(id)}`, { value }),
  clearMetadataKey: (id: string) => request<MetadataKey[]>("DELETE", `/api/settings/metadata-keys/${encodeURIComponent(id)}`),
  sources: () => request<MetadataSources>("GET", "/api/settings/sources"),
  saveSources: (s: MetadataSources) => request<MetadataSources>("PUT", "/api/settings/sources", s),
  folders: (path?: string) => request<FolderList>("GET", `/api/folders${path ? `?path=${encodeURIComponent(path)}` : ""}`),
  forgetKept: () => request<null>("DELETE", "/api/kept"),
  episodeOrders: (titleId: number) => request<{ current: string; orders: EpisodeOrder[] }>("GET", `/api/titles/${titleId}/episode-orders`),
  setEpisodeOrder: (titleId: number, order: string) =>
    request<{ order: string; episodes: number }>("PUT", `/api/titles/${titleId}/episode-order`, { order }),
  updateLibrary: (
    libraryId: number,
    s: {
      name?: string;
      /** Its folders, all of them: ones left out are taken away. */
      paths?: string[];
      prefer_local_metadata?: boolean;
      retry_not_found_days?: number;
      unrated_min_age?: number | null;
      /** true or false sets a task for the library; null follows the server. */
      analysis?: Record<string, boolean | null>;
      on_home?: boolean;
      subtitle_languages?: string[] | null;
      upload_folder?: string;
      released_days?: number;
      video_events?: boolean;
      video_dates?: boolean;
      book_series?: boolean;
    },
  ) =>
    request<Library>("PATCH", `/api/libraries/${libraryId}`, s),
  report: (titleId: number, edition: string, field: ReportField, message: string) =>
    request<{ report_id: string }>("POST", `/api/titles/${titleId}/report`, { edition, field, message }),
  episodes: (titleId: number) => request<Season[]>("GET", `/api/titles/${titleId}/episodes`),
  scan: (libraryId: number) => request<Job>("POST", `/api/libraries/${libraryId}/scan`),
  rematch: (libraryId: number) => request<Job>("POST", `/api/libraries/${libraryId}/rematch`),
  jobs: () => request<Job[]>("GET", "/api/jobs"),
  stopJob: (jobId: number) => request<null>("DELETE", `/api/jobs/${jobId}`),
  /** burnSubtitle: a picture subtitle track ("s3") drawn into the video. */
  play: (versionId: number, caps: ClientCaps, burnSubtitle = "") =>
    request<PlayResponse>("POST", "/api/playback", { version_id: versionId, caps, ...(burnSubtitle ? { burn_subtitle: burnSubtitle } : {}) }),
  /** A video's subtitle tracks, inside the file and beside it. */
  subtitles: (versionId: number) => request<SubtitleTrack[]>("GET", `/api/versions/${versionId}/subtitles`),
  /** Where a text subtitle track is served as WebVTT. */
  subtitleURL: (versionId: number, trackId: string) => `/api/versions/${versionId}/subtitles/${trackId}`,
  /** Ends a streaming session; keepalive lets it finish while the page closes. */
  stopPlayback: (sessionId: string) => {
    fetch(`/api/playback/${sessionId}`, { method: "DELETE", keepalive: true }).catch(() => {});
  },
};
