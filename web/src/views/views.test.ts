import { describe, expect, it } from "vitest";
import { NAV_GROUPS, VIEWS, viewMeta } from "./views";

describe("workstation navigation registry", () => {
  it("exposes all 8 desktop workstation views across 3 groups", () => {
    expect(NAV_GROUPS.map((g) => g.label)).toEqual([
      "Workspace",
      "Sources",
      "Configure",
    ]);
    expect(VIEWS).toHaveLength(8);
    expect(VIEWS.map((v) => v.id)).toEqual([
      "capture",
      "activity",
      "subscriptions",
      "library",
      "torrent",
      "soulseek",
      "encode",
      "settings",
    ]);
    expect(viewMeta("encode").label).toBe("Encode");
    expect(viewMeta("activity").label).toBe("Activity");
  });
});
