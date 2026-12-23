import { describe, expect, it } from "vitest";
import { eventStream, hasToken, setToken } from "./client";

describe("api client token handling", () => {
  it("attaches the bearer token to SSE headers only when set", () => {
    setToken(null);
    expect(hasToken()).toBe(false);
    let stream = eventStream("/api/v1/events");
    expect(stream.headers["Authorization"]).toBeUndefined();

    setToken("tok-123");
    expect(hasToken()).toBe(true);
    stream = eventStream("/api/v1/events");
    expect(stream.headers["Authorization"]).toBe("Bearer tok-123");

    // Last-Event-ID resume passthrough.
    stream = eventStream("/api/v1/jobs/j1/events", "42");
    expect(stream.headers["Last-Event-ID"]).toBe("42");
  });
});