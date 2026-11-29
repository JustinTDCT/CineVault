import { describe, expect, it } from "vitest";
import { pickLogo, scoreLabel } from "./components/CacheExtras";
import { keyOrigin } from "./pages/SettingsPage";

describe("cache extras", () => {
  it("labels scores by their scale", () => {
    expect(scoreLabel({ source: "imdb", value: 8.4, max: 10 })).toBe("IMDb 8.4");
    expect(scoreLabel({ source: "rotten_tomatoes", value: 97, max: 100 })).toBe("Rotten Tomatoes 97%");
    expect(scoreLabel({ source: "letterboxd", value: 4.1, max: 5 })).toBe("Letterboxd 4.1/5");
    expect(scoreLabel({ source: "rogerebert", value: 4, max: 4 })).toBe("RogerEbert.com 4/4");
  });
  it("picks an English or text-free logo", () => {
    const img = (lang: string, url: string) => ({ kind: "logo", url, lang, source: "fanart" });
    expect(pickLogo({ artwork: { images: [img("de", "a"), img("en", "b")] } })?.url).toBe("b");
    expect(pickLogo({ artwork: { images: [img("de", "a"), img("", "c")] } })?.url).toBe("c");
    expect(pickLogo({ artwork: { images: [{ kind: "disc", url: "d", source: "fanart" }] } })).toBeUndefined();
    expect(pickLogo(undefined)).toBeUndefined();
  });
  it("says where a metadata key comes from", () => {
    const k = { id: "tmdb", name: "TMDb", what: "", env: "", get_url: "", hint: "", has_builtin: true };
    expect(keyOrigin({ ...k, from: "yours", hint: "WXYZ" })).toBe("Your key, ending WXYZ");
    expect(keyOrigin({ ...k, from: "builtin" })).toBe("Built into CineVault");
    expect(keyOrigin({ ...k, from: "" })).toBe("Not set");
  });
});
