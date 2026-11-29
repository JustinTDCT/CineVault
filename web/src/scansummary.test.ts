import { describe, expect, it } from "vitest";
import { scanSummary } from "./pages/LibraryPage";
import type { ScanResult } from "./api";

const empty: ScanResult = {
  library: { id: 7, name: "Comics", media_type: "comic", paths: ["/mnt/cinevault/Comics"], created_at: "", prefer_local_metadata: false },
  files_seen: 0, added: 0, updated: 0, unchanged: 0, missing: 0, errors: [], match: null,
};

describe("scan summary", () => {
  it("says plainly when nothing was found, and what it looks for", () => {
    const s = scanSummary(empty, "comic");
    expect(s).toContain("in /mnt/cinevault/Comics.");
    expect(s).toContain(".cbz, .cbr, .cb7 and .cbt");
  });
  it("reports files that went missing, not 'none found'", () => {
    expect(scanSummary({ ...empty, missing: 3 }, "comic")).toContain("3 missing");
  });
  it("summarises a normal scan", () => {
    expect(scanSummary({ ...empty, files_seen: 12, added: 2, unchanged: 10 }, "movie")).toBe("Scanned 12 files: 2 new.");
  });
});
