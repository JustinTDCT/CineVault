import { describe, expect, it } from "vitest";
import type { User } from "./api";
import { askInThisTab, lockApplies, timeToLock } from "./profileLock";

const adult = { id: 1, kind: "owner", name: "Justin" } as unknown as User;
const kid = { id: 3, kind: "child", name: "Mia", switch_needs_pin: true } as unknown as User;
const freeKid = { ...kid, switch_needs_pin: false } as User;
const min = 60_000;

describe("Who's watching lock", () => {
  it("asks in a new tab only when set to, and not in the tab that picked", () => {
    const every = { idle_minutes: 120, every_tab: true };
    expect(askInThisTab(every, adult, null)).toBe(true);
    expect(askInThisTab(every, adult, "1")).toBe(false);
    expect(askInThisTab(every, adult, "2")).toBe(true); // picked someone else here
    expect(askInThisTab({ ...every, every_tab: false }, adult, null)).toBe(false);
    expect(askInThisTab(every, undefined, null)).toBe(false);
  });

  it("locks after the time with no use, never while playing or when set to never", () => {
    const ten = { idle_minutes: 10, every_tab: false };
    expect(timeToLock(ten, adult, 0, 9 * min, false)).toBe(false);
    expect(timeToLock(ten, adult, 0, 10 * min, false)).toBe(true);
    expect(timeToLock(ten, adult, 0, 60 * min, true)).toBe(false);
    expect(timeToLock({ ...ten, idle_minutes: 0 }, adult, 0, 999 * min, false)).toBe(false);
  });

  it("leaves a child who needs a grown-up's PIN to switch on their profile", () => {
    expect(lockApplies(kid)).toBe(false);
    expect(lockApplies(freeKid)).toBe(true);
    expect(timeToLock({ idle_minutes: 5, every_tab: true }, kid, 0, 60 * min, false)).toBe(false);
    expect(askInThisTab({ idle_minutes: 5, every_tab: true }, kid, null)).toBe(false);
  });

});
