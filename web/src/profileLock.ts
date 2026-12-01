import type { User } from "./api";

/** Settings → Users → Who's watching (decision 11). */
export interface ProfileLock {
  /** Back to "Who's watching?" after this long with no use in any tab and
   *  nothing playing; 0 never. */
  idle_minutes: number;
  /** A new tab asks again. */
  every_tab: boolean;
}

export const DEFAULT_LOCK: ProfileLock = { idle_minutes: 120, every_tab: false };

/** The lock times Settings offers, in minutes (0: never). */
export const LOCK_CHOICES: [number, string][] = [
  [5, "5 minutes"],
  [10, "10 minutes"],
  [15, "15 minutes"],
  [30, "30 minutes"],
  [60, "1 hour"],
  [120, "2 hours"],
  [240, "4 hours"],
  [0, "Never"],
];

/** Shared by every CineVault tab in this browser: when someone last used
 *  any of them. */
export const LAST_ACTIVE_KEY = "cv_last_active";
/** This tab only: the profile picked in it. */
export const TAB_PROFILE_KEY = "cv_tab_profile";

/** A child who needs a grown-up's PIN to leave keeps their profile: no lock
 *  or new-tab question takes it away. */
export function lockApplies(p: User | undefined): boolean {
  return !!p && !(p.kind === "child" && p.switch_needs_pin);
}

/** Whether this tab must ask who's watching before showing the app. */
export function askInThisTab(lock: ProfileLock, p: User | undefined, pickedHere: string | null): boolean {
  return !!p && lock.every_tab && lockApplies(p) && pickedHere !== String(p.id);
}

/** Whether it's time to lock: nothing playing, and no use in any tab for
 *  the lock time. */
export function timeToLock(lock: ProfileLock, p: User | undefined, lastActive: number, now: number, playing: boolean): boolean {
  if (!lockApplies(p) || lock.idle_minutes <= 0 || playing) return false;
  return now - lastActive >= lock.idle_minutes * 60_000;
}

function read(storage: () => Storage, key: string): string | null {
  try {
    return storage().getItem(key);
  } catch {
    return null;
  }
}

function write(storage: () => Storage, key: string, value: string) {
  try {
    storage().setItem(key, value);
  } catch {
    // Storage off (private windows in some browsers): the lock falls back to
    // this tab's own clock, and every tab asks.
  }
}

export const tabProfile = {
  get: () => read(() => sessionStorage, TAB_PROFILE_KEY),
  set: (id: number) => write(() => sessionStorage, TAB_PROFILE_KEY, String(id)),
};

export const lastActive = {
  get: (fallback: number) => Number(read(() => localStorage, LAST_ACTIVE_KEY)) || fallback,
  set: (t: number) => write(() => localStorage, LAST_ACTIVE_KEY, String(t)),
};

/** Whether anything on the page is playing (a video, a song, an audiobook). */
export function somethingPlaying(doc: Document = document): boolean {
  return Array.from(doc.querySelectorAll("video, audio")).some((m) => !(m as HTMLMediaElement).paused);
}
