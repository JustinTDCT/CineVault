import { describe, expect, it } from "vitest";
import { avatarTone, gateView } from "./pages/AuthGate";
import type { User } from "./api";

const sam: User = { id: 2, kind: "member", name: "Sam", is_admin: false, has_pin: true, disabled: false, created_at: "", switch_needs_pin: true };

describe("sign-in gate", () => {
  it("shows setup, sign-in, Who's watching, then the app", () => {
    expect(gateView(null)).toBe("loading");
    expect(gateView({ setup_needed: true, signed_in: false })).toBe("setup");
    expect(gateView({ setup_needed: false, signed_in: false })).toBe("signin");
    expect(gateView({ setup_needed: false, signed_in: true })).toBe("profiles");
    expect(gateView({ setup_needed: false, signed_in: true, profile: sam })).toBe("app");
  });
  it("gives each profile a steady colour", () => {
    expect(avatarTone(2)).toBe(avatarTone(2));
    expect(new Set([1, 2, 3, 4, 5, 6].map(avatarTone)).size).toBe(6);
  });
});
