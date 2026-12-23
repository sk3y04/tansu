<script setup lang="ts">
import { computed, onMounted, ref, watch } from "vue";
import { api } from "../api/client";
import PeEmpty from "../components/PeEmpty.vue";
import PeIcon from "../components/PeIcon.vue";
import PeSelect from "../components/PeSelect.vue";
import { useAppState, useViewInspector } from "../composables/useAppState";
import {
  apiErrorMessage,
  formatTimestamp,
  statusColorVar,
  statusLabel,
} from "../composables/useFormat";
import { useJobEvents } from "../composables/useJobEvents";

useViewInspector();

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
  domains: { domain: string; count: number }[];
}

const {
  jobs,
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

// Capture rules (real API fields only)
const captureMode = ref<"job" | "archive">("job");
const quality = ref<"" | "best" | "1080" | "720" | "480">("");
const sessionName = ref("");
const maxItems = ref<string>("");
const audioOnly = ref(false);

const captureModeOptions: { value: "job" | "archive"; label: string }[] = [
  { value: "job", label: "Download job" },
  { value: "archive", label: "Archive to vault" },
];

const qualityOptions = computed<{ value: "" | "best" | "1080" | "720" | "480"; label: string }[]>(() => [
  { value: "", label: `Default (${serverDefaults.value?.quality || "best"})` },
  { value: "best", label: "Best" },
  { value: "1080", label: "1080p" },
  { value: "720", label: "720p" },
  { value: "480", label: "480p" },
]);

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

// Active server defaults (read-only summary in Capture rules inspector)
const serverDefaults = ref<ServerDefaults | null>(null);
const cookieSummary = ref<CookieSummary | null>(null);

async function loadInspectorDefaults(): Promise<void> {
  const [settingsRes, cookiesRes] = await Promise.all([
    api.GET("/api/v1/settings"),
    api.GET("/api/v1/cookies"),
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

const canResolve = computed(
  () =>
    parsedUrls.value.length === 1 &&
    !isMagnet.value &&
    !resolving.value &&
    !submitting.value,
);

const canSubmit = computed(() => {
  if (submitting.value || isMagnet.value) return false;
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
  const trimmed = String(maxItems.value ?? "").trim();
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

  const limit = parsedLimit();
  const { data, error, response } = await api.POST("/api/v1/resolve", {
    body: { url: targetUrl, ...(limit ? { limit } : {}) },
  });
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

async function doSubmit(): Promise<void> {
  if (!canSubmit.value) return;
  submitError.value = "";
  resolveError.value = "";
  submittedBanner.value = null;
  archiveTaskId.value = null;
  submitting.value = true;

  if (captureMode.value === "archive") {
    const targetUrl = resolved.value?.url ?? parsedUrls.value[0];
    const body: { url: string; quality?: "best" | "1080" | "720" | "480"; audioOnly?: boolean } = {
      url: targetUrl,
    };
    if (quality.value) body.quality = quality.value;
    if (audioOnly.value) body.audioOnly = true;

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
  const limit = parsedLimit();
  const body: {
    urls: string[];
    session?: string;
    quality?: "best" | "1080" | "720" | "480";
    audioOnly?: boolean;
    maxItems?: number;
  } = { urls };

  if (sessionName.value.trim()) body.session = sessionName.value.trim();
  if (quality.value) body.quality = quality.value;
  if (audioOnly.value) body.audioOnly = true;
  if (limit) body.maxItems = limit;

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
          placeholder="https://... (paste multiple lines for batch)"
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
              v-if="resolved.extractor"
              class="cap-resolved-sub"
            >{{ resolved.extractor }}</span>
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

          <div>
            <label
              class="pe-label"
              for="cap-quality"
            >Quality</label>
            <PeSelect
              id="cap-quality"
              v-model="quality"
              :options="qualityOptions"
              aria-label="Quality"
            />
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

          <div v-if="captureMode === 'job'">
            <label
              class="pe-label"
              for="cap-max-items"
            >Max items</label>
            <input
              id="cap-max-items"
              v-model="maxItems"
              class="pe-input pe-tabular"
              type="number"
              min="1"
              placeholder="default"
            >
          </div>

          <label class="pe-check-row">
            <input
              v-model="audioOnly"
              type="checkbox"
              class="pe-checkbox"
            >
            <span>Audio only</span>
          </label>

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
  padding: 12px 16px;
  border-bottom: 1px solid var(--hairline);
  background: var(--bg-canvas);
  display: flex;
  flex-direction: column;
  gap: 10px;
  flex-shrink: 0;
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

.cap-insp-links {
  display: flex;
  gap: 8px;
  padding-top: 6px;
}

@media (max-width: 720px) {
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
