import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { api, eventStream, hasToken } from "../api/client";
import type { ViewId } from "../views/views";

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

const THEME_KEY = "pe.theme";
const DENSITY_KEY = "pe.density";

function readStored<T extends string>(key: string, allowed: readonly T[], fallback: T): T {
  try {
    const val = window.localStorage.getItem(key) as T | null;
    if (val && allowed.includes(val)) return val;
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
const theme = ref<ThemeMode>(readStored(THEME_KEY, ["graphite", "light"] as const, "graphite"));
const density = ref<DensityMode>(readStored(DENSITY_KEY, ["compact", "comfortable"] as const, "compact"));
const inspectorOpen = ref<boolean>(typeof window !== "undefined" ? window.innerWidth >= 1024 : true);
const sidebarOpen = ref<boolean>(false);
const cmdOpen = ref<boolean>(false);
const inspectorPortalCount = ref<number>(0);

export function useViewInspector(): void {
  onMounted(() => {
    inspectorPortalCount.value++;
  });
  onBeforeUnmount(() => {
    inspectorPortalCount.value = Math.max(0, inspectorPortalCount.value - 1);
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
const triggerSystemDoctor = ref<number>(0);
const triggerVaultVerify = ref<number>(0);

// Apply theme and density attributes to documentElement immediately and reactively
function syncRootAttrs(): void {
  if (typeof document === "undefined") return;
  document.documentElement.setAttribute("data-theme", theme.value);
  document.documentElement.setAttribute("data-density", density.value);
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

const activeJobsCount = computed(
  () => jobs.value.filter((j) => j.status === "running" || j.status === "queued").length,
);

const degradedSubsystems = computed(() =>
  subsystems.value.filter((s) => s.state !== "ready"),
);

// Loopback-trusted serve reports authRequired=false; token mode keeps using
// the in-memory bearer token from the unlock screen.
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
    // Newest jobs first so newly queued operations surface at top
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
  // Health publishes authRequired, which the other guards depend on.
  await refreshHealth();
  await Promise.all([refreshCapabilities(), refreshJobs(), refreshVaultSummary()]);
}

// Single global SSE stream on /api/v1/events keeps active job counts & status fresh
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

function setView(id: ViewId): void {
  activeView.value = id;
  sidebarOpen.value = false;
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
  activeView.value = "jobs";
  sidebarOpen.value = false;
}

function openCaptureWithUrl(url: string): void {
  prefillCaptureUrl.value = url;
  activeView.value = "capture";
  sidebarOpen.value = false;
}

function openTorrentWithFile(file: File): void {
  pendingTorrentFile.value = file;
  activeView.value = "torrent";
  sidebarOpen.value = false;
}

export function useAppState() {
  return {
    activeView,
    theme,
    density,
    inspectorOpen,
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
    triggerSystemDoctor,
    triggerVaultVerify,
    setView,
    toggleTheme,
    toggleDensity,
    toggleInspector,
    openJobInJobsView,
    openCaptureWithUrl,
    openTorrentWithFile,
    refreshHealth,
    refreshCapabilities,
    refreshJobs,
    refreshVaultSummary,
    refreshShellData,
    startBackgroundSync,
    stopBackgroundSync,
  };
}
