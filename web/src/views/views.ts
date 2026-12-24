export type ViewId =
  | "capture"
  | "activity"
  | "subscriptions"
  | "library"
  | "torrent"
  | "soulseek"
  | "encode"
  | "settings";

export type ActivityTab = "jobs" | "sessions" | "history";
export type SubscriptionsTab = "collections" | "watches";
export type LibraryTab = "downloads" | "vault" | "backups";
export type SettingsTab = "general" | "cookies" | "integrations" | "system";

export type IconName =
  // Views & tabs
  | "capture"
  | "activity"
  | "jobs"
  | "watches"
  | "library"
  | "subscriptions"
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
  | "chevron-up"
  | "chevron-right"
  | "lock"
  | "unlock"
  | "eye"
  | "eye-off"
  | "alert"
  | "info"
  | "maximize"
  | "minimize"
  | "arrow-down"
  | "arrow-down-to-line"
  | "wrap-text"
  | "filter"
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
  | "folder-open"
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
    label: "Workspace",
    items: [
      { id: "capture", label: "Capture", icon: "capture", group: "Workspace" },
      { id: "activity", label: "Activity", icon: "activity", group: "Workspace" },
      { id: "subscriptions", label: "Subscriptions", icon: "subscriptions", group: "Workspace" },
      { id: "library", label: "Library", icon: "library", group: "Workspace" },
    ],
  },
  {
    label: "Sources",
    items: [
      { id: "torrent", label: "Torrent", icon: "torrent", group: "Sources" },
      { id: "soulseek", label: "Soulseek", icon: "soulseek", group: "Sources" },
      { id: "encode", label: "Encode", icon: "encode", group: "Sources" },
    ],
  },
  {
    label: "Configure",
    items: [
      { id: "settings", label: "Settings", icon: "settings", group: "Configure" },
    ],
  },
];

export const VIEWS: ViewMeta[] = NAV_GROUPS.flatMap((g) => g.items);

export function viewMeta(id: ViewId): ViewMeta {
  return VIEWS.find((v) => v.id === id) ?? VIEWS[0];
}
