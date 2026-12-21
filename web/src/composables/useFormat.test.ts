import { describe, expect, it } from "vitest";
import {
  apiErrorMessage,
  formatBytes,
  formatDurationMs,
  formatUptime,
  hostLabel,
  statusColorVar,
} from "./useFormat";

describe("useFormat helpers", () => {
  it("formats byte sizes cleanly with binary units", () => {
    expect(formatBytes(0)).toBe("0 B");
    expect(formatBytes(512)).toBe("512 B");
    expect(formatBytes(1024)).toBe("1.00 KB");
    expect(formatBytes(15 * 1024 * 1024)).toBe("15.00 MB");
  });

  it("formats durations and uptimes", () => {
    expect(formatDurationMs(420)).toBe("420 ms");
    expect(formatDurationMs(2500)).toBe("2.5s");
    expect(formatDurationMs(125_000)).toBe("2m 05s");
    expect(formatUptime(45)).toBe("45s");
    expect(formatUptime(3665)).toBe("1h 01m");
  });

  it("maps statuses to semantic CSS variables", () => {
    expect(statusColorVar("completed")).toBe("var(--ok)");
    expect(statusColorVar("running")).toBe("var(--accent)");
    expect(statusColorVar("paused")).toBe("var(--warn)");
    expect(statusColorVar("failed")).toBe("var(--err)");
    expect(statusColorVar("unknown")).toBe("var(--text-2)");
  });

  it("extracts host labels and API error envelopes", () => {
    expect(hostLabel("https://www.youtube.com/watch?v=1")).toBe("youtube.com");
    expect(apiErrorMessage(422, { error: { code: "validation", message: "bad input" } })).toBe(
      "validation: bad input",
    );
    expect(apiErrorMessage(500, undefined)).toBe("Request failed (500)");
  });
});
