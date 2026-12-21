import { describe, expect, it } from "vitest";
import { NAV_GROUPS, VIEWS, viewMeta } from "./views";

describe("workstation navigation registry", () => {
  it("exposes all 13 desktop workstation views across 5 groups", () => {
    expect(NAV_GROUPS.map((g) => g.label)).toEqual([
      "Intake",
      "Archive",
      "Sources",
      "Tools",
      "App",
    ]);
    expect(VIEWS).toHaveLength(13);
    expect(VIEWS.map((v) => v.id)).toEqual([
      "capture",
      "jobs",
      "watches",
      "library",
      "collections",
      "history",
      "sessions",
      "torrent",
      "soulseek",
      "encode",
      "cookies",
      "settings",
      "system",
    ]);
    expect(viewMeta("encode").label).toBe("Encode");
  });
});
