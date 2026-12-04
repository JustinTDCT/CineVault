import { describe, expect, it } from "vitest";
import type { Picture } from "./api";
import { PICTURE_SORTS, groupPictures, mapLink, pictureURL, sizeLabel, takenLabel, takenNote } from "./pictures";

const pic = (id: number, group: string, more: Partial<Picture> = {}): Picture => ({
  title_id: id,
  version_id: id + 100,
  name: `IMG_${id}`,
  folder: "",
  format: "JPEG",
  size_bytes: 1,
  taken_at: "2024-07-14T18:32:05Z",
  group,
  ...more,
});

describe("pictures", () => {
  it("offers the sorts the owner asked for", () => {
    expect(PICTURE_SORTS.map((s) => s.id)).toEqual(["taken", "place", "type", "folder", "name"]);
  });

  it("keeps runs under their heading", () => {
    const g = groupPictures([pic(1, "July 2024"), pic(2, "July 2024"), pic(3, "March 2022"), pic(4, "July 2024")]);
    expect(g.map((x) => [x.group, x.items.length])).toEqual([
      ["July 2024", 2],
      ["March 2022", 1],
      ["July 2024", 1],
    ]);
  });

  it("reads the date as the camera's clock, and says when it's the file's", () => {
    expect(takenLabel(pic(1, ""))).toBe("14 July 2024, 18:32");
    expect(takenNote(pic(1, "", { taken_from_file: true }))).toMatch(/No date in the file/);
    expect(takenNote(pic(1, ""))).toBe("");
  });

  it("describes size, place and address", () => {
    expect(sizeLabel({ width: 4032, height: 3024 })).toBe("4032 × 3024 · 12.2 MP");
    expect(sizeLabel({})).toBe("");
    expect(mapLink({ latitude: 43.6532, longitude: -79.3832 })).toBe("https://www.openstreetmap.org/?mlat=43.65320&mlon=-79.38320#map=15/43.65320/-79.38320");
    expect(mapLink({})).toBe("");
    expect(pictureURL({ version_id: 7 }, 400)).toBe("/api/versions/7/picture?size=400");
    expect(pictureURL({ version_id: 7 })).toBe("/api/versions/7/picture");
  });
});
