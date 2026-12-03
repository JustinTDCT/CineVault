import { describe, expect, it } from "vitest";
import type { MergeOffer, Title } from "./api";
import { canMoveFiles, editionChoices, emptiesTitle, offerSides, planProblem, plannedMoves, startPlans, type FilePlan } from "./fileMoves";

const v = (id: number, path: string) => ({ id, path, size_bytes: 1, edition_locked: false, missing: false });
const aliens = {
  id: 2,
  library_id: 1,
  name: "Aliens",
  media_type: "movie",
  editions: [
    { id: 10, edition_type_id: "theatrical", display_name: "Theatrical", short_label: "Theatrical", versions: [v(5, "/f/Aliens.mkv"), v(6, "/f/Aliens 4K.mkv")] },
    { id: 11, edition_type_id: "special_edition", display_name: "Special Edition", short_label: "SE", versions: [v(7, "/f/Aliens SE.mkv")] },
    { id: 12, edition_type_id: "directors_cut", display_name: "Director's Cut", short_label: "DC", from_cache: true, versions: [] },
  ],
} as unknown as Title;

describe("file moves", () => {
  it("only for films and music videos", () => {
    expect(canMoveFiles("movie")).toBe(true);
    expect(canMoveFiles("musicvideo")).toBe(true);
    expect(canMoveFiles("tv")).toBe(false);
  });

  it("starts with every file where it is, and asks nothing", () => {
    const p = startPlans(aliens);
    expect(Object.keys(p)).toHaveLength(3);
    expect(p[7]).toEqual({ edition: "special_edition", into: "same" });
    expect(plannedMoves(aliens, p)).toEqual([]);
    expect(planProblem(aliens, p)).toBe("");
  });

  it("groups files going the same way, edition changes first", () => {
    const p: Record<number, FilePlan> = {
      ...startPlans(aliens),
      7: { edition: "directors_cut", into: "same" },
      5: { edition: "theatrical", into: { id: 9, name: "Aliens (1986)" } },
      6: { edition: "theatrical", into: "own" },
    };
    expect(plannedMoves(aliens, p)).toEqual([
      { to: "same", move: { version_ids: [7], edition: "directors_cut" } },
      { to: "own", move: { version_ids: [6], edition: "theatrical", into: 0 } },
      { to: 9, move: { version_ids: [5], edition: "theatrical", into: 9 } },
    ]);
    expect(emptiesTitle(aliens, p)).toBe(false);
  });

  it("never sends a move with no title chosen", () => {
    const p = { ...startPlans(aliens), 5: { edition: "theatrical", into: { id: 0, name: "" } } as FilePlan };
    expect(plannedMoves(aliens, p)).toEqual([]);
    expect(planProblem(aliens, p)).toMatch(/Choose the title/);
  });

  it("won't split off every file, and says when the title will be merged away", () => {
    const own = Object.fromEntries([5, 6, 7].map((id) => [id, { edition: "theatrical", into: "own" } as FilePlan]));
    expect(planProblem(aliens, own)).toMatch(/nothing to split off/);
    const away = Object.fromEntries([5, 6, 7].map((id) => [id, { edition: "theatrical", into: { id: 9, name: "Aliens" } } as FilePlan]));
    expect(emptiesTitle(aliens, away)).toBe(true);
    expect(plannedMoves(aliens, away)).toEqual([{ to: 9, move: { version_ids: [5, 6, 7], edition: "theatrical", into: 9 } }]);
  });

  it("offers visible editions, and a hidden one the file already has", () => {
    const types = [
      { id: "extended", display_name: "Extended", short_label: "", media_types: ["movie"], sort_order: 30, is_default: false },
      { id: "theatrical", display_name: "Theatrical", short_label: "", media_types: ["movie"], sort_order: 10, is_default: true },
      { id: "old", display_name: "Old", short_label: "", media_types: ["movie"], sort_order: 5, is_default: false, hidden: true },
    ];
    expect(editionChoices(types, "theatrical").map((e) => e.id)).toEqual(["theatrical", "extended"]);
    expect(editionChoices(types, "old").map((e) => e.id)).toEqual(["old", "theatrical", "extended"]);
    expect(editionChoices(types, "custom_x").map((e) => e.id)).toEqual(["custom_x", "theatrical", "extended"]);
  });

  it("says which side of an offer this title is", () => {
    const o: MergeOffer = { keep: { title_id: 1, name: "Aliens", files: [] }, lose: { title_id: 2, name: "Aliens", files: [] } };
    expect(offerSides(o, 2)).toEqual({ thisMoves: true, other: o.keep });
    expect(offerSides(o, 1)).toEqual({ thisMoves: false, other: o.lose });
  });
});
