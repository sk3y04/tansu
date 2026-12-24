<script setup lang="ts">
import { computed, onMounted, ref, watch } from "vue";
import { api } from "../api/client";
import PeDialog from "../components/PeDialog.vue";
import PeEmpty from "../components/PeEmpty.vue";
import PeIcon from "../components/PeIcon.vue";
import PeSelect from "../components/PeSelect.vue";
import PeState from "../components/PeState.vue";
import { useAppState, useViewInspector } from "../composables/useAppState";
import {
  apiErrorMessage,
  formatTimestamp,
  statusColorVar,
  statusLabel,
} from "../composables/useFormat";
import { useJobEvents } from "../composables/useJobEvents";

useViewInspector();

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
  action?: "cookies";
  actionLabel?: string;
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

interface DownloadFolder {
  id: string;
  stack: FolderCrumb[];
}

const {
  jobs,
  tools,
  inspectorOpen,
  prefillCaptureUrl,
  refreshJobs,
  refreshVaultSummary,
  openJobInJobsView,
  openTorrentWithFile,
  setView,
} = useAppState();

// Intake form state
const urlInput = ref("");
const batchMode = ref(false);
const dragActive = ref(false);
const torrentInputRef = ref<HTMLInputElement | null>(null);

// Extractor catalog and per-extractor options
const extractors = ref<ExtractorInfo[]>([]);
const extractorsError = ref("");
const extractorId = ref<ExtractorId>("general");
const optionValues = ref<Record<string, ExtractorOptionValue>>({
  quality: "",
  maxItems: "",
  audioOnly: false,
  includePosts: false,
});

// Active server defaults (read-only summary in Capture rules inspector)
const serverDefaults = ref<ServerDefaults | null>(null);
const cookieSummary = ref<CookieSummary | null>(null);

// Capture rules (real API fields only)
const captureMode = ref<"job" | "archive">("job");
const sessionName = ref("");

// Destination folder for download jobs (opaque IDs under the download root)
const downloadFolder = ref<DownloadFolder>({ id: "", stack: [] });
const folderDialogOpen = ref(false);
const folderStack = ref<FolderCrumb[]>([]);
const folderEntries = ref<FileEntry[]>([]);
const folderLoading = ref(false);
const folderLoadError = ref("");
const folderActionError = ref("");
const newFolderName = ref("");
const creatingFolder = ref(false);

const downloadFolderLabel = computed(() => {
  const names = downloadFolder.value.stack.map((crumb) => crumb.name);
  return names.length > 0 ? `Download root / ${names.join(" / ")}` : "Download root";
});

const currentFolderId = computed(
  () => folderStack.value[folderStack.value.length - 1]?.id ?? "",
);

async function loadFolderEntries(dirId?: string): Promise<void> {
  folderLoading.value = true;
  folderLoadError.value = "";
  folderActionError.value = "";
  const { data, error, response } = await api.GET("/api/v1/files", {
    params: dirId ? { query: { dir: dirId } } : undefined,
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

function openFolderPicker(): void {
  folderStack.value = downloadFolder.value.stack.map((crumb) => ({ ...crumb }));
  newFolderName.value = "";
  folderLoadError.value = "";
  folderActionError.value = "";
  folderDialogOpen.value = true;
  void loadFolderEntries(currentFolderId.value || undefined);
}

function enterFolder(entry: FileEntry): void {
  folderStack.value = [...folderStack.value, { id: entry.id, name: entry.name }];
  newFolderName.value = "";
  void loadFolderEntries(entry.id);
}

function folderGoUp(): void {
  if (folderStack.value.length === 0) return;
  folderStack.value = folderStack.value.slice(0, -1);
  newFolderName.value = "";
  void loadFolderEntries(currentFolderId.value || undefined);
}

function folderGoTo(index: number): void {
  folderStack.value = index < 0 ? [] : folderStack.value.slice(0, index + 1);
  newFolderName.value = "";
  void loadFolderEntries(currentFolderId.value || undefined);
}

async function createFolder(): Promise<void> {
  const name = newFolderName.value.trim();
  if (!name || creatingFolder.value) return;
  creatingFolder.value = true;
  folderActionError.value = "";
  const body: { parent?: string; name: string } = { name };
  if (currentFolderId.value) body.parent = currentFolderId.value;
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
  void loadFolderEntries(created.id);
}

function chooseFolder(): void {
  downloadFolder.value = {
    id: currentFolderId.value,
    stack: folderStack.value.map((crumb) => ({ ...crumb })),
  };
  folderDialogOpen.value = false;
}

const captureModeOptions: { value: "job" | "archive"; label: string }[] = [
  { value: "job", label: "Download job" },
  { value: "archive", label: "Archive to vault" },
];

const selectedExtractor = computed(
  () => extractors.value.find((e) => e.id === extractorId.value) ?? null,
);

const extractorSelectOptions = computed<{ value: ExtractorId; label: string }[]>(() =>
  extractors.value.map((e) => ({ value: e.id, label: e.label })),
);

const extractorSelectValue = computed<ExtractorId>({
  get: () => extractorId.value,
  set: (id) => selectExtractor(id),
});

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

function selectExtractor(id: ExtractorId): void {
  if (extractorId.value === id) return;
  extractorId.value = id;
  resolved.value = null;
  resolveError.value = "";
  submitError.value = "";
}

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
    return { tone: "muted", text: ext.cookieHint || `${ext.label} cookies are optional` };
  }
  const present = new Set<string>();
  for (const entry of matching) {
    for (const name of entry.names ?? []) {
      present.add(name.toLowerCase());
    }
  }
  const missing = ext.cookieNames.filter((name) => !present.has(name.toLowerCase()));
  if (missing.length === 0) {
    return { tone: "ok", text: `Cookies ready (${ext.cookieNames.join(", ")})` };
  }
  if (ext.cookieRequirement === "required") {
    return {
      tone: "warn",
      text: `Missing cookie${missing.length > 1 ? "s" : ""}: ${missing.join(", ")}`,
      action: "cookies",
      actionLabel: "Add cookies",
    };
  }
  return {
    tone: "muted",
    text: ext.cookieHint || "Cookies optional",
    action: "cookies",
    actionLabel: "Cookies",
  };
});

const missingTools = computed<string[]>(() => {
  const required = selectedExtractor.value?.requiredTools ?? [];
  if (required.length === 0 || tools.value.length === 0) return [];
  const available = new Map(tools.value.map((tool) => [tool.name, tool.available]));
  return required.filter((name) => available.get(name) === false);
});

function statusToneColor(tone: StatusLine["tone"]): string {
  if (tone === "ok") return "var(--ok)";
  if (tone === "warn") return "var(--warn)";
  return "var(--text-3)";
}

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

// Live SSE tracking for POST /api/v1/archive/url (synthetic lib-archiveurl-* tasks)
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
  if (done) {
    void refreshVaultSummary();
  }
});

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
  if (!list.some((ext) => ext.id === extractorId.value) && list.length > 0) {
    extractorId.value = list[0].id;
  }
}

async function loadInspectorDefaults(): Promise<void> {
  const [settingsRes, cookiesRes] = await Promise.all([
    api.GET("/api/v1/settings"),
    api.GET("/api/v1/cookies"),
    loadExtractors(),
  ]);
  if (settingsRes.response.ok && settingsRes.data) {
    serverDefaults.value = settingsRes.data as unknown as ServerDefaults;
  }
  if (cookiesRes.response.ok && cookiesRes.data) {
    cookieSummary.value = cookiesRes.data as unknown as CookieSummary;
  }
}

onMounted(() => {
  if (prefillCaptureUrl.value) {
    urlInput.value = prefillCaptureUrl.value;
    prefillCaptureUrl.value = null;
  }
  void refreshJobs();
  void loadInspectorDefaults();
});

watch(prefillCaptureUrl, (next) => {
  if (next) {
    urlInput.value = next;
    batchMode.value = next.includes("\n");
    prefillCaptureUrl.value = null;
  }
});

const parsedUrls = computed(() =>
  urlInput.value
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter(Boolean),
);

const isMagnet = computed(
  () => parsedUrls.value.length === 1 && parsedUrls.value[0].toLowerCase().startsWith("magnet:"),
);

const urlExtractorIssue = computed(() => {
  const ext = selectedExtractor.value;
  if (!ext || ext.id === "general" || parsedUrls.value.length === 0) return "";
  for (const raw of parsedUrls.value) {
    if (ext.id === "album") {
      if (!/^https?:\/\//i.test(raw)) {
        return "Album capture expects an http(s) album URL.";
      }
      continue;
    }
    if (classifyUrlForUi(raw) !== ext.id) {
      return `This URL doesn't match the ${ext.label} extractor. ${ext.urlHelp ?? ""}`.trim();
    }
  }
  return "";
});

const detectedExtractor = computed<ExtractorInfo | null>(() => {
  if (extractorId.value !== "general" || parsedUrls.value.length !== 1) return null;
  const kind = classifyUrlForUi(parsedUrls.value[0]);
  if (!kind) return null;
  return extractors.value.find((ext) => ext.id === kind) ?? null;
});

const canResolve = computed(
  () =>
    parsedUrls.value.length === 1 &&
    !isMagnet.value &&
    Boolean(selectedExtractor.value) &&
    !urlExtractorIssue.value &&
    !resolving.value &&
    !submitting.value,
);

const canSubmit = computed(() => {
  if (submitting.value || isMagnet.value || !selectedExtractor.value || urlExtractorIssue.value) return false;
  if (resolved.value && resolved.value.items.length > 0) {
    return selectedResolvedItems.value.length > 0;
  }
  if (captureMode.value === "archive") {
    return parsedUrls.value.length === 1;
  }
  return parsedUrls.value.length > 0;
});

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

const resolvedExtractorLabel = computed(() => {
  const raw = resolved.value?.extractor;
  if (!raw) return "";
  const normalized = raw.toLowerCase();
  const match = extractors.value.find(
    (ext) => ext.id === normalized || ext.label.toLowerCase() === normalized,
  );
  return match?.label ?? raw;
});

const optionsSummary = computed<string[]>(() => {
  const ext = selectedExtractor.value;
  if (!ext) return [];
  const parts: string[] = [];
  for (const opt of ext.options) {
    if (opt.key === "quality") {
      const value = optionValue("quality");
      if (value) {
        const choice = choicesFor(opt).find((c) => c.value === value);
        parts.push(`${opt.label}: ${choice?.label ?? value}`);
      }
    } else if (opt.type === "boolean") {
      if (boolOption(opt.key)) parts.push(opt.label);
    } else if (opt.type === "number") {
      const limit = parsedLimit();
      if (limit) parts.push(`${opt.label}: ${limit}`);
    }
  }
  return parts;
});

const optionsSummaryText = computed(() =>
  optionsSummary.value.length > 0 ? optionsSummary.value.join(", ") : "Server defaults",
);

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
  } = { url: targetUrl, extractor: extractorId.value };
  if (limit) body.limit = limit;
  if (activeOptionKeys.value.has("includePosts") && boolOption("includePosts")) {
    body.includePosts = true;
  }
  const { data, error, response } = await api.POST("/api/v1/resolve", { body });
  resolving.value = false;

  if (!response.ok || !data) {
    resolveError.value = apiErrorMessage(response.status, error, `Resolve failed (${response.status})`);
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
    if (itemUrls.length > 0 && selected.length < resolved.value.items.length) {
      return itemUrls;
    }
    if (itemUrls.length > 0) {
      return itemUrls;
    }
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
    } = { url: targetUrl, extractor: extractorId.value };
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
  } = { urls, extractor: extractorId.value };

  if (sessionName.value.trim()) body.session = sessionName.value.trim();
  if (downloadFolder.value.id) body.folderId = downloadFolder.value.id;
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
  await refreshJobs();
}

function handleTorrentDrop(e: DragEvent): void {
  dragActive.value = false;
  const file = e.dataTransfer?.files?.[0];
  if (!file) return;
  if (file.name.toLowerCase().endsWith(".torrent")) {
    openTorrentWithFile(file);
    return;
  }
  resolveError.value = "Only .torrent files can be dropped here. Paste URLs in the field above.";
}

function handleTorrentPick(e: Event): void {
  const input = e.target as HTMLInputElement;
  const file = input.files?.[0];
  input.value = "";
  if (file) openTorrentWithFile(file);
}

function formatJobSource(urls: string[]): string {
  if (!urls.length) return "—";
  if (urls.length === 1) return urls[0];
  return `${urls[0]} (+${urls.length - 1})`;
}
</script>

<template>
  <div class="cap-root">
    <!-- Top full-width intake strip -->
    <div class="cap-intake">
      <div class="cap-ext-bar">
        <span class="cap-ext-bar-label">Extractor</span>
        <div
          class="cap-ext-tabs"
          role="group"
          aria-label="Capture extractor"
        >
          <button
            v-for="ext in extractors"
            :key="ext.id"
            type="button"
            :aria-pressed="extractorId === ext.id"
            :class="['cap-ext-tab', { 'cap-ext-tab--active': extractorId === ext.id }]"
            @click="selectExtractor(ext.id)"
          >
            {{ ext.label }}
          </button>
        </div>
        <span
          v-if="selectedExtractor"
          class="cap-ext-bar-summary"
        >{{ selectedExtractor.summary }}</span>
      </div>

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
          :placeholder="selectedExtractor?.urlPlaceholder || 'https://... (paste multiple lines for batch)'"
          @paste="handlePaste"
          @keydown.enter="canResolve ? doResolve() : undefined"
        >

        <div class="cap-intake-actions">
          <button
            v-if="isMagnet"
            type="button"
            class="pe-btn-primary"
            @click="setView('torrent')"
          >
            <PeIcon
              name="torrent"
              :size="14"
            />
            <span>Open in Torrent</span>
          </button>
          <template v-else>
            <button
              type="button"
              class="pe-btn-secondary"
              :disabled="!canResolve"
              @click="doResolve"
            >
              <PeIcon
                name="search"
                :size="14"
              />
              <span>{{ resolving ? "Resolving..." : "Resolve" }}</span>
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
              <span>{{ submitting ? "Starting..." : captureMode === "archive" ? "Archive" : "Download" }}</span>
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

      <div
        v-if="captureMode === 'job'"
        class="cap-dest-line"
      >
        <PeIcon
          name="folder"
          :size="12"
        />
        <span class="cap-dest-label">Download folder</span>
        <span class="cap-dest-value pe-mono pe-truncate">{{ downloadFolderLabel }}</span>
        <button
          type="button"
          class="pe-btn-ghost pe-btn-xs"
          aria-label="Choose folder"
          @click="openFolderPicker"
        >
          <span>Change</span>
        </button>
      </div>

      <div
        v-if="extractorsError"
        class="pe-banner pe-banner--warn cap-error"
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
        v-else-if="urlExtractorIssue"
        class="cap-inline-note cap-inline-note--warn"
        role="status"
      >
        <PeIcon
          name="alert"
          :size="12"
        />
        <span>{{ urlExtractorIssue }}</span>
      </div>
      <div
        v-else-if="selectedExtractor"
        class="cap-inline-note"
      >
        <PeIcon
          name="info"
          :size="12"
        />
        <template v-if="detectedExtractor">
          <span>This URL matches the {{ detectedExtractor.label }} extractor.</span>
          <button
            type="button"
            class="pe-btn-ghost pe-btn-xs"
            @click="selectExtractor(detectedExtractor.id)"
          >
            <span>Use {{ detectedExtractor.label }}</span>
          </button>
        </template>
        <span v-else>{{ selectedExtractor.urlHelp }}</span>
      </div>

      <div
        v-if="!inspectorOpen && selectedExtractor"
        class="cap-options-bar"
      >
        <span class="cap-options-key">Options</span>
        <span class="cap-options-summary">{{ optionsSummaryText }}</span>
        <button
          type="button"
          class="pe-btn-ghost pe-btn-xs"
          @click="inspectorOpen = true"
        >
          <PeIcon
            name="sliders"
            :size="12"
          />
          <span>Edit</span>
        </button>
      </div>

      <div
        v-if="isMagnet"
        class="pe-banner cap-notice"
      >
        <span class="cap-banner-msg">
          <PeIcon
            name="torrent"
            :size="13"
          />
          <span>Magnet URIs are inspected and queued in the Torrent view.</span>
        </span>
        <button
          type="button"
          class="pe-btn-secondary pe-btn-xs"
          @click="setView('torrent')"
        >
          <PeIcon
            name="external"
            :size="12"
          />
          <span>Go to Torrent</span>
        </button>
      </div>

      <div
        v-if="resolveError || submitError"
        class="pe-banner pe-banner--err cap-error"
        role="alert"
      >
        <span class="cap-banner-msg">
          <PeIcon
            name="alert"
            :size="13"
          />
          <span>{{ resolveError || submitError }}</span>
        </span>
        <button
          type="button"
          class="pe-btn-ghost pe-btn-xs"
          @click="resolveError = ''; submitError = ''"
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
        class="pe-banner pe-banner--ok cap-submitted"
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
              class="cap-err-inline"
            >{{ archiveStatus.error }}</span>
          </template>
        </div>

        <button
          v-if="submittedBanner.kind === 'job'"
          type="button"
          class="pe-btn-secondary pe-btn-xs"
          @click="openJobInJobsView(submittedBanner.id)"
        >
          <PeIcon
            name="external"
            :size="12"
          />
          <span>Open Jobs</span>
        </button>
        <button
          v-else
          type="button"
          class="pe-btn-secondary pe-btn-xs"
          @click="setView('library')"
        >
          <PeIcon
            name="external"
            :size="12"
          />
          <span>Open Library</span>
        </button>
      </div>
    </div>

    <!-- Center Workspace: Resolved checklist OR dropzone + recent captures -->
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
              <span>Clear</span>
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
              <th style="width: 130px">
                External ID
              </th>
              <th
                class="pe-num-col"
                style="width: 76px"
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
        <div
          :class="['cap-dropzone', { 'cap-dropzone--active': dragActive }]"
          @dragover.prevent="dragActive = true"
          @dragleave="dragActive = false"
          @drop.prevent="handleTorrentDrop"
        >
          <span class="cap-dropzone-text">
            <PeIcon
              name="upload"
              :size="14"
              class="cap-drop-icon"
            />
            <span>Drop a .torrent file to inspect in Torrent, or paste one or more URLs above to resolve and capture.</span>
          </span>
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
            @click="torrentInputRef?.click()"
          >
            <PeIcon
              name="folder"
              :size="13"
            />
            <span>Choose .torrent</span>
          </button>
        </div>

        <div class="cap-section-bar">
          <span>Recent captures</span>
          <span class="pe-tabular cap-section-count">{{ jobs.length }}</span>
        </div>

        <table class="pe-table">
          <thead>
            <tr>
              <th style="width: 196px">
                Job ID
              </th>
              <th>Source</th>
              <th style="width: 150px">
                Session
              </th>
              <th
                class="pe-num-col"
                style="width: 80px"
              >
                Items
              </th>
              <th style="width: 96px">
                Status
              </th>
              <th
                class="pe-num-col"
                style="width: 156px"
              >
                Created
              </th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="j in jobs"
              :key="j.jobId"
              class="cap-row"
              tabindex="0"
              @click="openJobInJobsView(j.jobId)"
              @keydown.enter.self="openJobInJobsView(j.jobId)"
              @keydown.space.prevent.self="openJobInJobsView(j.jobId)"
            >
              <td class="pe-mono cap-cell-muted pe-truncate">
                {{ j.jobId }}
              </td>
              <td class="pe-truncate cap-cell-source">
                {{ formatJobSource(j.urls) }}
              </td>
              <td class="pe-mono cap-cell-muted pe-truncate">
                {{ j.session || "—" }}
              </td>
              <td class="pe-num-col">
                {{ j.counts?.done ?? 0 }}/{{ j.counts?.total ?? j.urls.length }}
              </td>
              <td>
                <span
                  class="pe-status-inline"
                  :style="{ color: statusColorVar(j.status) }"
                >
                  <span
                    class="pe-status-sq"
                    :style="{ background: statusColorVar(j.status) }"
                  />
                  <span>{{ statusLabel(j.status) }}</span>
                </span>
              </td>
              <td class="pe-num-col cap-cell-muted">
                {{ formatTimestamp(j.createdAt) }}
              </td>
            </tr>
            <tr v-if="jobs.length === 0">
              <td
                colspan="6"
                class="cap-empty-cell"
              >
                No capture jobs started in this server session yet.
              </td>
            </tr>
          </tbody>
        </table>
      </template>
    </div>

    <!-- Contextual Right Inspector: Capture rules -->
    <Teleport to="#pe-inspector-content">
      <div class="pe-insp-body">
        <div class="pe-insp-header">
          <span class="pe-insp-header-title">
            <PeIcon
              name="sliders"
              :size="14"
            />
            <span>Capture rules</span>
          </span>
        </div>

        <div class="pe-form-stack">
          <div>
            <label
              class="pe-label"
              for="cap-mode"
            >Operation</label>
            <PeSelect
              id="cap-mode"
              v-model="captureMode"
              :options="captureModeOptions"
              aria-label="Operation"
            />
          </div>

          <div v-if="selectedExtractor">
            <label
              class="pe-label"
              for="cap-extractor"
            >Extractor</label>
            <PeSelect
              id="cap-extractor"
              v-model="extractorSelectValue"
              :options="extractorSelectOptions"
              aria-label="Extractor"
            />
            <p class="cap-ext-desc">
              {{ selectedExtractor.description }}
            </p>
            <div
              v-if="cookieStatus"
              :class="['cap-status-line', `cap-status-line--${cookieStatus.tone}`]"
            >
              <span
                class="pe-status-sq"
                :style="{ background: statusToneColor(cookieStatus.tone) }"
              />
              <span class="cap-status-text">{{ cookieStatus.text }}</span>
              <button
                v-if="cookieStatus.action === 'cookies'"
                type="button"
                class="pe-btn-ghost pe-btn-xs"
                @click="setView('cookies')"
              >
                <PeIcon
                  name="cookies"
                  :size="12"
                />
                <span>{{ cookieStatus.actionLabel || "Cookies" }}</span>
              </button>
            </div>
            <div
              v-if="missingTools.length > 0"
              class="cap-status-line cap-status-line--warn"
            >
              <span
                class="pe-status-sq"
                :style="{ background: 'var(--warn)' }"
              />
              <span class="cap-status-text">{{ missingTools.join(", ") }} not available.</span>
              <button
                type="button"
                class="pe-btn-ghost pe-btn-xs"
                @click="setView('system')"
              >
                <PeIcon
                  name="system"
                  :size="12"
                />
                <span>System</span>
              </button>
            </div>
          </div>

          <div
            v-if="selectedExtractor && selectedExtractor.options.length > 0"
            class="cap-opt-section"
          >
            <div class="pe-insp-section-title">
              {{ selectedExtractor.label }} options
            </div>
            <div class="pe-form-stack">
              <template
                v-for="opt in selectedExtractor.options"
                :key="opt.key"
              >
                <div v-if="opt.type === 'select'">
                  <label
                    class="pe-label"
                    :for="`cap-opt-${opt.key}`"
                  >{{ opt.label }}</label>
                  <PeSelect
                    :id="`cap-opt-${opt.key}`"
                    :model-value="optionValue(opt.key)"
                    :options="choicesFor(opt)"
                    :aria-label="opt.label"
                    @update:model-value="setOption(opt.key, $event)"
                  />
                  <div
                    v-if="opt.help"
                    class="cap-opt-help"
                  >
                    {{ opt.help }}
                  </div>
                </div>
                <div v-else-if="opt.type === 'boolean'">
                  <label class="pe-check-row">
                    <input
                      type="checkbox"
                      class="pe-checkbox"
                      :checked="boolOption(opt.key)"
                      @change="onOptionCheck(opt.key, $event)"
                    >
                    <span>{{ opt.label }}</span>
                  </label>
                  <div
                    v-if="opt.help"
                    class="cap-opt-help cap-opt-help--indent"
                  >
                    {{ opt.help }}
                  </div>
                </div>
                <div v-else>
                  <label
                    class="pe-label"
                    :for="`cap-opt-${opt.key}`"
                  >{{ opt.label }}</label>
                  <input
                    :id="`cap-opt-${opt.key}`"
                    class="pe-input"
                    :class="{ 'pe-tabular': opt.type === 'number' }"
                    :type="opt.type === 'number' ? 'number' : 'text'"
                    :min="opt.min"
                    :max="opt.max"
                    :placeholder="opt.placeholder || 'default'"
                    :value="optionValue(opt.key)"
                    @input="onOptionInput(opt.key, $event)"
                  >
                  <div
                    v-if="opt.help"
                    class="cap-opt-help"
                  >
                    {{ opt.help }}
                  </div>
                </div>
              </template>
            </div>
          </div>

          <div v-if="captureMode === 'job'">
            <label
              class="pe-label"
              for="cap-session"
            >Session name</label>
            <input
              id="cap-session"
              v-model="sessionName"
              class="pe-input pe-mono"
              type="text"
              autocomplete="off"
              placeholder="auto"
            >
          </div>

          <div class="pe-divider" />

          <div class="pe-insp-section-title">
            Active server defaults
          </div>
          <div class="pe-kv-grid">
            <span class="pe-kv-k">Output layout</span>
            <span class="pe-kv-v">{{ serverDefaults?.outputLayout || "default" }}</span>
            <span class="pe-kv-k">Subtitles</span>
            <span class="pe-kv-v">
              {{ serverDefaults?.writeSubs ? (serverDefaults.subLangs || "Enabled") : "Off" }}
            </span>
            <span class="pe-kv-k">Concurrency</span>
            <span class="pe-kv-v pe-tabular">{{ serverDefaults?.concurrency ?? "—" }}</span>
            <span class="pe-kv-k">Cookie jar</span>
            <span class="pe-kv-v pe-tabular">
              {{ cookieSummary ? `${cookieSummary.total} entries (${cookieSummary.domains.length} domains)` : "—" }}
            </span>
            <span class="pe-kv-k">Integrity</span>
            <span class="pe-kv-v">SHA-256 on completion</span>
          </div>

          <div class="cap-insp-links">
            <button
              type="button"
              class="pe-btn-secondary pe-btn-sm"
              @click="setView('settings')"
            >
              <PeIcon
                name="settings"
                :size="13"
              />
              <span>Settings</span>
            </button>
            <button
              type="button"
              class="pe-btn-secondary pe-btn-sm"
              @click="setView('cookies')"
            >
              <PeIcon
                name="cookies"
                :size="13"
              />
              <span>Cookies</span>
            </button>
          </div>
        </div>
      </div>
    </Teleport>

    <PeDialog v-model:open="folderDialogOpen">
      <template #title>
        Choose download folder
      </template>
      <template #description>
        Select where download jobs save files under the configured download root.
      </template>
      <div class="cap-folder-nav">
        <div class="cap-folder-crumbs">
          <button
            type="button"
            class="cap-folder-crumb"
            @click="folderGoTo(-1)"
          >
            Download root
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
          @retry="loadFolderEntries(currentFolderId || undefined)"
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
  </div>
</template>

<style scoped>
.cap-root {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
}

.cap-intake {
  padding: 10px 16px 12px;
  border-bottom: 1px solid var(--hairline);
  background: var(--bg-canvas);
  display: flex;
  flex-direction: column;
  gap: 9px;
  flex-shrink: 0;
}

.cap-ext-bar {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}

.cap-ext-bar-label {
  font-size: 12px;
  font-weight: 500;
  color: var(--text-3);
  flex-shrink: 0;
}

.cap-ext-tabs {
  display: flex;
  align-items: stretch;
  gap: 2px;
  min-width: 0;
  max-width: 100%;
  overflow-x: auto;
  border-bottom: 1px solid var(--hairline);
  scrollbar-width: none;
}

.cap-ext-tabs::-webkit-scrollbar {
  display: none;
}

.cap-ext-tab {
  height: 28px;
  padding: 0 9px;
  background: transparent;
  border: none;
  border-bottom: 2px solid transparent;
  border-radius: 0;
  color: var(--text-2);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
  transition: color 100ms ease, border-color 100ms ease;
}

.cap-ext-tab:hover {
  color: var(--text-1);
}

.cap-ext-tab--active {
  color: var(--text-1);
  border-bottom-color: var(--accent);
}

.cap-ext-bar-summary {
  margin-left: auto;
  font-size: 12px;
  color: var(--text-3);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  min-width: 0;
}

.cap-intake-row {
  display: flex;
  gap: 8px;
  align-items: flex-start;
  flex-wrap: wrap;
}

.cap-url-input {
  flex: 1 1 240px;
  min-width: 200px;
  height: 32px;
}

.cap-textarea {
  flex: 1;
  min-width: 0;
}

.cap-intake-actions {
  display: flex;
  gap: 8px;
  align-items: center;
  flex-shrink: 0;
}

.cap-mode-seg {
  height: 32px;
}

.cap-mode-seg .pe-seg-btn {
  height: 26px;
}

.cap-dest-line {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
  font-size: 12px;
  color: var(--text-2);
}

.cap-dest-line > .pe-icon {
  color: var(--text-3);
  flex-shrink: 0;
}

.cap-dest-label {
  color: var(--text-3);
  font-weight: 500;
  flex-shrink: 0;
}

.cap-dest-value {
  flex: 1;
  min-width: 0;
  color: var(--text-2);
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

.cap-inline-note {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  font-size: 12px;
  color: var(--text-3);
  min-height: 20px;
}

.cap-inline-note .pe-icon {
  color: var(--text-3);
}

.cap-inline-note--warn {
  color: var(--warn);
}

.cap-inline-note--warn .pe-icon {
  color: var(--warn);
}

.cap-options-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  padding-top: 1px;
  font-size: 12px;
  color: var(--text-2);
  min-width: 0;
}

.cap-options-key {
  color: var(--text-3);
  font-weight: 500;
  flex-shrink: 0;
}

.cap-options-summary {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.cap-banner-msg {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
}

.cap-notice {
  color: var(--text-2);
}

.cap-error {
  color: var(--err);
}

.cap-submitted {
  color: var(--text-1);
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

.cap-err-inline {
  color: var(--err);
}

.cap-body {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
}

.cap-resolved-bar {
  padding: 10px 16px;
  border-bottom: 1px solid var(--hairline);
  background: var(--bg-elevated);
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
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
  font-size: 12px;
  color: var(--text-2);
}

.cap-resolved-actions {
  display: flex;
  gap: 6px;
  flex-shrink: 0;
}

.cap-dropzone {
  margin: 14px 16px;
  padding: 11px 14px;
  border: 1px dashed var(--btn-border);
  border-radius: 4px;
  background: var(--bg-chrome);
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  color: var(--text-2);
  font-size: 12.5px;
  transition: border-color 110ms ease, background-color 110ms ease;
}

.cap-dropzone-text {
  display: inline-flex;
  align-items: center;
  gap: 9px;
  min-width: 0;
}

.cap-drop-icon {
  color: var(--text-3);
}

.cap-dropzone--active {
  border-color: var(--accent);
  background: var(--bg-elevated);
  color: var(--text-1);
}

.cap-section-bar {
  padding: 8px 16px;
  font-size: 12px;
  font-weight: 500;
  color: var(--text-2);
  border-top: 1px solid var(--hairline);
  border-bottom: 1px solid var(--hairline);
  background: var(--bg-elevated);
  display: flex;
  justify-content: space-between;
  align-items: center;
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

.cap-empty-cell {
  color: var(--text-3);
  padding: 18px 12px;
}

.cap-ext-desc {
  margin: 7px 0 0;
  font-size: 12px;
  line-height: 1.45;
  color: var(--text-2);
}

.cap-status-line {
  display: flex;
  align-items: center;
  gap: 7px;
  flex-wrap: wrap;
  margin-top: 8px;
  font-size: 12px;
  color: var(--text-2);
}

.cap-status-line--warn {
  color: var(--warn);
}

.cap-status-line--ok {
  color: var(--text-2);
}

.cap-status-line--muted {
  color: var(--text-3);
}

.cap-status-text {
  min-width: 0;
  flex: 1;
  line-height: 1.4;
}

.cap-opt-section {
  min-width: 0;
}

.cap-opt-help {
  margin-top: 5px;
  font-size: 11.5px;
  line-height: 1.4;
  color: var(--text-3);
}

.cap-opt-help--indent {
  padding-left: 23px;
}

.cap-insp-links {
  display: flex;
  gap: 8px;
  padding-top: 6px;
}

@media (max-width: 720px) {
  .cap-ext-bar-summary {
    display: none;
  }

  .cap-intake-row {
    flex-direction: column;
    align-items: stretch;
  }

  .cap-dropzone {
    flex-direction: column;
    align-items: flex-start;
  }
}
</style>
