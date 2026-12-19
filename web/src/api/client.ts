import createClient from "openapi-fetch";
import type { paths } from "./schema";

// The bearer token lives in memory only — never in localStorage, never in the
// SPA bundle, never echoed by the server. The serve command prints it once at
// startup; the operator pastes it into the unlock screen, which keeps it for
// the tab's lifetime.
let token: string | null = null;

export function setToken(value: string | null): void {
  token = value;
}

export function hasToken(): boolean {
  return token !== null;
}

export const api = createClient<paths>({ baseUrl: "" });

api.use({
  onRequest({ request }) {
    if (token) {
      request.headers.set("Authorization", `Bearer ${token}`);
    }
    return request;
  },
});

// SSE cannot use openapi-fetch (no streaming body support for headers we need
// plus Last-Event-ID resume): the frontend consumes streams via fetch() with
// the same Authorization header, per the contract's house pattern.
export function eventStream(path: string, lastEventId?: string): {
  url: string;
  headers: Record<string, string>;
} {
  const headers: Record<string, string> = {};
  if (token) headers["Authorization"] = `Bearer ${token}`;
  if (lastEventId) headers["Last-Event-ID"] = lastEventId;
  return { url: path, headers };
}

export type ApiPaths = paths;