export type ViewId =
  | "capture"
  | "jobs"
  | "watches"
  | "library"
  | "collections"
  | "history"
  | "sessions"
  | "torrent"
  | "soulseek"
  | "encode"
  | "cookies"
  | "settings"
  | "system";

export type IconName =
  // Views
  | "capture"
  | "jobs"
  | "watches"
  | "library"
  | "collections"
  | "history"
  | "sessions"
  | "torrent"
  | "soulseek"
  | "encode"
  | "cookies"
  | "settings"
  | "system"
  // Shell & chrome
  | "inspector"
  | "command"
  | "search"
  | "sun"
  | "moon"
  | "menu"
  | "close"
  | "chevron-down"
  | "chevron-right"
  | "lock"
  | "unlock"
  | "eye"
  | "eye-off"
  | "alert"
  | "info"
  // Actions & media
  | "copy"
  | "check"
  | "refresh"
  | "plus"
  | "download"
  | "archive"
  | "upload"
  | "save"
  | "play"
  | "pause"
  | "retry"
  | "trash"
  | "ban"
  | "shield"
  | "stethoscope"
  | "update"
  | "wrench"
  | "list"
  | "grid"
  | "rows-compact"
  | "rows-comfortable"
  | "folder"
  | "file"
  | "video"
  | "audio"
  | "image"
  | "arrow-up"
  | "external"
  | "link"
  | "batch"
  | "target"
  | "terminal"
  | "package"
  | "file-json"
  | "hard-drive"
  | "database"
  | "globe"
  | "sliders";

export interface ViewMeta {
  id: ViewId;
  label: string;
  icon: IconName;
  group: string;
}

export interface NavGroup {
  label: string;
  items: ViewMeta[];
}

export const NAV_GROUPS: NavGroup[] = [
  {
    label: "Intake",
    items: [
      { id: "capture", label: "Capture", icon: "capture", group: "Intake" },
      { id: "jobs", label: "Jobs", icon: "jobs", group: "Intake" },
      { id: "watches", label: "Watches", icon: "watches", group: "Intake" },
    ],
  },
  {
    label: "Archive",
    items: [
      { id: "library", label: "Library", icon: "library", group: "Archive" },
      { id: "collections", label: "Collections", icon: "collections", group: "Archive" },
      { id: "history", label: "History", icon: "history", group: "Archive" },
      { id: "sessions", label: "Sessions", icon: "sessions", group: "Archive" },
    ],
  },
  {
    label: "Sources",
    items: [
      { id: "torrent", label: "Torrent", icon: "torrent", group: "Sources" },
      { id: "soulseek", label: "Soulseek", icon: "soulseek", group: "Sources" },
    ],
  },
  {
    label: "Tools",
    items: [
      { id: "encode", label: "Encode", icon: "encode", group: "Tools" },
      { id: "cookies", label: "Cookies", icon: "cookies", group: "Tools" },
    ],
  },
  {
    label: "App",
    items: [
      { id: "settings", label: "Settings", icon: "settings", group: "App" },
      { id: "system", label: "System", icon: "system", group: "App" },
    ],
  },
];

export const VIEWS: ViewMeta[] = NAV_GROUPS.flatMap((g) => g.items);

export function viewMeta(id: ViewId): ViewMeta {
  return VIEWS.find((v) => v.id === id) ?? VIEWS[0];
}
