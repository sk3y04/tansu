// View registry: the milestone plan's view list. Each milestone replaces its
// StubView entries with real views; the registry keeps the nav stable.
export type ViewId =
  | "capture"
  | "jobs"
  | "sessions"
  | "history"
  | "library"
  | "collections"
  | "watches"
  | "torrent"
  | "soulseek"
  | "encode"
  | "settings"
  | "cookies"
  | "system";

export interface ViewMeta {
  id: ViewId;
  label: string;
  milestone: number;
}

export const VIEWS: ViewMeta[] = [
  { id: "capture", label: "Capture", milestone: 2 },
  { id: "jobs", label: "Jobs", milestone: 2 },
  { id: "sessions", label: "Sessions", milestone: 2 },
  { id: "history", label: "History", milestone: 2 },
  { id: "library", label: "Library", milestone: 3 },
  { id: "collections", label: "Collections", milestone: 3 },
  { id: "watches", label: "Watches", milestone: 3 },
  { id: "torrent", label: "Torrent", milestone: 4 },
  { id: "soulseek", label: "Soulseek", milestone: 4 },
  { id: "encode", label: "Encode", milestone: 5 },
  { id: "settings", label: "Settings", milestone: 5 },
  { id: "cookies", label: "Cookies", milestone: 5 },
  { id: "system", label: "System", milestone: 5 },
];