<script setup lang="ts">
import { computed, onActivated, onMounted, ref, watch } from "vue";
import { api } from "../api/client";
import PeDialog from "../components/PeDialog.vue";
import PeDock from "../components/PeDock.vue";
import PeEmpty from "../components/PeEmpty.vue";
import PeIcon from "../components/PeIcon.vue";
import PeLogViewer from "../components/PeLogViewer.vue";
import PeQuickCookiesDialog from "../components/PeQuickCookiesDialog.vue";
import PeSelect from "../components/PeSelect.vue";
import PeState from "../components/PeState.vue";
import { useAppState, type JobRecord } from "../composables/useAppState";
import { useCopy } from "../composables/useCopy";
import {
  apiErrorMessage,
  formatBytes,
  formatTimestamp,
  statusColorVar,
  statusLabel,
  statusTagClass,
} from "../composables/useFormat";
import { useJobEvents } from "../composables/useJobEvents";
import { jobEventsToLogLines } from "../composables/useLogFormat";

type ExtractorId = "general" | "twitter" | "reddit" | "instagram" | "album";
type ExtractorOptionValue = string | boolean;

interface ExtractorOptionChoice {
  value: string;
  label: string;
}

interface ExtractorOption {
  key: string;
  label: string;
  type: "select" | "boolean" | "number" | "text";
  help?: string;
  placeholder?: string;
  min?: number;
  max?: number;
  choices?: ExtractorOptionChoice[];
}

interface ExtractorInfo {
  id: ExtractorId;
  label: string;
  summary: string;
  description: string;
  urlPlaceholder: string;
  urlHelp?: string;
  urlExamples?: string[];
  cookieRequirement: "none" | "optional" | "required";
  cookieDomains?: string[];
  cookieNames?: string[];
  cookieHint?: string;
  requiredTools?: string[];
  options: ExtractorOption[];
}

interface StatusLine {
  tone: "ok" | "warn" | "muted";
  text: string;
  needsImport?: boolean;
}

interface ResolvedItem {
  id: string;
  url?: string;
  title?: string;
  author?: string;
  externalId?: string;
  mediaCount?: number;
  selected: boolean;
}

interface ResolvedSource {
  url: string;
  kind: string;
  title?: string;
  extractor?: string;
  itemCount: number;
  items: ResolvedItem[];
}

interface ServerDefaults {
  quality?: string;
  concurrency?: number;
  writeSubs?: boolean;
  subLangs?: string;
  outputLayout?: string;
}

interface CookieSummary {
  total: number;
  domains: { domain: string; count: number; names?: string[] }[];
}

interface FileEntry {
  id: string;
  name: string;
  isDir: boolean;
  bytes?: number;
  mediaKind?: string;
}

interface FolderCrumb {
  id: string;
  name: string;
}

interface FileRoot {
  id: string;
  label: string;
  default?: boolean;
}

interface DownloadFolder {
  rootId: string;
  rootLabel: string;
  id: string;
  stack: FolderCrumb[];
}

const STAGES = ["resolve", "collect", "process", "package", "complete"] as const;

const {
  activeView,
  jobs,
  selectedJobId,
  tools,
  prefillCaptureUrl,
  refreshJobs,
  refreshVaultSummary,
  openJobInJobsView,
  openTorrentWithFile,
  openTorrentWithMagnet,
  setLibraryTab,
  setSettingsTab,
} = useAppState();

const { copiedKey, copy } = useCopy();
const isActive = computed(() => activeView.value === "capture");

// Intake form state (preserved across view switches via KeepAlive)
const urlInput = ref("");
const batchMode = ref(false);
const dragDepth = ref(0);
const dragActive = computed(() => dragDepth.value > 0);
const torrentInputRef = ref<HTMLInputElement | null>(null);
const advancedOpen = ref(false);

// Extractor catalog and per-extractor options
const extractors = ref<ExtractorInfo[]>([]);
const extractorsError = ref("");
const extractorMode = ref<ExtractorId>("general");
const optionValues = ref<Record<string, ExtractorOptionValue>>({
  quality: "",
  maxItems: "",
  audioOnly: false,
  includePosts: false,
});

// Active server defaults and cookie jar summary
const serverDefaults = ref<ServerDefaults | null>(null);
const cookieSummary = ref<CookieSummary | null>(null);
const quickCookiesOpen = ref(false);

// Capture rules
const captureMode = ref<"job" | "archive">("job");
const sessionName = ref("");

// Destination folder for download jobs
const fileRoots = ref<FileRoot[]>([]);
const downloadFolder = ref<DownloadFolder>({
  rootId: "",
  rootLabel: "Downloads",
  id: "",
  stack: [],
});
const folderDialogOpen = ref(false);
const folderRootId = ref("");
const folderRootLabel = ref("Downloads");
const folderStack = ref<FolderCrumb[]>([]);
const folderEntries = ref<FileEntry[]>([]);
const folderLoading = ref(false);
const folderLoadError = ref("");
const folderActionError = ref("");
const newFolderName = ref("");
const creatingFolder = ref(false);

// Resolve state
const resolving = ref(false);
const resolveError = ref("");
const resolved = ref<ResolvedSource | null>(null);

// Submit state
const submitting = ref(false);
const submitError = ref("");
const submittedBanner = ref<{
  kind: "job" | "archive";
  id: string;
  count: number;
  label: string;
} | null>(null);

// In-place job dock state
const dockTab = ref<"output" | "artifacts" | "manifest">("output");
const actingJobId = ref<string | null>(null);
const jobActionError = ref("");
const cookieConsentJob = ref<JobRecord | null>(null);
const cookieConsentFile = ref("");
const confirmingCookie = ref(false);

// Live SSE tracking for archive/url tasks
const archiveTaskId = ref<string | null>(null);
const { events: archiveEvents, ended: archiveEnded } = useJobEvents(archiveTaskId);

const archiveStatus = computed(() => {
  if (!archiveTaskId.value) return null;
  const evs = archiveEvents.value;
  const last = evs[evs.length - 1];
  const stageEv = [...evs].reverse().find((e) => e.stage);
  const summaryEv = [...evs].reverse().find((e) => e.kind === "summary");
  return {
    stage: stageEv?.stage ?? last?.stage ?? "",
    done: archiveEnded.value,
    state: summaryEv?.state ?? (archiveEnded.value ? "completed" : "running"),
    error: summaryEv?.error?.message ?? "",
  };
});

watch(archiveEnded, (done) => {
  if (done) void refreshVaultSummary();
});

// Live SSE tracking for selected recent job in the bottom dock
const selectedJob = computed<JobRecord | null>(() => {
  if (selectedJobId.value) {
    const match = jobs.value.find((j) => j.jobId === selectedJobId.value);
    if (match) return match;
  }
  return jobs.value[0] ?? null;
});

const liveDockJobId = computed<string | null>(() =>
  isActive.value ? (selectedJob.value?.jobId ?? null) : null,
);
const { events: jobEvents, connected: jobSseConnected, ended: jobSseEnded } = useJobEvents(liveDockJobId);

watch(
  () => jobEvents.value.length,
  () => {
    const last = jobEvents.value[jobEvents.value.length - 1];
    if (!last) return;
    if (last.kind === "summary" || last.kind === "cookie_consent" || last.kind === "stage_changed") {
      void refreshJobs();
    }
  },
);

const jobLogLines = computed(() =>
  jobEventsToLogLines(jobEvents.value, selectedJob.value?.warnings, selectedJob.value?.error),
);

const liveByteProgress = computed(() => {
  let written = 0;
  let total = 0;
  for (const ev of jobEvents.value) {
    if (typeof ev.written === "number" && ev.written > written) written = ev.written;
    if (typeof ev.total === "number" && ev.total > total) total = ev.total;
  }
  return { written, total };
});

function bytesForJob(j: JobRecord): number {
  const base = j.bytesWritten ?? 0;
  if (selectedJob.value?.jobId === j.jobId && liveByteProgress.value.written > base) {
    return liveByteProgress.value.written;
  }
  return base;
}

function progressPercent(j: JobRecord): number {
  if (j.status === "completed") return 100;
  const total = j.counts?.total ?? j.urls.length;
  const done = (j.counts?.done ?? 0) + (j.counts?.skipped ?? 0);
  if (selectedJob.value?.jobId === j.jobId && j.status === "running" && liveByteProgress.value.total > 0) {
    const pct = Math.round((liveByteProgress.value.written / liveByteProgress.value.total) * 100);
    return Math.min(100, Math.max(0, pct));
  }
  if (total > 0) return Math.min(100, Math.max(0, Math.round((done / total) * 100)));
  return 0;
}

function stageIndex(stage?: string): number {
  const idx = STAGES.indexOf((stage ?? "") as (typeof STAGES)[number]);
  return idx < 0 ? -1 : idx;
}

function jobStatusText(j: JobRecord): string {
  if (j.cookieConsent?.required) return "Consent needed";
  return statusLabel(j.status);
}

function jobStatusColor(j: JobRecord): string {
  if (j.cookieConsent?.required) return "var(--warn)";
  return statusColorVar(j.status);
}

function jobStatusTag(j: JobRecord): string {
  if (j.cookieConsent?.required) return "pe-tag pe-tag--warn";
  return statusTagClass(j.status);
}

// URL & extractor detection
const parsedUrls = computed(() =>
  urlInput.value
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter(Boolean),
);

const isMagnet = computed(
  () => parsedUrls.value.length === 1 && parsedUrls.value[0].toLowerCase().startsWith("magnet:"),
);

function hostMatches(host: string, domain: string): boolean {
  return host === domain || host.endsWith("." + domain);
}

function classifyUrlForUi(raw: string): ExtractorId | null {
  const trimmed = raw.trim();
  if (!trimmed) return null;
  if (/^x:#/i.test(trimmed) || trimmed.startsWith("#")) return "twitter";
  let host = "";
  try {
    host = new URL(trimmed).hostname.toLowerCase();
  } catch {
    return null;
  }
  if (hostMatches(host, "x.com") || hostMatches(host, "twitter.com")) return "twitter";
  if (hostMatches(host, "reddit.com")) return "reddit";
  if (hostMatches(host, "instagram.com")) return "instagram";
  return null;
}

const detectedExtractorId = computed<ExtractorId | null>(() => {
  if (parsedUrls.value.length === 0) return null;
  const first = classifyUrlForUi(parsedUrls.value[0]);
  if (!first) return null;
  if (parsedUrls.value.every((u) => classifyUrlForUi(u) === first)) {
    return first;
  }
  return null;
});

// When extractorMode is "general" (Auto), seamlessly surface the detected native
// extractor's options and cookie status without forcing the user to click a tab.
const effectiveExtractorId = computed<ExtractorId>(() => {
  if (extractorMode.value !== "general") return extractorMode.value;
  return detectedExtractorId.value ?? "general";
});

const selectedExtractor = computed(
  () => extractors.value.find((e) => e.id === effectiveExtractorId.value) ?? extractors.value[0] ?? null,
);

const extractorSelectOptions = computed<{ value: ExtractorId; label: string }[]>(() =>
  extractors.value.map((e) => {
    if (e.id === "general") {
      const detected = detectedExtractorId.value
        ? extractors.value.find((item) => item.id === detectedExtractorId.value)
        : null;
      return {
        value: e.id,
        label: detected ? `Auto (${detected.label})` : "Auto (General)",
      };
    }
    return { value: e.id, label: e.label };
  }),
);

const extractorSelectValue = computed<ExtractorId>({
  get: () => extractorMode.value,
  set: (id) => selectExtractor(id),
});

function selectExtractor(id: ExtractorId): void {
  if (extractorMode.value === id) return;
  extractorMode.value = id;
  resolved.value = null;
  resolveError.value = "";
  submitError.value = "";
}

const activeOptionKeys = computed(
  () => new Set(selectedExtractor.value?.options.map((o) => o.key) ?? []),
);

function optionValue(key: string): string {
  const value = optionValues.value[key];
  return typeof value === "string" ? value : "";
}

function boolOption(key: string): boolean {
  return Boolean(optionValues.value[key]);
}

function setOption(key: string, value: ExtractorOptionValue): void {
  optionValues.value[key] = value;
}

function onOptionInput(key: string, event: Event): void {
  setOption(key, (event.target as HTMLInputElement).value);
}

function onOptionCheck(key: string, event: Event): void {
  setOption(key, (event.target as HTMLInputElement).checked);
}

function choicesFor(opt: ExtractorOption): ExtractorOptionChoice[] {
  return (opt.choices ?? []).map((choice) => {
    if (opt.key === "quality" && choice.value === "") {
      return { ...choice, label: `Default (${serverDefaults.value?.quality || "best"})` };
    }
    return choice;
  });
}

function cookieDomainMatches(cookieDomain: string, scope: string): boolean {
  const cookie = cookieDomain.toLowerCase().replace(/^\./, "");
  const target = scope.toLowerCase().replace(/^\./, "");
  return cookie === target || cookie.endsWith("." + target) || target.endsWith("." + cookie);
}

const cookieStatus = computed<StatusLine | null>(() => {
  const ext = selectedExtractor.value;
  if (!ext || ext.cookieRequirement === "none") return null;
  const domains = ext.cookieDomains ?? [];
  const matching = (cookieSummary.value?.domains ?? []).filter((entry) =>
    domains.some((scope) => cookieDomainMatches(entry.domain, scope)),
  );
  if (!ext.cookieNames?.length) {
    if (matching.length > 0) {
      return { tone: "ok", text: `${ext.label} cookies available` };
    }
    return {
      tone: "muted",
      text: ext.cookieHint || `${ext.label} cookies are optional`,
      needsImport: true,
    };
  }
  const present = new Set<string>();
  for (const entry of matching) {
    for (const name of entry.names ?? []) {
      present.add(name.toLowerCase());
    }
  }
  const missing = ext.cookieNames.filter((name) => !present.has(name.toLowerCase()));
  if (missing.length === 0) {
    return { tone: "ok", text: `${ext.label} cookies ready` };
  }
  if (ext.cookieRequirement === "required") {
    return {
      tone: "warn",
      text: `${ext.label} needs cookie${missing.length > 1 ? "s" : ""}: ${missing.join(", ")}`,
      needsImport: true,
    };
  }
  return {
    tone: "muted",
    text: ext.cookieHint || "Cookies optional",
    needsImport: true,
  };
});

const missingTools = computed<string[]>(() => {
  const required = selectedExtractor.value?.requiredTools ?? [];
  if (required.length === 0 || tools.value.length === 0) return [];
  const available = new Map(tools.value.map((tool) => [tool.name, tool.available]));
  return required.filter((name) => available.get(name) === false);
});

const urlExtractorIssue = computed(() => {
  if (extractorMode.value === "general" || parsedUrls.value.length === 0) return "";
  const ext = extractors.value.find((e) => e.id === extractorMode.value);
  if (!ext) return "";
  for (const raw of parsedUrls.value) {
    if (ext.id === "album") {
      if (!/^https?:\/\//i.test(raw)) {
        return "Album capture expects an http(s) album URL.";
      }
      continue;
    }
    if (classifyUrlForUi(raw) !== ext.id) {
      return `URL doesn't match the forced ${ext.label} extractor.`;
    }
  }
  return "";
});

// Destination folder helpers
const downloadFolderLabel = computed(() => {
  const root = downloadFolder.value.rootLabel || "Downloads";
  const names = downloadFolder.value.stack.map((crumb) => crumb.name);
  return names.length > 0 ? `${root} / ${names.join(" / ")}` : root;
});

const currentFolderId = computed(
  () => folderStack.value[folderStack.value.length - 1]?.id ?? "",
);

function defaultRoot(): FileRoot {
  return fileRoots.value.find((root) => root.default) ?? fileRoots.value[0] ?? {
    id: "downloads",
    label: "Downloads",
    default: true,
  };
}

function selectedFolderId(): string | undefined {
  if (downloadFolder.value.id) return downloadFolder.value.id;
  if (downloadFolder.value.rootId && downloadFolder.value.rootId !== defaultRoot().id) {
    return downloadFolder.value.rootId;
  }
  return undefined;
}

async function loadFileRoots(): Promise<void> {
  const { data, response } = await api.GET("/api/v1/files/roots");
  if (!response.ok || !data) return;
  const roots = (data as unknown as { roots?: FileRoot[] }).roots ?? [];
  if (roots.length === 0) return;
  fileRoots.value = roots;
  if (!downloadFolder.value.rootId) {
    const def = defaultRoot();
    downloadFolder.value = {
      rootId: def.id,
      rootLabel: def.label,
      id: "",
      stack: [],
    };
  }
}

async function loadFolderEntries(rootId?: string, dirId?: string): Promise<void> {
  folderLoading.value = true;
  folderLoadError.value = "";
  folderActionError.value = "";
  const query: { root?: string; dir?: string } = {};
  if (rootId) query.root = rootId;
  if (dirId) query.dir = dirId;
  const { data, error, response } = await api.GET("/api/v1/files", {
    params: rootId || dirId ? { query } : undefined,
  });
  folderLoading.value = false;
  if (!response.ok || !data) {
    folderEntries.value = [];
    folderLoadError.value = apiErrorMessage(
      response.status,
      error,
      `Could not list folders (${response.status})`,
    );
    return;
  }
  const body = data as unknown as { entries?: FileEntry[] };
  folderEntries.value = (body.entries ?? []).filter((entry) => entry.isDir);
}

async function openFolderPicker(): Promise<void> {
  folderLoadError.value = "";
  folderActionError.value = "";
  if (fileRoots.value.length === 0) await loadFileRoots();
  const roots = fileRoots.value.length > 0 ? fileRoots.value : [defaultRoot()];
  const selectedRoot = roots.find((root) => root.id === downloadFolder.value.rootId) ?? defaultRoot();
  folderRootId.value = selectedRoot.id;
  folderRootLabel.value = selectedRoot.label;
  folderStack.value =
    downloadFolder.value.rootId === selectedRoot.id
      ? downloadFolder.value.stack.map((crumb) => ({ ...crumb }))
      : [];
  newFolderName.value = "";
  folderDialogOpen.value = true;
  await loadFolderEntries(folderRootId.value || undefined, currentFolderId.value || undefined);
}

function selectRoot(root: FileRoot): void {
  folderRootId.value = root.id;
  folderRootLabel.value = root.label;
  folderStack.value = [];
  newFolderName.value = "";
  void loadFolderEntries(root.id);
}

function enterFolder(entry: FileEntry): void {
  folderStack.value = [...folderStack.value, { id: entry.id, name: entry.name }];
  newFolderName.value = "";
  void loadFolderEntries(folderRootId.value || undefined, entry.id);
}

function folderGoUp(): void {
  if (folderStack.value.length === 0) return;
  folderStack.value = folderStack.value.slice(0, -1);
  newFolderName.value = "";
  void loadFolderEntries(folderRootId.value || undefined, currentFolderId.value || undefined);
}

function folderGoTo(index: number): void {
  folderStack.value = index < 0 ? [] : folderStack.value.slice(0, index + 1);
  newFolderName.value = "";
  void loadFolderEntries(folderRootId.value || undefined, currentFolderId.value || undefined);
}

async function createFolder(): Promise<void> {
  const name = newFolderName.value.trim();
  if (!name || creatingFolder.value) return;
  creatingFolder.value = true;
  folderActionError.value = "";
  const body: { parent?: string; name: string } = { name };
  const parent = currentFolderId.value || folderRootId.value;
  if (parent) body.parent = parent;
  const { data, error, response } = await api.POST("/api/v1/files/folders", { body });
  creatingFolder.value = false;
  if (!response.ok || !data) {
    folderActionError.value = apiErrorMessage(
      response.status,
      error,
      `Could not create folder (${response.status})`,
    );
    return;
  }
  const created = data as unknown as FileEntry;
  folderStack.value = [...folderStack.value, { id: created.id, name: created.name }];
  newFolderName.value = "";
  void loadFolderEntries(folderRootId.value || undefined, created.id);
}

function chooseFolder(): void {
  downloadFolder.value = {
    rootId: folderRootId.value || defaultRoot().id,
    rootLabel: folderRootLabel.value || defaultRoot().label,
    id: currentFolderId.value,
    stack: folderStack.value.map((crumb) => ({ ...crumb })),
  };
  folderDialogOpen.value = false;
}

// Loading metadata
async function loadExtractors(): Promise<void> {
  extractorsError.value = "";
  const { data, error, response } = await api.GET("/api/v1/extractors");
  if (!response.ok || !data) {
    extractorsError.value = apiErrorMessage(
      response.status,
      error,
      `Could not load extractors (${response.status})`,
    );
    return;
  }
  const list = (data as unknown as { extractors?: ExtractorInfo[] }).extractors ?? [];
  extractors.value = list;
  if (!list.some((ext) => ext.id === extractorMode.value) && list.length > 0) {
    extractorMode.value = list[0].id;
  }
}

async function refreshDefaultsAndCookies(): Promise<void> {
  const [settingsRes, cookiesRes] = await Promise.all([
    api.GET("/api/v1/settings"),
    api.GET("/api/v1/cookies"),
    loadFileRoots(),
  ]);
  if (settingsRes.response.ok && settingsRes.data) {
    serverDefaults.value = settingsRes.data as unknown as ServerDefaults;
  }
  if (cookiesRes.response.ok && cookiesRes.data) {
    cookieSummary.value = cookiesRes.data as unknown as CookieSummary;
  }
}

function consumePrefill(): void {
  if (prefillCaptureUrl.value) {
    urlInput.value = prefillCaptureUrl.value;
    batchMode.value = prefillCaptureUrl.value.includes("\n");
    prefillCaptureUrl.value = null;
  }
}

onMounted(() => {
  consumePrefill();
  void refreshJobs();
  void loadExtractors();
  void refreshDefaultsAndCookies();
});

onActivated(() => {
  consumePrefill();
  void refreshJobs();
  void refreshDefaultsAndCookies();
});

watch(prefillCaptureUrl, (next) => {
  if (next) consumePrefill();
});

// Resolve & submit logic
const canResolve = computed(
  () =>
    parsedUrls.value.length === 1 &&
    !isMagnet.value &&
    Boolean(selectedExtractor.value) &&
    !urlExtractorIssue.value &&
    !resolving.value &&
    !submitting.value,
);

const selectedResolvedItems = computed(() =>
  resolved.value ? resolved.value.items.filter((it) => it.selected) : [],
);

const allResolvedSelected = computed(() =>
  Boolean(
    resolved.value &&
      resolved.value.items.length > 0 &&
      resolved.value.items.every((it) => it.selected),
  ),
);

const canSubmit = computed(() => {
  if (submitting.value || isMagnet.value || !selectedExtractor.value || urlExtractorIssue.value) {
    return false;
  }
  if (resolved.value && resolved.value.items.length > 0) {
    return selectedResolvedItems.value.length > 0;
  }
  if (captureMode.value === "archive") {
    return parsedUrls.value.length === 1;
  }
  return parsedUrls.value.length > 0;
});

const resolvedExtractorLabel = computed(() => {
  const raw = resolved.value?.extractor;
  if (!raw) return "";
  const normalized = raw.toLowerCase();
  const match = extractors.value.find(
    (ext) => ext.id === normalized || ext.label.toLowerCase() === normalized,
  );
  return match?.label ?? raw;
});

function handlePaste(e: ClipboardEvent): void {
  const text = e.clipboardData?.getData("text") ?? "";
  if (text.includes("\n") && !batchMode.value) {
    batchMode.value = true;
  }
}

function toggleAllResolved(): void {
  if (!resolved.value) return;
  const next = !allResolvedSelected.value;
  resolved.value.items.forEach((it) => {
    it.selected = next;
  });
}

function toggleResolvedItem(id: string): void {
  if (!resolved.value) return;
  const target = resolved.value.items.find((it) => it.id === id);
  if (target) target.selected = !target.selected;
}

function clearResolved(): void {
  resolved.value = null;
  resolveError.value = "";
}

function parsedLimit(): number | undefined {
  const trimmed = optionValue("maxItems").trim();
  if (!trimmed) return undefined;
  const n = Number(trimmed);
  return Number.isFinite(n) && n > 0 ? Math.floor(n) : undefined;
}

async function doResolve(): Promise<void> {
  if (!canResolve.value) return;
  const targetUrl = parsedUrls.value[0];
  resolving.value = true;
  resolveError.value = "";
  submitError.value = "";
  resolved.value = null;

  const limit = activeOptionKeys.value.has("maxItems") ? parsedLimit() : undefined;
  const body: {
    url: string;
    limit?: number;
    extractor?: ExtractorId;
    includePosts?: boolean;
  } = { url: targetUrl, extractor: effectiveExtractorId.value };
  if (limit) body.limit = limit;
  if (activeOptionKeys.value.has("includePosts") && boolOption("includePosts")) {
    body.includePosts = true;
  }
  const { data, error, response } = await api.POST("/api/v1/resolve", { body });
  resolving.value = false;

  if (!response.ok || !data) {
    resolveError.value = apiErrorMessage(response.status, error, `Preview failed (${response.status})`);
    return;
  }

  const raw = data as unknown as {
    url?: string;
    kind?: string;
    title?: string;
    extractor?: string;
    itemCount?: number;
    items?: Record<string, unknown>[];
  };

  const items: ResolvedItem[] = (raw.items ?? []).map((it, idx) => ({
    id: String(it.externalId ?? it.url ?? `item-${idx}`),
    url: typeof it.url === "string" ? it.url : undefined,
    title: typeof it.title === "string" ? it.title : undefined,
    author: typeof it.author === "string" ? it.author : undefined,
    externalId: typeof it.externalId === "string" ? it.externalId : undefined,
    mediaCount: typeof it.mediaCount === "number" ? it.mediaCount : undefined,
    selected: true,
  }));

  resolved.value = {
    url: raw.url ?? targetUrl,
    kind: raw.kind ?? "unknown",
    title: raw.title,
    extractor: raw.extractor,
    itemCount: raw.itemCount ?? items.length,
    items,
  };
}

function buildSubmissionUrls(): string[] {
  if (resolved.value && resolved.value.items.length > 0) {
    const selected = selectedResolvedItems.value;
    const itemUrls = Array.from(
      new Set(selected.map((it) => it.url).filter((u): u is string => Boolean(u))),
    );
    if (itemUrls.length > 0) return itemUrls;
    return [resolved.value.url];
  }
  return parsedUrls.value;
}

function applyExtractorOptions(body: {
  quality?: "best" | "1080" | "720" | "480";
  audioOnly?: boolean;
  maxItems?: number;
  includePosts?: boolean;
}): void {
  const keys = activeOptionKeys.value;
  if (keys.has("quality")) {
    const quality = optionValue("quality");
    if (quality === "best" || quality === "1080" || quality === "720" || quality === "480") {
      body.quality = quality;
    }
  }
  if (keys.has("audioOnly") && boolOption("audioOnly")) body.audioOnly = true;
  if (keys.has("maxItems")) {
    const limit = parsedLimit();
    if (limit) body.maxItems = limit;
  }
  if (keys.has("includePosts") && boolOption("includePosts")) body.includePosts = true;
}

async function doSubmit(): Promise<void> {
  if (!canSubmit.value) return;
  submitError.value = "";
  resolveError.value = "";
  submittedBanner.value = null;
  archiveTaskId.value = null;
  submitting.value = true;

  if (captureMode.value === "archive") {
    const targetUrl = resolved.value?.url ?? parsedUrls.value[0];
    const body: {
      url: string;
      quality?: "best" | "1080" | "720" | "480";
      audioOnly?: boolean;
      extractor?: ExtractorId;
      maxItems?: number;
      includePosts?: boolean;
    } = { url: targetUrl, extractor: effectiveExtractorId.value };
    applyExtractorOptions(body);

    const { data, error, response } = await api.POST("/api/v1/archive/url", { body });
    submitting.value = false;
    if (!response.ok || !data) {
      submitError.value = apiErrorMessage(response.status, error, `Archive failed (${response.status})`);
      return;
    }
    const refDto = data as unknown as { jobId?: string };
    const id = refDto.jobId ?? "";
    archiveTaskId.value = id || null;
    submittedBanner.value = {
      kind: "archive",
      id,
      count: 1,
      label: resolved.value?.title || targetUrl,
    };
    return;
  }

  const urls = buildSubmissionUrls();
  const body: {
    urls: string[];
    session?: string;
    quality?: "best" | "1080" | "720" | "480";
    audioOnly?: boolean;
    maxItems?: number;
    extractor?: ExtractorId;
    includePosts?: boolean;
    folderId?: string;
  } = { urls, extractor: effectiveExtractorId.value };

  if (sessionName.value.trim()) body.session = sessionName.value.trim();
  const folderId = selectedFolderId();
  if (folderId) body.folderId = folderId;
  applyExtractorOptions(body);

  const { data, error, response } = await api.POST("/api/v1/jobs", { body });
  submitting.value = false;

  if (!response.ok || !data) {
    submitError.value = apiErrorMessage(response.status, error, `Download failed (${response.status})`);
    return;
  }

  const refDto = data as unknown as { jobId?: string };
  const id = refDto.jobId ?? "";
  submittedBanner.value = {
    kind: "job",
    id,
    count: urls.length,
    label: resolved.value?.title || urls[0],
  };
  resolved.value = null;
  if (id) {
    selectedJobId.value = id;
    dockTab.value = "output";
  }
  await refreshJobs();
}

// Job actions directly in Capture without switching views
async function cancelJob(j: JobRecord): Promise<void> {
  actingJobId.value = j.jobId;
  jobActionError.value = "";
  const { error, response } = await api.POST("/api/v1/jobs/{id}/cancel", {
    params: { path: { id: j.jobId } },
  });
  actingJobId.value = null;
  if (!response.ok) {
    jobActionError.value = apiErrorMessage(response.status, error, `Cancel failed (${response.status})`);
  }
  await refreshJobs();
}

async function retrySessionFailed(j: JobRecord): Promise<void> {
  if (!j.session) return;
  actingJobId.value = j.jobId;
  jobActionError.value = "";
  const { data, error, response } = await api.POST("/api/v1/sessions/{name}/retry-failed", {
    params: { path: { name: j.session } },
  });
  actingJobId.value = null;
  if (!response.ok) {
    jobActionError.value = apiErrorMessage(response.status, error, `Retry failed (${response.status})`);
    return;
  }
  const refDto = data as unknown as { jobId?: string } | undefined;
  await refreshJobs();
  if (refDto?.jobId) selectedJobId.value = refDto.jobId;
}

function openCookieConsent(j: JobRecord): void {
  cookieConsentJob.value = j;
  cookieConsentFile.value = "";
  jobActionError.value = "";
}

async function submitCookieConsent(): Promise<void> {
  if (!cookieConsentJob.value) return;
  confirmingCookie.value = true;
  jobActionError.value = "";
  const body = cookieConsentFile.value.trim() ? { cookiesFile: cookieConsentFile.value.trim() } : {};
  const { error, response } = await api.POST("/api/v1/jobs/{id}/confirm-cookie", {
    params: { path: { id: cookieConsentJob.value.jobId } },
    body: body as never,
  });
  confirmingCookie.value = false;
  if (!response.ok) {
    jobActionError.value = apiErrorMessage(response.status, error, `Cookie consent failed (${response.status})`);
    return;
  }
  cookieConsentJob.value = null;
  await refreshJobs();
}

// Drag-and-drop .torrent overlay (only visible when actively dragging a file)
function onDragEnter(e: DragEvent): void {
  if (e.dataTransfer?.types?.includes("Files")) {
    dragDepth.value++;
  }
}

function onDragLeave(): void {
  dragDepth.value = Math.max(0, dragDepth.value - 1);
}

function onDropFile(e: DragEvent): void {
  dragDepth.value = 0;
  const file = e.dataTransfer?.files?.[0];
  if (!file) return;
  if (file.name.toLowerCase().endsWith(".torrent")) {
    openTorrentWithFile(file);
    return;
  }
  resolveError.value = "Drop a .torrent file to inspect it in Torrent, or paste media URLs above.";
}

function handleTorrentPick(e: Event): void {
  const input = e.target as HTMLInputElement;
  const file = input.files?.[0];
  input.value = "";
  if (file) openTorrentWithFile(file);
}

function handOffMagnet(): void {
  if (!isMagnet.value) return;
  const magnet = parsedUrls.value[0];
  urlInput.value = "";
  openTorrentWithMagnet(magnet);
}

function formatJobSource(urls: string[]): string {
  if (!urls.length) return "—";
  if (urls.length === 1) return urls[0];
  return `${urls[0]} (+${urls.length - 1})`;
}

function statusToneColor(tone: StatusLine["tone"]): string {
  if (tone === "ok") return "var(--ok)";
  if (tone === "warn") return "var(--warn)";
  return "var(--text-3)";
}
</script>

<template>
  <div
    class="cap-root"
    @dragenter.prevent="onDragEnter"
    @dragover.prevent
    @dragleave="onDragLeave"
    @drop.prevent="onDropFile"
  >
    <Teleport
      v-if="isActive"
      to="#pe-toolbar-controls"
    >
      <input
        ref="torrentInputRef"
        type="file"
        accept=".torrent"
        class="pe-sr-only"
        aria-label="Choose .torrent file"
        @change="handleTorrentPick"
      >
      <button
        type="button"
        class="pe-btn-secondary pe-btn-sm"
        title="Inspect a local .torrent file"
        @click="torrentInputRef?.click()"
      >
        <PeIcon
          name="torrent"
          :size="13"
        />
        <span>Open .torrent</span>
      </button>
    </Teleport>

    <div
      v-if="dragActive"
      class="cap-drop-overlay"
    >
      <div class="cap-drop-overlay-inner">
        <PeIcon
          name="torrent"
          :size="20"
        />
        <span>Drop .torrent file to inspect and queue in Torrent</span>
      </div>
    </div>

    <!-- Unified Intake Composer -->
    <div class="cap-composer">
      <div class="cap-intake-row">
        <textarea
          v-if="batchMode"
          v-model="urlInput"
          class="pe-input pe-mono cap-textarea"
          rows="3"
          aria-label="URL to capture"
          placeholder="Paste one URL per line..."
        />
        <input
          v-else
          v-model="urlInput"
          class="pe-input pe-mono cap-url-input"
          type="text"
          inputmode="url"
          autocomplete="off"
          aria-label="URL to capture"
          :placeholder="selectedExtractor?.urlPlaceholder || 'Paste any URL, #hashtag, or magnet link...'"
          @paste="handlePaste"
          @keydown.enter="canSubmit ? doSubmit() : undefined"
        >

        <div class="cap-intake-actions">
          <button
            v-if="isMagnet"
            type="button"
            class="pe-btn-primary"
            @click="handOffMagnet"
          >
            <PeIcon
              name="torrent"
              :size="14"
            />
            <span>Inspect in Torrent</span>
          </button>
          <template v-else>
            <button
              type="button"
              class="pe-btn-secondary"
              :disabled="!canResolve"
              title="Resolve source and preview individual items before downloading"
              @click="doResolve"
            >
              <PeIcon
                name="search"
                :size="14"
              />
              <span>{{ resolving ? "Previewing..." : "Preview" }}</span>
            </button>
            <button
              type="button"
              class="pe-btn-primary"
              :disabled="!canSubmit"
              @click="doSubmit"
            >
              <PeIcon
                :name="captureMode === 'archive' ? 'archive' : 'download'"
                :size="14"
              />
              <span>
                {{
                  submitting
                    ? "Starting..."
                    : captureMode === "archive"
                      ? "Archive"
                      : resolved && resolved.items.length > 0
                        ? `Download (${selectedResolvedItems.length})`
                        : "Download"
                }}
              </span>
            </button>
          </template>

          <div
            class="pe-seg-group cap-mode-seg"
            role="group"
            aria-label="Input mode"
          >
            <button
              type="button"
              :class="['pe-seg-btn', { 'pe-seg-btn--active': !batchMode }]"
              @click="batchMode = false"
            >
              <PeIcon
                name="link"
                :size="12"
              />
              <span>Single</span>
            </button>
            <button
              type="button"
              :class="['pe-seg-btn', { 'pe-seg-btn--active': batchMode }]"
              @click="batchMode = true"
            >
              <PeIcon
                name="batch"
                :size="12"
              />
              <span>Batch</span>
            </button>
          </div>
        </div>
      </div>

      <!-- Inline Options Bar (always visible, never split into a hidden sidebar) -->
      <div class="cap-options-row">
        <div
          class="pe-seg-group"
          role="group"
          aria-label="Capture operation"
        >
          <button
            type="button"
            :class="['pe-seg-btn', { 'pe-seg-btn--active': captureMode === 'job' }]"
            @click="captureMode = 'job'"
          >
            <PeIcon
              name="folder"
              :size="12"
            />
            <span>Files</span>
          </button>
          <button
            type="button"
            :class="['pe-seg-btn', { 'pe-seg-btn--active': captureMode === 'archive' }]"
            @click="captureMode = 'archive'"
          >
            <PeIcon
              name="archive"
              :size="12"
            />
            <span>Vault</span>
          </button>
        </div>

        <button
          v-if="captureMode === 'job'"
          type="button"
          class="pe-btn-secondary pe-btn-sm cap-folder-btn"
          aria-label="Choose folder"
          :title="downloadFolderLabel"
          @click="openFolderPicker"
        >
          <PeIcon
            name="folder"
            :size="13"
          />
          <span class="pe-mono pe-truncate">{{ downloadFolderLabel }}</span>
        </button>

        <span
          v-if="extractors.length > 0"
          class="cap-opt-sep"
          aria-hidden="true"
        />

        <div
          v-if="extractors.length > 0"
          class="cap-opt-inline cap-opt-extractor"
        >
          <span class="cap-opt-label">Extractor</span>
          <div class="cap-opt-select-ext">
            <PeSelect
              v-model="extractorSelectValue"
              :options="extractorSelectOptions"
              size="sm"
              aria-label="Extractor"
            />
          </div>
        </div>

        <template
          v-for="opt in selectedExtractor?.options ?? []"
          :key="opt.key"
        >
          <div
            v-if="opt.type === 'select'"
            class="cap-opt-inline"
          >
            <span class="cap-opt-label">{{ opt.label }}</span>
            <div class="cap-opt-select">
              <PeSelect
                :id="`cap-opt-${opt.key}`"
                :model-value="optionValue(opt.key)"
                :options="choicesFor(opt)"
                size="sm"
                :aria-label="opt.label"
                @update:model-value="setOption(opt.key, $event)"
              />
            </div>
          </div>

          <label
            v-else-if="opt.type === 'boolean'"
            class="pe-check-row cap-opt-check"
            :title="opt.help || opt.label"
          >
            <input
              type="checkbox"
              class="pe-checkbox"
              :checked="boolOption(opt.key)"
              @change="onOptionCheck(opt.key, $event)"
            >
            <span>{{ opt.label }}</span>
          </label>

          <div
            v-else
            class="cap-opt-inline"
          >
            <label
              class="cap-opt-label"
              :for="`cap-opt-${opt.key}`"
            >{{ opt.label }}</label>
            <input
              :id="`cap-opt-${opt.key}`"
              class="pe-input pe-input-sm cap-opt-num"
              :class="{ 'pe-tabular': opt.type === 'number' }"
              :type="opt.type === 'number' ? 'number' : 'text'"
              :min="opt.min"
              :max="opt.max"
              :placeholder="opt.placeholder || 'default'"
              :value="optionValue(opt.key)"
              @input="onOptionInput(opt.key, $event)"
            >
          </div>
        </template>

        <button
          type="button"
          :class="['pe-btn-ghost pe-btn-sm cap-more-btn', { 'cap-more-btn--open': advancedOpen }]"
          :aria-expanded="advancedOpen"
          @click="advancedOpen = !advancedOpen"
        >
          <PeIcon
            name="sliders"
            :size="12"
          />
          <span>More</span>
          <PeIcon
            :name="advancedOpen ? 'chevron-up' : 'chevron-down'"
            :size="11"
          />
        </button>
      </div>

      <!-- Collapsible Advanced & Server Defaults Row -->
      <div
        v-if="advancedOpen"
        class="cap-adv-row"
      >
        <div
          v-if="captureMode === 'job'"
          class="cap-opt-inline"
        >
          <label
            class="cap-opt-label"
            for="cap-session"
          >Session</label>
          <input
            id="cap-session"
            v-model="sessionName"
            class="pe-input pe-input-sm pe-mono cap-session-input"
            type="text"
            autocomplete="off"
            placeholder="auto"
          >
        </div>

        <div class="cap-defaults-meta pe-tabular">
          <span>Layout: <strong>{{ serverDefaults?.outputLayout || "default" }}</strong></span>
          <span>Subtitles: <strong>{{ serverDefaults?.writeSubs ? (serverDefaults.subLangs || "On") : "Off" }}</strong></span>
          <span>Concurrency: <strong>{{ serverDefaults?.concurrency ?? "—" }}</strong></span>
          <span>Cookies: <strong>{{ cookieSummary ? `${cookieSummary.total} entries` : "—" }}</strong></span>
        </div>

        <button
          type="button"
          class="pe-btn-ghost pe-btn-xs cap-adv-link"
          @click="setSettingsTab('general')"
        >
          <PeIcon
            name="settings"
            :size="12"
          />
          <span>Edit defaults</span>
        </button>
      </div>

      <!-- Contextual Readiness & Error Strips -->
      <div
        v-if="extractorsError"
        class="pe-banner pe-banner--warn"
        role="alert"
      >
        <span class="cap-banner-msg">
          <PeIcon
            name="alert"
            :size="13"
          />
          <span>{{ extractorsError }}</span>
        </span>
        <button
          type="button"
          class="pe-btn-secondary pe-btn-xs"
          @click="loadExtractors"
        >
          <PeIcon
            name="refresh"
            :size="12"
          />
          <span>Retry</span>
        </button>
      </div>

      <div
        v-if="urlExtractorIssue"
        class="pe-banner pe-banner--warn"
        role="status"
      >
        <span class="cap-banner-msg">
          <PeIcon
            name="alert"
            :size="13"
          />
          <span>{{ urlExtractorIssue }}</span>
        </span>
        <button
          type="button"
          class="pe-btn-secondary pe-btn-xs"
          @click="selectExtractor('general')"
        >
          <span>Switch to Auto</span>
        </button>
      </div>

      <div
        v-if="cookieStatus && !isMagnet"
        class="cap-readiness-line"
      >
        <span
          class="pe-status-inline"
          :style="{ color: statusToneColor(cookieStatus.tone) }"
        >
          <span
            class="pe-status-sq"
            :style="{ background: statusToneColor(cookieStatus.tone) }"
          />
          <span>{{ cookieStatus.text }}</span>
        </span>
        <button
          v-if="cookieStatus.needsImport"
          type="button"
          class="pe-btn-secondary pe-btn-xs"
          @click="quickCookiesOpen = true"
        >
          <PeIcon
            name="cookies"
            :size="12"
          />
          <span>Import cookies</span>
        </button>
      </div>

      <div
        v-if="missingTools.length > 0"
        class="pe-banner pe-banner--warn"
      >
        <span class="cap-banner-msg">
          <PeIcon
            name="alert"
            :size="13"
          />
          <span>Missing required tool: {{ missingTools.join(", ") }}</span>
        </span>
        <button
          type="button"
          class="pe-btn-secondary pe-btn-xs"
          @click="setSettingsTab('system')"
        >
          <PeIcon
            name="system"
            :size="12"
          />
          <span>Open System</span>
        </button>
      </div>

      <div
        v-if="resolveError || submitError || jobActionError"
        class="pe-banner pe-banner--err"
        role="alert"
      >
        <span class="cap-banner-msg">
          <PeIcon
            name="alert"
            :size="13"
          />
          <span>{{ resolveError || submitError || jobActionError }}</span>
        </span>
        <button
          type="button"
          class="pe-btn-ghost pe-btn-xs"
          @click="resolveError = ''; submitError = ''; jobActionError = ''"
        >
          <PeIcon
            name="close"
            :size="12"
          />
          <span>Dismiss</span>
        </button>
      </div>

      <div
        v-if="submittedBanner"
        class="pe-banner pe-banner--ok"
        data-testid="capture-submitted"
        role="status"
      >
        <div class="cap-submitted-text">
          <PeIcon
            name="check"
            :size="13"
            style="color: var(--ok)"
          />
          <template v-if="submittedBanner.kind === 'job'">
            <span>Started job</span>
            <strong class="pe-mono">{{ submittedBanner.id }}</strong>
            <span class="pe-tabular">({{ submittedBanner.count }} {{ submittedBanner.count === 1 ? "URL" : "URLs" }})</span>
            <span class="cap-submitted-label">{{ submittedBanner.label }}</span>
          </template>
          <template v-else>
            <span>Archive task</span>
            <strong class="pe-mono">{{ submittedBanner.id }}</strong>
            <span
              v-if="archiveStatus"
              class="pe-status-inline"
              :style="{ color: statusColorVar(archiveStatus.state) }"
            >
              <span
                class="pe-status-sq"
                :style="{ background: statusColorVar(archiveStatus.state) }"
              />
              <span>{{ archiveStatus.done ? statusLabel(archiveStatus.state) : (archiveStatus.stage ? statusLabel(archiveStatus.stage) : "Running") }}</span>
            </span>
            <span
              v-if="archiveStatus?.error"
              style="color: var(--err)"
            >{{ archiveStatus.error }}</span>
          </template>
        </div>

        <div class="cap-submitted-actions">
          <button
            v-if="submittedBanner.kind === 'archive'"
            type="button"
            class="pe-btn-secondary pe-btn-xs"
            @click="setLibraryTab('vault')"
          >
            <PeIcon
              name="library"
              :size="12"
            />
            <span>View in Library</span>
          </button>
          <button
            type="button"
            class="pe-btn-ghost pe-btn-xs"
            aria-label="Dismiss status"
            @click="submittedBanner = null"
          >
            <PeIcon
              name="close"
              :size="12"
            />
          </button>
        </div>
      </div>
    </div>

    <!-- Main Workspace: Preview Checklist OR Live Recent Jobs -->
    <div class="cap-body">
      <template v-if="resolved">
        <div class="cap-resolved-bar">
          <div class="cap-resolved-meta">
            <span class="cap-resolved-title">{{ resolved.title || resolved.url }}</span>
            <span
              v-if="resolvedExtractorLabel"
              class="cap-resolved-sub"
            >{{ resolvedExtractorLabel }}</span>
            <span
              v-if="resolved.kind"
              class="cap-resolved-sub"
            >{{ resolved.kind }}</span>
            <span class="cap-resolved-sub pe-tabular">
              {{ selectedResolvedItems.length }} of {{ resolved.items.length }} selected
            </span>
          </div>
          <div class="cap-resolved-actions">
            <button
              v-if="resolved.items.length > 0"
              type="button"
              class="pe-btn-ghost pe-btn-xs"
              @click="toggleAllResolved"
            >
              <PeIcon
                name="check"
                :size="12"
              />
              <span>{{ allResolvedSelected ? "Select none" : "Select all" }}</span>
            </button>
            <button
              type="button"
              class="pe-btn-ghost pe-btn-xs"
              @click="clearResolved"
            >
              <PeIcon
                name="close"
                :size="12"
              />
              <span>Close preview</span>
            </button>
          </div>
        </div>

        <PeEmpty
          v-if="resolved.items.length === 0"
          icon="capture"
          title="Source resolved with no preview items"
          hint="Click Download above to capture the source URL directly."
        />

        <table
          v-else
          class="pe-table"
        >
          <thead>
            <tr>
              <th style="width: 34px" />
              <th>Title</th>
              <th style="width: 150px">
                Author
              </th>
              <th style="width: 124px">
                External ID
              </th>
              <th
                class="pe-num-col"
                style="width: 72px"
              >
                Media
              </th>
              <th>Source URL</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="item in resolved.items"
              :key="item.id"
              :class="['cap-row', { 'cap-row--unselected': !item.selected }]"
              tabindex="0"
              @click="toggleResolvedItem(item.id)"
              @keydown.enter.self="toggleResolvedItem(item.id)"
              @keydown.space.prevent.self="toggleResolvedItem(item.id)"
            >
              <td>
                <input
                  type="checkbox"
                  class="pe-checkbox"
                  :checked="item.selected"
                  :aria-label="`Select ${item.title || item.url || item.id}`"
                  @click.stop
                  @change="toggleResolvedItem(item.id)"
                >
              </td>
              <td class="cap-cell-title">
                {{ item.title || item.url || item.id }}
              </td>
              <td class="cap-cell-muted">
                {{ item.author || "—" }}
              </td>
              <td class="pe-mono cap-cell-muted">
                {{ item.externalId || "—" }}
              </td>
              <td class="pe-num-col">
                {{ item.mediaCount ?? "—" }}
              </td>
              <td class="pe-mono cap-cell-url pe-truncate">
                {{ item.url || resolved.url }}
              </td>
            </tr>
          </tbody>
        </table>
      </template>

      <template v-else>
        <div class="cap-section-bar">
          <span>Recent captures</span>
          <span class="pe-count-tag">{{ jobs.length }}</span>
        </div>

        <PeEmpty
          v-if="jobs.length === 0"
          icon="capture"
          title="Ready to capture"
          hint="Paste any video, profile, playlist, or album URL above to download or archive. Drop a .torrent file anywhere here to inspect it."
        >
          <template
            v-if="extractors.length > 0"
            #extra
          >
            <div class="cap-sources-grid">
              <button
                v-for="ext in extractors"
                :key="ext.id"
                type="button"
                :class="['cap-source-tile', { 'cap-source-tile--active': extractorMode === ext.id }]"
                @click="selectExtractor(ext.id)"
              >
                <span class="cap-source-name">{{ ext.label }}</span>
                <span class="cap-source-summary">{{ ext.summary }}</span>
              </button>
            </div>
          </template>
        </PeEmpty>

        <table
          v-else
          class="pe-table"
        >
          <thead>
            <tr>
              <th>Source</th>
              <th style="width: 92px">
                Stage
              </th>
              <th style="width: 148px">
                Progress
              </th>
              <th
                class="pe-num-col"
                style="width: 72px"
              >
                Items
              </th>
              <th
                class="pe-num-col"
                style="width: 88px"
              >
                Written
              </th>
              <th style="width: 108px">
                Status
              </th>
              <th
                class="pe-num-col"
                style="width: 148px"
              >
                Actions
              </th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="j in jobs"
              :key="j.jobId"
              :class="['cap-row', { 'pe-row-selected': selectedJob?.jobId === j.jobId }]"
              data-testid="capture-job-row"
              tabindex="0"
              @click="selectedJobId = j.jobId"
              @keydown.enter.self="selectedJobId = j.jobId"
              @keydown.space.prevent.self="selectedJobId = j.jobId"
            >
              <td class="pe-truncate cap-cell-source">
                {{ formatJobSource(j.urls) }}
              </td>
              <td class="cap-cell-muted">
                {{ statusLabel(j.stage) }}
              </td>
              <td>
                <div class="cap-prog-cell">
                  <div class="pe-progress-track">
                    <div
                      class="pe-progress-fill"
                      :style="{ width: `${progressPercent(j)}%`, background: jobStatusColor(j) }"
                    />
                  </div>
                  <span class="pe-tabular cap-prog-pct">{{ progressPercent(j) }}%</span>
                </div>
              </td>
              <td class="pe-num-col cap-cell-muted">
                {{ j.counts?.done ?? 0 }}/{{ j.counts?.total ?? j.urls.length }}
              </td>
              <td class="pe-num-col cap-cell-muted">
                {{ formatBytes(bytesForJob(j)) }}
              </td>
              <td>
                <span :class="jobStatusTag(j)">
                  <span
                    class="pe-status-sq"
                    :style="{ background: jobStatusColor(j) }"
                  />
                  <span>{{ jobStatusText(j) }}</span>
                </span>
              </td>
              <td
                class="pe-num-col"
                @click.stop
                @keydown.stop
              >
                <div class="cap-row-actions">
                  <button
                    v-if="j.cookieConsent?.required"
                    type="button"
                    class="pe-btn-secondary pe-btn-xs"
                    @click="openCookieConsent(j)"
                  >
                    <PeIcon
                      name="shield"
                      :size="11"
                    />
                    <span>Cookies</span>
                  </button>
                  <button
                    v-if="j.status === 'running' || j.status === 'queued'"
                    type="button"
                    class="pe-btn-destructive pe-btn-xs"
                    :disabled="actingJobId === j.jobId"
                    @click="cancelJob(j)"
                  >
                    <PeIcon
                      name="ban"
                      :size="11"
                    />
                    <span>Cancel</span>
                  </button>
                  <button
                    v-if="(j.status === 'failed' || j.status === 'cancelled') && j.session"
                    type="button"
                    class="pe-btn-secondary pe-btn-xs"
                    :disabled="actingJobId === j.jobId"
                    @click="retrySessionFailed(j)"
                  >
                    <PeIcon
                      name="retry"
                      :size="11"
                    />
                    <span>Retry</span>
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </template>
    </div>

    <!-- Resizable Live Output Dock directly inside Capture -->
    <PeDock
      v-if="selectedJob && !resolved"
      storage-key="pe.dock.capture"
      :default-height="340"
      testid="capture-dock"
    >
      <template #tabs>
        <button
          type="button"
          :class="['pe-tab', { 'pe-tab-active': dockTab === 'output' }]"
          @click="dockTab = 'output'"
        >
          <PeIcon
            name="terminal"
            :size="13"
          />
          <span>Output</span>
        </button>
        <button
          type="button"
          :class="['pe-tab', { 'pe-tab-active': dockTab === 'artifacts' }]"
          @click="dockTab = 'artifacts'"
        >
          <PeIcon
            name="package"
            :size="13"
          />
          <span>Artifacts</span>
          <span
            v-if="selectedJob.artifacts?.length"
            class="pe-tab-count"
          >{{ selectedJob.artifacts.length }}</span>
        </button>
        <button
          type="button"
          :class="['pe-tab', { 'pe-tab-active': dockTab === 'manifest' }]"
          @click="dockTab = 'manifest'"
        >
          <PeIcon
            name="file-json"
            :size="13"
          />
          <span>Details</span>
        </button>
      </template>

      <template #actions>
        <span
          v-if="selectedJob.status === 'running' || selectedJob.status === 'queued'"
          class="pe-status-inline cap-sse-state"
          :style="{ color: jobSseConnected ? 'var(--ok)' : 'var(--warn)' }"
        >
          <span
            class="pe-status-sq"
            :style="{ background: jobSseConnected ? 'var(--ok)' : 'var(--warn)' }"
          />
          <span>{{ jobSseConnected ? "Live" : "Reconnecting" }}</span>
        </span>
        <span
          v-else-if="jobSseEnded"
          class="cap-sse-state"
        >Stream closed</span>
        <span class="pe-mono cap-dock-id">{{ selectedJob.jobId }}</span>
        <button
          type="button"
          class="pe-btn-ghost pe-btn-xs"
          title="Open this job in Activity"
          @click="openJobInJobsView(selectedJob.jobId)"
        >
          <PeIcon
            name="external"
            :size="11"
          />
          <span>Activity</span>
        </button>
      </template>

      <PeLogViewer
        v-if="dockTab === 'output'"
        :lines="jobLogLines"
        :empty-text="selectedJob.status === 'running' || selectedJob.status === 'queued' ? 'Waiting for live events...' : 'No buffered stream events for this job.'"
        copy-key="cap-job-log"
      />

      <div
        v-else-if="dockTab === 'artifacts'"
        class="cap-dock-pane"
      >
        <div
          v-if="!selectedJob.artifacts?.length"
          class="cap-dock-empty"
        >
          No artifacts recorded for this job yet.
        </div>
        <table
          v-else
          class="pe-table"
        >
          <thead>
            <tr>
              <th>Filename</th>
              <th style="width: 84px">
                Kind
              </th>
              <th
                class="pe-num-col"
                style="width: 96px"
              >
                Size
              </th>
              <th>SHA-256</th>
              <th
                class="pe-num-col"
                style="width: 80px"
              >
                Action
              </th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="art in selectedJob.artifacts"
              :key="art.sha256 + art.name"
            >
              <td class="pe-mono">
                {{ art.name }}
              </td>
              <td class="cap-cell-muted">
                {{ art.kind || "other" }}
              </td>
              <td class="pe-num-col">
                {{ formatBytes(art.bytes) }}
              </td>
              <td
                class="pe-mono cap-cell-muted pe-truncate"
                style="max-width: 280px"
                :title="art.sha256"
              >
                {{ art.sha256 || "—" }}
              </td>
              <td class="pe-num-col">
                <button
                  v-if="art.sha256"
                  type="button"
                  :class="['pe-btn-ghost pe-btn-copy', { 'pe-btn-copy--done': copiedKey === `cap-art-${art.name}` }]"
                  @click="copy(`cap-art-${art.name}`, art.sha256)"
                >
                  <PeIcon
                    :name="copiedKey === `cap-art-${art.name}` ? 'check' : 'copy'"
                    :size="11"
                  />
                  <span>{{ copiedKey === `cap-art-${art.name}` ? "Copied" : "Copy" }}</span>
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div
        v-else
        class="cap-dock-pad"
      >
        <div class="pe-kv-grid cap-details-grid">
          <span class="pe-kv-k">Job ID</span>
          <span class="pe-kv-v pe-mono">{{ selectedJob.jobId }}</span>
          <span class="pe-kv-k">Session</span>
          <span class="pe-kv-v pe-mono">{{ selectedJob.session || "—" }}</span>
          <span class="pe-kv-k">Pipeline</span>
          <span class="pe-kv-v cap-stages-inline">
            <span
              v-for="(st, idx) in STAGES"
              :key="st"
              class="cap-stage-step"
            >
              <span
                :style="{
                  color:
                    idx < stageIndex(selectedJob.stage)
                      ? 'var(--ok)'
                      : idx === stageIndex(selectedJob.stage)
                        ? 'var(--accent)'
                        : 'var(--text-3)',
                  fontWeight: idx === stageIndex(selectedJob.stage) ? 600 : 400,
                }"
              >{{ statusLabel(st) }}</span>
              <span
                v-if="idx < STAGES.length - 1"
                class="cap-stage-arrow"
              >→</span>
            </span>
          </span>
          <span class="pe-kv-k">Created</span>
          <span class="pe-kv-v pe-tabular">{{ formatTimestamp(selectedJob.createdAt) }}</span>
          <span class="pe-kv-k">Source URLs</span>
          <span class="pe-kv-v pe-mono">
            <div
              v-for="u in selectedJob.urls"
              :key="u"
            >{{ u }}</div>
          </span>
        </div>
      </div>
    </PeDock>

    <!-- In-place Quick Cookie Import Modal -->
    <PeQuickCookiesDialog
      v-model:open="quickCookiesOpen"
      :site-hint="selectedExtractor && selectedExtractor.id !== 'general' ? selectedExtractor.id : undefined"
      :cookie-hint="selectedExtractor?.cookieHint"
      @imported="refreshDefaultsAndCookies"
    />

    <!-- Folder Picker Dialog -->
    <PeDialog v-model:open="folderDialogOpen">
      <template #title>
        Choose download folder
      </template>
      <template #description>
        Select a configured download location and folder for download jobs.
      </template>
      <div
        v-if="fileRoots.length > 1"
        class="cap-folder-roots"
        role="group"
        aria-label="Download locations"
      >
        <button
          v-for="root in fileRoots"
          :key="root.id"
          type="button"
          :class="['cap-folder-root', { 'cap-folder-root--active': root.id === folderRootId }]"
          @click="selectRoot(root)"
        >
          {{ root.label }}
        </button>
      </div>
      <div class="cap-folder-nav">
        <div class="cap-folder-crumbs">
          <button
            type="button"
            class="cap-folder-crumb"
            @click="folderGoTo(-1)"
          >
            {{ folderRootLabel || "Downloads" }}
          </button>
          <template
            v-for="(crumb, idx) in folderStack"
            :key="crumb.id"
          >
            <span class="cap-folder-sep">/</span>
            <button
              type="button"
              class="cap-folder-crumb"
              @click="folderGoTo(idx)"
            >
              {{ crumb.name }}
            </button>
          </template>
        </div>
        <button
          v-if="folderStack.length > 0"
          type="button"
          class="pe-btn-ghost pe-btn-xs"
          @click="folderGoUp"
        >
          <PeIcon
            name="arrow-up"
            :size="11"
          />
          <span>Up</span>
        </button>
      </div>

      <div
        class="cap-folder-list"
        aria-label="Subfolders"
      >
        <PeState
          v-if="folderLoading"
          state="loading"
          message="Listing folders..."
        />
        <PeState
          v-else-if="folderLoadError"
          state="error"
          :message="folderLoadError"
          @retry="loadFolderEntries(folderRootId || undefined, currentFolderId || undefined)"
        />
        <div
          v-else-if="folderEntries.length === 0"
          class="cap-folder-empty"
        >
          No subfolders in this folder.
        </div>
        <button
          v-for="entry in folderEntries"
          v-else
          :key="entry.id"
          type="button"
          class="cap-folder-item"
          @click="enterFolder(entry)"
        >
          <PeIcon
            name="folder"
            :size="13"
          />
          <span class="pe-mono pe-truncate">{{ entry.name }}</span>
          <PeIcon
            name="chevron-right"
            :size="12"
          />
        </button>
      </div>

      <div class="cap-folder-new">
        <input
          v-model="newFolderName"
          class="pe-input pe-input-sm"
          type="text"
          autocomplete="off"
          placeholder="New folder name"
          aria-label="New folder name"
          @keydown.enter.prevent="createFolder"
        >
        <button
          type="button"
          class="pe-btn-secondary pe-btn-sm"
          :disabled="!newFolderName.trim() || creatingFolder"
          @click="createFolder"
        >
          <PeIcon
            name="plus"
            :size="12"
          />
          <span>{{ creatingFolder ? "Creating..." : "New folder" }}</span>
        </button>
      </div>
      <p
        v-if="folderActionError"
        class="cap-folder-error"
        role="alert"
      >
        {{ folderActionError }}
      </p>

      <template #actions>
        <button
          type="button"
          class="pe-btn-secondary pe-btn-sm"
          @click="folderDialogOpen = false"
        >
          Cancel
        </button>
        <button
          type="button"
          class="pe-btn-primary pe-btn-sm"
          @click="chooseFolder"
        >
          <PeIcon
            name="check"
            :size="12"
          />
          <span>Download here</span>
        </button>
      </template>
    </PeDialog>

    <!-- Cookie Consent Dialog -->
    <PeDialog
      :open="cookieConsentJob !== null"
      @update:open="cookieConsentJob = null"
    >
      <template #title>
        Cookie consent required
      </template>
      <template #description>
        Authorize cookies for authenticated extraction.
      </template>
      <p class="cap-dialog-text">
        This job paused because
        <strong class="pe-mono">{{ cookieConsentJob?.cookieConsent?.domains?.join(", ") || "the source" }}</strong>
        requires authentication cookies. Leave blank to use the server's configured cookie jar.
      </p>
      <div>
        <label
          class="pe-label"
          for="cap-cookie-file"
        >Cookies file override (optional)</label>
        <input
          id="cap-cookie-file"
          v-model="cookieConsentFile"
          class="pe-input pe-mono"
          type="text"
          autocomplete="off"
          placeholder="Use server default cookie jar"
        >
      </div>
      <template #actions>
        <button
          type="button"
          class="pe-btn-secondary pe-btn-sm"
          @click="cookieConsentJob = null"
        >
          Cancel
        </button>
        <button
          type="button"
          class="pe-btn-primary pe-btn-sm"
          :disabled="confirmingCookie"
          @click="submitCookieConsent"
        >
          <PeIcon
            name="shield"
            :size="13"
          />
          <span>{{ confirmingCookie ? "Granting..." : "Grant consent" }}</span>
        </button>
      </template>
    </PeDialog>
  </div>
</template>

<style scoped>
.cap-root {
  position: relative;
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
}

.cap-drop-overlay {
  position: absolute;
  inset: 0;
  z-index: 20;
  background: var(--overlay-scrim);
  display: flex;
  align-items: center;
  justify-content: center;
  pointer-events: none;
}

.cap-drop-overlay-inner {
  padding: 20px 28px;
  background: var(--bg-elevated);
  border: 2px dashed var(--accent);
  border-radius: 6px;
  color: var(--text-1);
  font-weight: 500;
  display: inline-flex;
  align-items: center;
  gap: 10px;
}

.cap-composer {
  padding: 18px 22px;
  border-bottom: 1px solid var(--hairline);
  background: var(--bg-surface);
  display: flex;
  flex-direction: column;
  gap: 12px;
  flex-shrink: 0;
}

.cap-intake-row {
  display: flex;
  gap: 10px;
  align-items: flex-start;
  flex-wrap: wrap;
}

.cap-url-input {
  flex: 1 1 280px;
  min-width: 220px;
  height: 38px;
}

.cap-textarea {
  flex: 1 1 280px;
  min-width: 220px;
}

.cap-intake-actions {
  display: flex;
  gap: 8px;
  align-items: center;
  flex-shrink: 0;
  flex-wrap: wrap;
}

.cap-mode-seg {
  height: 38px;
}

.cap-mode-seg .pe-seg-btn {
  height: 32px;
}

.cap-options-row {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.cap-folder-btn {
  max-width: 220px;
}

.cap-opt-sep {
  width: 1px;
  height: 20px;
  background: var(--hairline);
  flex-shrink: 0;
}

.cap-opt-inline {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.cap-opt-label {
  font-size: 13px;
  color: var(--text-2);
  font-weight: 500;
  white-space: nowrap;
}

.cap-opt-select-ext {
  width: 156px;
}

.cap-opt-select {
  width: 136px;
}

.cap-opt-num {
  width: 86px;
}

.cap-opt-check {
  font-size: 13.5px;
  color: var(--text-2);
}

.cap-more-btn {
  margin-left: auto;
}

.cap-more-btn--open {
  background: var(--bg-selected);
  color: var(--text-1);
}

.cap-adv-row {
  display: flex;
  align-items: center;
  gap: 16px;
  flex-wrap: wrap;
  padding-top: 10px;
  border-top: 1px solid var(--hairline);
}

.cap-session-input {
  width: 170px;
}

.cap-defaults-meta {
  display: flex;
  align-items: center;
  gap: 16px;
  flex-wrap: wrap;
  font-size: 13px;
  color: var(--text-3);
}

.cap-defaults-meta strong {
  color: var(--text-2);
  font-weight: 500;
}

.cap-adv-link {
  margin-left: auto;
}

.cap-readiness-line {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
  font-size: 13px;
}

.cap-banner-msg {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
}

.cap-submitted-text {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  min-width: 0;
}

.cap-submitted-label {
  color: var(--text-2);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 320px;
}

.cap-submitted-actions {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}

.cap-body {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
}

.cap-sources-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(170px, 1fr));
  border-top: 1px solid var(--hairline);
  border-left: 1px solid var(--hairline);
  width: 100%;
  text-align: left;
}

.cap-source-tile {
  padding: 12px 14px;
  background: var(--bg-surface);
  border: none;
  border-right: 1px solid var(--hairline);
  border-bottom: 1px solid var(--hairline);
  border-radius: 0;
  display: flex;
  flex-direction: column;
  gap: 3px;
  cursor: pointer;
  text-align: left;
  transition: background-color 100ms ease;
}

.cap-source-tile:hover {
  background: var(--bg-elevated);
}

.cap-source-tile--active {
  background: var(--bg-selected);
}

.cap-source-name {
  font-size: 13.5px;
  font-weight: 600;
  color: var(--text-1);
}

.cap-source-summary {
  font-size: 12.5px;
  color: var(--text-2);
  line-height: 1.4;
}

.cap-resolved-bar {
  padding: 10px 20px;
  border-bottom: 1px solid var(--hairline);
  background: var(--bg-elevated);
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  flex-shrink: 0;
}

.cap-resolved-meta {
  display: flex;
  align-items: center;
  gap: 12px;
  min-width: 0;
  flex-wrap: wrap;
}

.cap-resolved-title {
  font-weight: 600;
  color: var(--text-1);
}

.cap-resolved-sub {
  font-size: 13px;
  color: var(--text-2);
}

.cap-resolved-actions {
  display: flex;
  gap: 8px;
  flex-shrink: 0;
}

.cap-section-bar {
  padding: 9px 20px;
  font-size: 13px;
  font-weight: 600;
  color: var(--text-2);
  border-bottom: 1px solid var(--hairline);
  background: var(--bg-surface);
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-shrink: 0;
}

.cap-section-count {
  color: var(--text-3);
}

.cap-row {
  cursor: pointer;
}

.cap-row--unselected {
  opacity: 0.48;
}

.cap-cell-title {
  font-weight: 500;
  max-width: 280px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.cap-cell-source {
  font-weight: 500;
  max-width: 340px;
}

.cap-cell-muted {
  color: var(--text-2);
  max-width: 180px;
}

.cap-cell-url {
  color: var(--text-3);
  max-width: 260px;
}

.cap-prog-cell {
  display: flex;
  align-items: center;
  gap: 8px;
}

.cap-prog-pct {
  font-size: 13px;
  width: 38px;
  text-align: right;
  color: var(--text-2);
}

.cap-row-actions {
  display: inline-flex;
  gap: 6px;
  justify-content: flex-end;
}

.cap-sse-state,
.cap-dock-id {
  font-size: 12.5px;
  color: var(--text-3);
}

.cap-dock-pane {
  height: 100%;
}

.cap-dock-empty {
  padding: 18px 20px;
  font-size: 13px;
  color: var(--text-3);
}

.cap-dock-pad {
  padding: 16px 20px;
}

.cap-details-grid {
  max-width: 720px;
}

.cap-stages-inline {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}

.cap-stage-step {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.cap-stage-arrow {
  color: var(--text-3);
}

.cap-folder-roots {
  display: flex;
  align-items: center;
  gap: 2px;
  overflow-x: auto;
  border-bottom: 1px solid var(--hairline);
  scrollbar-width: none;
}

.cap-folder-roots::-webkit-scrollbar {
  display: none;
}

.cap-folder-root {
  height: 26px;
  padding: 0 8px;
  border: none;
  border-bottom: 2px solid transparent;
  background: transparent;
  color: var(--text-2);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
}

.cap-folder-root:hover {
  color: var(--text-1);
}

.cap-folder-root--active {
  color: var(--text-1);
  border-bottom-color: var(--accent);
}

.cap-folder-nav {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.cap-folder-crumbs {
  display: flex;
  align-items: center;
  gap: 4px;
  min-width: 0;
  overflow-x: auto;
  white-space: nowrap;
}

.cap-folder-crumb {
  padding: 0 2px;
  border: none;
  background: transparent;
  color: var(--text-2);
  font-size: 12px;
  cursor: pointer;
}

.cap-folder-crumb:hover {
  color: var(--text-1);
  text-decoration: underline;
}

.cap-folder-sep {
  color: var(--text-3);
  font-size: 12px;
}

.cap-folder-list {
  min-height: 160px;
  max-height: 240px;
  overflow-y: auto;
  border-top: 1px solid var(--hairline);
  border-bottom: 1px solid var(--hairline);
  display: flex;
  flex-direction: column;
}

.cap-folder-list :deep(.pe-state) {
  padding: 14px 4px;
}

.cap-folder-item {
  height: 32px;
  padding: 0 4px;
  border: none;
  border-bottom: 1px solid var(--hairline);
  background: transparent;
  color: var(--text-1);
  display: flex;
  align-items: center;
  gap: 8px;
  text-align: left;
  cursor: pointer;
  flex-shrink: 0;
}

.cap-folder-item:last-child {
  border-bottom: none;
}

.cap-folder-item:hover {
  background: var(--bg-selected);
}

.cap-folder-item > .pe-icon:first-child {
  color: var(--text-3);
  flex-shrink: 0;
}

.cap-folder-item > .pe-icon:last-child {
  color: var(--text-3);
  margin-left: auto;
  flex-shrink: 0;
}

.cap-folder-item .pe-truncate {
  flex: 1;
  min-width: 0;
}

.cap-folder-empty {
  padding: 16px 4px;
  font-size: 12px;
  color: var(--text-3);
}

.cap-folder-new {
  display: flex;
  align-items: center;
  gap: 8px;
}

.cap-folder-new .pe-input {
  flex: 1;
  min-width: 0;
}

.cap-folder-error {
  margin: 0;
  font-size: 12px;
  color: var(--err);
}

.cap-dialog-text {
  margin: 0;
  font-size: 13px;
  color: var(--text-2);
}

@media (max-width: 720px) {
  .cap-intake-row {
    flex-direction: column;
    align-items: stretch;
  }

  .cap-url-input,
  .cap-textarea {
    flex: 0 0 auto;
    width: 100%;
    min-width: 0;
  }

  .cap-more-btn,
  .cap-adv-link {
    margin-left: 0;
  }
}
</style>
