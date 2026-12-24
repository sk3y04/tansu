import { computed, onBeforeUnmount, ref, watch, type Ref } from "vue";
import { api, eventStream, hasToken } from "../api/client";
import type {
  ActivityTab,
  LibraryTab,
  SettingsTab,
  SubscriptionsTab,
  ViewId,
} from "../views/views";

export type ThemeMode = "graphite" | "light";
export type DensityMode = "compact" | "comfortable";

export interface HealthInfo {
  status: string;
  uptimeSeconds: number;
  version: string;
  listenAddr: string;
  authRequired: boolean;
}

export interface ToolCapability {
  name: string;
  required: boolean;
  available: boolean;
}

export interface SubsystemInfo {
  subsystem: string;
  state: string;
  reason?: string;
}

export interface JobArtifact {
  name: string;
  sha256: string;
  bytes: number;
  kind?: string;
}

export interface JobRecord {
  jobId: string;
  status: string;
  session?: string;
  urls: string[];
  stage?: string;
  createdAt?: string;
  finishedAt?: string;
  counts?: { total?: number; done?: number; failed?: number; skipped?: number };
  bytesWritten?: number;
  artifacts?: JobArtifact[];
  warnings?: string[];
  error?: { code?: string; message?: string };
  cookieConsent?: { required?: boolean; domains?: string[] };
}

export interface VaultSummary {
  captureCount: number;
  totalBytes: number;
  truncated: boolean;
}

export interface PendingEncodeSource {
  id: string;
  name: string;
  isDir: boolean;
  bytes?: number;
  mediaKind?: string;
}

const THEME_KEY = "pe.theme";
const DENSITY_KEY = "pe.density";
const INSPECTOR_WIDTH_KEY = "pe.inspector.width";

function readStored<T extends string>(key: string, allowed: readonly T[], fallback: T): T {
  try {
    const val = window.localStorage.getItem(key) as T | null;
    if (val && allowed.includes(val)) return val;
  } catch {
    /* storage unavailable */
  }
  return fallback;
}

function readStoredNumber(key: string, min: number, max: number, fallback: number): number {
  try {
    const raw = window.localStorage.getItem(key);
    if (raw !== null) {
      const n = Number(raw);
      if (Number.isFinite(n) && n >= min && n <= max) return Math.round(n);
    }
  } catch {
    /* storage unavailable */
  }
  return fallback;
}

function writeStored(key: string, value: string): void {
  try {
    window.localStorage.setItem(key, value);
  } catch {
    /* storage unavailable */
  }
}

const activeView = ref<ViewId>("capture");
const activityTab = ref<ActivityTab>("jobs");
const subscriptionsTab = ref<SubscriptionsTab>("collections");
const libraryTab = ref<LibraryTab>("downloads");
const settingsTab = ref<SettingsTab>("general");

const theme = ref<ThemeMode>(readStored(THEME_KEY, ["graphite", "light"] as const, "graphite"));
const density = ref<DensityMode>(readStored(DENSITY_KEY, ["compact", "comfortable"] as const, "comfortable"));
const inspectorOpen = ref<boolean>(typeof window !== "undefined" ? window.innerWidth >= 1120 : true);
const inspectorWidth = ref<number>(readStoredNumber(INSPECTOR_WIDTH_KEY, 300, 520, 360));
const sidebarOpen = ref<boolean>(false);
const cmdOpen = ref<boolean>(false);
const inspectorPortalCount = ref<number>(0);

export function useViewInspector(enabled?: Ref<boolean>): void {
  let registered = false;

  const setRegistered = (next: boolean): void => {
    if (next === registered) return;
    registered = next;
    inspectorPortalCount.value = Math.max(0, inspectorPortalCount.value + (next ? 1 : -1));
  };

  if (enabled) {
    watch(enabled, (val) => setRegistered(Boolean(val)), { immediate: true });
  } else {
    setRegistered(true);
  }

  onBeforeUnmount(() => {
    setRegistered(false);
  });
}

const health = ref<HealthInfo | null>(null);
const serverConnected = ref<boolean>(false);
const tools = ref<ToolCapability[]>([]);
const subsystems = ref<SubsystemInfo[]>([]);
const jobs = ref<JobRecord[]>([]);
const selectedJobId = ref<string | null>(null);
const vaultSummary = ref<VaultSummary | null>(null);

// Cross-view handoff signals (cleared by target view upon consumption)
const prefillCaptureUrl = ref<string | null>(null);
const pendingTorrentFile = ref<File | null>(null);
const pendingTorrentMagnet = ref<string | null>(null);
const pendingEncodeSource = ref<PendingEncodeSource | null>(null);
const triggerSystemDoctor = ref<number>(0);
const triggerVaultVerify = ref<number>(0);

function syncRootAttrs(): void {
  if (typeof document === "undefined") return;
  document.documentElement.setAttribute("data-theme", theme.value);
  document.documentElement.setAttribute("data-density", density.value);
  document.documentElement.style.setProperty("--pe-inspector-w", `${inspectorWidth.value}px`);
}
syncRootAttrs();

watch(theme, (next) => {
  writeStored(THEME_KEY, next);
  syncRootAttrs();
});

watch(density, (next) => {
  writeStored(DENSITY_KEY, next);
  syncRootAttrs();
});

watch(inspectorWidth, (next) => {
  writeStored(INSPECTOR_WIDTH_KEY, String(next));
  syncRootAttrs();
});

const activeJobsCount = computed(
  () => jobs.value.filter((j) => j.status === "running" || j.status === "queued").length,
);

// Optional PostgreSQL FTS falls back cleanly to manifest scans when unset, so
// only report genuinely impaired core subsystems in the global warning bar.
export function isOptionalDatabaseFallback(sub: SubsystemInfo): boolean {
  return sub.subsystem === "database" && /not set|fallback/i.test(sub.reason ?? "");
}

const degradedSubsystems = computed(() =>
  subsystems.value.filter((s) => s.state !== "ready" && !isOptionalDatabaseFallback(s)),
);

function apiAllowed(): boolean {
  return hasToken() || health.value?.authRequired === false;
}

async function refreshHealth(): Promise<boolean> {
  try {
    const { data, response } = await api.GET("/api/v1/health");
    if (!response.ok || !data) {
      serverConnected.value = false;
      return false;
    }
    health.value = data as unknown as HealthInfo;
    serverConnected.value = true;
    return true;
  } catch {
    serverConnected.value = false;
    return false;
  }
}

async function refreshCapabilities(): Promise<boolean> {
  if (!apiAllowed()) return false;
  try {
    const { data, response } = await api.GET("/api/v1/capabilities");
    if (!response.ok || !data) return false;
    const body = data as unknown as {
      tools?: ToolCapability[];
      subsystems?: SubsystemInfo[];
    };
    tools.value = body.tools ?? [];
    subsystems.value = body.subsystems ?? [];
    return true;
  } catch {
    return false;
  }
}

async function refreshJobs(): Promise<void> {
  if (!apiAllowed()) return;
  try {
    const { data, response } = await api.GET("/api/v1/jobs");
    if (!response.ok || !data) return;
    const body = data as unknown as { jobs?: JobRecord[] };
    const list = body.jobs ?? [];
    jobs.value = [...list].sort((a, b) => {
      const ta = a.createdAt ? Date.parse(a.createdAt) : 0;
      const tb = b.createdAt ? Date.parse(b.createdAt) : 0;
      return tb - ta;
    });
    if (selectedJobId.value && !jobs.value.some((j) => j.jobId === selectedJobId.value)) {
      selectedJobId.value = jobs.value[0]?.jobId ?? null;
    } else if (!selectedJobId.value && jobs.value.length > 0) {
      selectedJobId.value = jobs.value[0].jobId;
    }
  } catch {
    /* keep last snapshot */
  }
}

async function refreshVaultSummary(): Promise<void> {
  if (!apiAllowed()) return;
  try {
    const { data, response } = await api.GET("/api/v1/vault", { params: { query: { limit: 1 } } });
    if (!response.ok || !data) return;
    const body = data as unknown as {
      captures?: unknown[];
      totalBytes?: number;
      truncated?: boolean;
    };
    vaultSummary.value = {
      captureCount: body.captures?.length ?? 0,
      totalBytes: body.totalBytes ?? 0,
      truncated: Boolean(body.truncated),
    };
  } catch {
    /* ignore */
  }
}

async function refreshShellData(): Promise<void> {
  await refreshHealth();
  await Promise.all([refreshCapabilities(), refreshJobs(), refreshVaultSummary()]);
}

let globalSseController: AbortController | null = null;
let globalSseTimer: ReturnType<typeof setTimeout> | null = null;
let pollTimer: ReturnType<typeof setInterval> | null = null;
let refreshDebounce: ReturnType<typeof setTimeout> | null = null;
let globalRunning = false;

function scheduleJobRefresh(): void {
  if (refreshDebounce) return;
  refreshDebounce = setTimeout(() => {
    refreshDebounce = null;
    void refreshJobs();
  }, 400);
}

function connectGlobalEvents(): void {
  if (!globalRunning || !apiAllowed()) return;
  if (globalSseController) globalSseController.abort();
  globalSseController = new AbortController();
  const { url, headers } = eventStream("/api/v1/events");
  fetch(url, { headers, signal: globalSseController.signal })
    .then(async (res) => {
      if (!res.ok || !res.body) return;
      serverConnected.value = true;
      const reader = res.body.getReader();
      const decoder = new TextDecoder();
      let buf = "";
      for (;;) {
        const { done, value } = await reader.read();
        if (done) break;
        buf += decoder.decode(value, { stream: true });
        let sep: number;
        while ((sep = buf.indexOf("\n\n")) >= 0) {
          const frame = buf.slice(0, sep);
          buf = buf.slice(sep + 2);
          if (frame.includes("data: ")) {
            scheduleJobRefresh();
          }
        }
      }
    })
    .catch(() => {
      /* abort or reconnect */
    })
    .finally(() => {
      if (globalRunning) {
        globalSseTimer = setTimeout(connectGlobalEvents, 3000);
      }
    });
}

function startBackgroundSync(): void {
  if (globalRunning) return;
  globalRunning = true;
  connectGlobalEvents();
  pollTimer = setInterval(() => {
    void refreshHealth();
    void refreshJobs();
  }, 15_000);
}

function stopBackgroundSync(): void {
  globalRunning = false;
  if (globalSseTimer) clearTimeout(globalSseTimer);
  globalSseTimer = null;
  if (pollTimer) clearInterval(pollTimer);
  pollTimer = null;
  if (refreshDebounce) clearTimeout(refreshDebounce);
  refreshDebounce = null;
  if (globalSseController) globalSseController.abort();
  globalSseController = null;
}

// Hash URL sync so browser Back/Forward and reloads preserve view + sub-tab.
let syncingHash = false;

function hashForCurrentRoute(): string {
  switch (activeView.value) {
    case "activity":
      return `#/activity/${activityTab.value}`;
    case "subscriptions":
      return `#/subscriptions/${subscriptionsTab.value}`;
    case "library":
      return `#/library/${libraryTab.value}`;
    case "settings":
      return `#/settings/${settingsTab.value}`;
    default:
      return `#/${activeView.value}`;
  }
}

function writeHash(): void {
  if (typeof window === "undefined" || syncingHash) return;
  const target = hashForCurrentRoute();
  if (window.location.hash !== target) {
    window.history.pushState(null, "", target);
  }
}

function applyHash(raw: string): void {
  const cleaned = raw.replace(/^#\/?/, "").trim().toLowerCase();
  if (!cleaned) return;
  const [seg1, seg2] = cleaned.split("/");
  syncingHash = true;
  try {
    if (seg1 === "capture") {
      activeView.value = "capture";
    } else if (seg1 === "activity" || seg1 === "jobs" || seg1 === "sessions" || seg1 === "history") {
      activeView.value = "activity";
      const sub = seg1 === "activity" ? seg2 : seg1;
      if (sub === "jobs" || sub === "sessions" || sub === "history") {
        activityTab.value = sub;
      }
    } else if (seg1 === "subscriptions" || seg1 === "collections" || seg1 === "watches") {
      activeView.value = "subscriptions";
      const sub = seg1 === "subscriptions" ? seg2 : seg1;
      if (sub === "collections" || sub === "watches") {
        subscriptionsTab.value = sub;
      }
    } else if (seg1 === "library") {
      activeView.value = "library";
      if (seg2 === "downloads" || seg2 === "vault" || seg2 === "backups") {
        libraryTab.value = seg2;
      }
    } else if (seg1 === "torrent") {
      activeView.value = "torrent";
    } else if (seg1 === "soulseek") {
      activeView.value = "soulseek";
    } else if (seg1 === "encode") {
      activeView.value = "encode";
    } else if (seg1 === "settings" || seg1 === "cookies" || seg1 === "system") {
      activeView.value = "settings";
      const sub = seg1 === "settings" ? seg2 : seg1;
      if (sub === "general" || sub === "cookies" || sub === "integrations" || sub === "system") {
        settingsTab.value = sub;
      }
    }
  } finally {
    syncingHash = false;
  }
}

if (typeof window !== "undefined") {
  applyHash(window.location.hash);
  window.addEventListener("hashchange", () => applyHash(window.location.hash));
  window.addEventListener("popstate", () => applyHash(window.location.hash));
}

function setView(id: ViewId): void {
  activeView.value = id;
  sidebarOpen.value = false;
  writeHash();
}

function setActivityTab(tab: ActivityTab): void {
  activityTab.value = tab;
  if (activeView.value !== "activity") activeView.value = "activity";
  sidebarOpen.value = false;
  writeHash();
}

function setSubscriptionsTab(tab: SubscriptionsTab): void {
  subscriptionsTab.value = tab;
  if (activeView.value !== "subscriptions") activeView.value = "subscriptions";
  sidebarOpen.value = false;
  writeHash();
}

function setLibraryTab(tab: LibraryTab): void {
  libraryTab.value = tab;
  if (activeView.value !== "library") activeView.value = "library";
  sidebarOpen.value = false;
  writeHash();
}

function setSettingsTab(tab: SettingsTab): void {
  settingsTab.value = tab;
  if (activeView.value !== "settings") activeView.value = "settings";
  sidebarOpen.value = false;
  writeHash();
}

function toggleTheme(): void {
  theme.value = theme.value === "graphite" ? "light" : "graphite";
}

function toggleDensity(): void {
  density.value = density.value === "compact" ? "comfortable" : "compact";
}

function toggleInspector(): void {
  inspectorOpen.value = !inspectorOpen.value;
}

function openJobInJobsView(jobId: string): void {
  selectedJobId.value = jobId;
  activityTab.value = "jobs";
  activeView.value = "activity";
  sidebarOpen.value = false;
  writeHash();
}

function openCaptureWithUrl(url: string): void {
  prefillCaptureUrl.value = url;
  activeView.value = "capture";
  sidebarOpen.value = false;
  writeHash();
}

function openTorrentWithFile(file: File): void {
  pendingTorrentFile.value = file;
  activeView.value = "torrent";
  sidebarOpen.value = false;
  writeHash();
}

function openTorrentWithMagnet(magnet: string): void {
  pendingTorrentMagnet.value = magnet;
  activeView.value = "torrent";
  sidebarOpen.value = false;
  writeHash();
}

function openEncodeWithSource(source: PendingEncodeSource): void {
  pendingEncodeSource.value = source;
  activeView.value = "encode";
  sidebarOpen.value = false;
  writeHash();
}

export function useAppState() {
  return {
    activeView,
    activityTab,
    subscriptionsTab,
    libraryTab,
    settingsTab,
    theme,
    density,
    inspectorOpen,
    inspectorWidth,
    inspectorPortalCount,
    sidebarOpen,
    cmdOpen,
    health,
    serverConnected,
    tools,
    subsystems,
    degradedSubsystems,
    jobs,
    activeJobsCount,
    selectedJobId,
    vaultSummary,
    prefillCaptureUrl,
    pendingTorrentFile,
    pendingTorrentMagnet,
    pendingEncodeSource,
    triggerSystemDoctor,
    triggerVaultVerify,
    setView,
    setActivityTab,
    setSubscriptionsTab,
    setLibraryTab,
    setSettingsTab,
    toggleTheme,
    toggleDensity,
    toggleInspector,
    openJobInJobsView,
    openCaptureWithUrl,
    openTorrentWithFile,
    openTorrentWithMagnet,
    openEncodeWithSource,
    refreshHealth,
    refreshCapabilities,
    refreshJobs,
    refreshVaultSummary,
    refreshShellData,
    startBackgroundSync,
    stopBackgroundSync,
  };
}
