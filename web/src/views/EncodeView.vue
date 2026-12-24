<script setup lang="ts">
import { computed, onActivated, onBeforeUnmount, onDeactivated, onMounted, ref, watch } from "vue";
import { api } from "../api/client";
import PeDock from "../components/PeDock.vue";
import PeIcon from "../components/PeIcon.vue";
import PeLogViewer from "../components/PeLogViewer.vue";
import PeSelect from "../components/PeSelect.vue";
import PeState from "../components/PeState.vue";
import { useAppState } from "../composables/useAppState";
import { useCopy } from "../composables/useCopy";
import {
  apiErrorMessage,
  formatBytes,
  statusColorVar,
  statusLabel,
  statusTagClass,
} from "../composables/useFormat";
import { useJobEvents } from "../composables/useJobEvents";
import { jobEventsToLogLines } from "../composables/useLogFormat";
import type { IconName } from "./views";

interface EncodeBackend {
  name: string;
  available: boolean;
  devices?: string[];
  reason?: string;
}

interface FileRoot {
  id: string;
  label: string;
  default?: boolean;
}

interface FileEntry {
  id: string;
  name: string;
  isDir: boolean;
  bytes?: number;
  mediaKind?: string;
}

interface EncodeJob {
  jobId: string;
  status: string;
  source?: string;
  encoder?: string;
  progress?: number;
  filesDone?: number;
  filesTotal?: number;
  error?: string;
}

const { activeView, pendingEncodeSource } = useAppState();
const { copiedKey, copy } = useCopy();

const isActive = computed(() => activeView.value === "encode");

// Probed hardware backends
const backends = ref<EncodeBackend[]>([]);
const backendsLoading = ref(true);

// File browser across configured roots (Downloads, named roots, Home, Host)
const fileRoots = ref<FileRoot[]>([]);
const currentRootId = ref("downloads");
const dirStack = ref<{ id: string; name: string }[]>([]);
const entries = ref<FileEntry[]>([]);
const filesLoading = ref(true);
const filesError = ref("");
const selectedFile = ref<FileEntry | null>(null);

const currentRootLabel = computed(
  () => fileRoots.value.find((r) => r.id === currentRootId.value)?.label ?? "Downloads",
);
const currentDirId = computed(() => dirStack.value[dirStack.value.length - 1]?.id ?? "");
const canSelectCurrentFolder = computed(
  () => dirStack.value.length > 0 || currentRootId.value !== "host",
);

// Encode workbench options
const encoder = ref<"auto" | "qsv" | "amf" | "nvenc">("auto");
const device = ref("");
const quality = ref("24");
const suffix = ref("");
const removeOriginal = ref(false);

// Live dry-run ffmpeg command preview
const previewLoading = ref(false);
const previewCommands = ref<string[]>([]);
const previewError = ref("");
let previewTimer: ReturnType<typeof setTimeout> | null = null;

// Encode jobs list & live SSE log stream
const jobs = ref<EncodeJob[]>([]);
const jobsLoading = ref(true);
const jobsError = ref("");
const starting = ref(false);
const submitMessage = ref("");
const submitError = ref("");
const dockTab = ref<"jobs" | "output">("jobs");
const dockRef = ref<InstanceType<typeof PeDock> | null>(null);
const activeEncodeJobId = ref<string | null>(null);

watch([() => jobs.value.length, activeEncodeJobId], ([jobCount, activeId]) => {
  if (jobCount > 0 || activeId) {
    dockRef.value?.expand?.();
  }
});

const streamJobId = computed<string | null>(() =>
  isActive.value ? activeEncodeJobId.value : null,
);
const { events: encodeEvents, connected: encodeConnected, ended: encodeEnded } = useJobEvents(
  streamJobId,
  "/api/v1/encode/jobs",
);

const selectedEncodeJob = computed(
  () => jobs.value.find((j) => j.jobId === activeEncodeJobId.value) ?? jobs.value[0] ?? null,
);

const encodeLogLines = computed(() =>
  jobEventsToLogLines(
    encodeEvents.value,
    undefined,
    selectedEncodeJob.value?.error ? { code: "encode", message: selectedEncodeJob.value.error } : null,
  ),
);

let pollTimer: ReturnType<typeof setInterval> | null = null;

const availableBackends = computed(() =>
  backends.value.filter((b) => b.available && b.name !== "x264"),
);

const currentBackendObj = computed(() => {
  if (encoder.value === "auto") return availableBackends.value[0] ?? null;
  return backends.value.find((b) => b.name === encoder.value) ?? null;
});

const availableDevices = computed(() => currentBackendObj.value?.devices ?? []);

const encoderOptions: { value: "auto" | "qsv" | "amf" | "nvenc"; label: string }[] = [
  { value: "auto", label: "Auto-detect available" },
  { value: "qsv", label: "Intel QSV (av1_qsv)" },
  { value: "nvenc", label: "NVIDIA NVENC (av1_nvenc)" },
  { value: "amf", label: "AMD AMF (av1_amf)" },
];

const deviceOptions = computed<{ value: string; label: string }[]>(() => {
  let autoLabel = "Auto / none detected";
  if (availableDevices.value.length === 1) {
    autoLabel = `Auto (${availableDevices.value[0]})`;
  } else if (availableDevices.value.length > 1) {
    autoLabel = `Auto (all ${availableDevices.value.length} detected)`;
  }
  return [
    { value: "", label: autoLabel },
    ...availableDevices.value.map((d) => ({ value: d, label: d })),
  ];
});

const deviceWarning = computed(() => {
  if (backendsLoading.value) return "";
  const current = currentBackendObj.value;
  if (!current?.available || availableDevices.value.length > 0) return "";
  if (current.name !== "qsv" && current.name !== "amf") return "";
  return (
    current.reason ||
    "No /dev/dri render devices detected. If running in Docker, pass /dev/dri into the container (docker-compose.gpu.yml)."
  );
});

function entryIcon(e: FileEntry): IconName {
  if (e.isDir) return "folder";
  if (e.mediaKind === "video") return "video";
  if (e.mediaKind === "audio") return "audio";
  if (e.mediaKind === "image") return "image";
  return "file";
}

const previewText = computed(() =>
  previewCommands.value.length > 0 ? previewCommands.value.join("\n\n") : "",
);

async function loadBackends(): Promise<void> {
  backendsLoading.value = true;
  const { data, response } = await api.GET("/api/v1/encode/backends");
  backendsLoading.value = false;
  if (response.ok && data) {
    const body = data as unknown as { backends?: EncodeBackend[] };
    backends.value = body.backends ?? [];
    const first = availableBackends.value[0];
    if (first && (first.name === "qsv" || first.name === "amf" || first.name === "nvenc")) {
      encoder.value = first.name;
    }
  }
}

async function loadFileRoots(): Promise<void> {
  const { data, response } = await api.GET("/api/v1/files/roots");
  if (!response.ok || !data) return;
  const roots = (data as unknown as { roots?: FileRoot[] }).roots ?? [];
  if (roots.length === 0) return;
  fileRoots.value = roots;
  if (!roots.some((r) => r.id === currentRootId.value)) {
    const def = roots.find((r) => r.default) ?? roots[0];
    currentRootId.value = def.id;
  }
}

async function loadFiles(rootId?: string, dirId?: string): Promise<void> {
  filesLoading.value = true;
  filesError.value = "";
  const activeRoot = rootId || currentRootId.value;
  const query: { root?: string; dir?: string } = {};
  if (activeRoot && activeRoot !== "downloads") query.root = activeRoot;
  if (dirId) query.dir = dirId;
  const { data, error, response } = await api.GET("/api/v1/files", {
    params: query.root || query.dir ? { query } : undefined,
  });
  filesLoading.value = false;
  if (!response.ok || !data) {
    entries.value = [];
    filesError.value = apiErrorMessage(response.status, error, `Could not list files (${response.status})`);
    return;
  }
  const body = data as unknown as { entries?: FileEntry[] };
  entries.value = body.entries ?? [];
  if (!selectedFile.value && entries.value.length > 0) {
    const firstVideo = entries.value.find((e) => !e.isDir && e.mediaKind === "video");
    if (firstVideo) selectedFile.value = firstVideo;
  }
}

async function loadJobs(): Promise<void> {
  const { data, error, response } = await api.GET("/api/v1/encode/jobs");
  jobsLoading.value = false;
  if (!response.ok || !data) {
    jobsError.value = apiErrorMessage(response.status, error, `Could not load encode jobs (${response.status})`);
    return;
  }
  jobsError.value = "";
  const body = data as unknown as { jobs?: EncodeJob[] };
  jobs.value = body.jobs ?? [];
  if (!activeEncodeJobId.value && jobs.value.length > 0) {
    activeEncodeJobId.value = jobs.value[0].jobId;
  }
}

function selectRoot(root: FileRoot): void {
  if (root.id === currentRootId.value && dirStack.value.length === 0) return;
  currentRootId.value = root.id;
  dirStack.value = [];
  selectedFile.value = null;
  void loadFiles(root.id);
}

function selectCurrentFolder(): void {
  if (!canSelectCurrentFolder.value) return;
  const current = dirStack.value[dirStack.value.length - 1];
  if (current) {
    selectedFile.value = { id: current.id, name: current.name, isDir: true };
    return;
  }
  selectedFile.value = { id: currentRootId.value, name: currentRootLabel.value, isDir: true };
}

function enterDir(entry: FileEntry): void {
  if (!entry.isDir) return;
  dirStack.value = [...dirStack.value, { id: entry.id, name: entry.name }];
  void loadFiles(currentRootId.value, entry.id);
}

function goUpDir(): void {
  if (dirStack.value.length === 0) return;
  const next = dirStack.value.slice(0, -1);
  dirStack.value = next;
  const parent = next[next.length - 1];
  void loadFiles(currentRootId.value, parent?.id);
}

function goToCrumb(idx: number): void {
  const next = idx < 0 ? [] : dirStack.value.slice(0, idx + 1);
  dirStack.value = next;
  const parent = next[next.length - 1];
  void loadFiles(currentRootId.value, parent?.id);
}

function buildEncodeBody(dryRun: boolean) {
  const qNum = quality.value.trim() !== "" ? Number(quality.value) : undefined;
  return {
    source: selectedFile.value?.id ?? "",
    encoder: encoder.value,
    ...(device.value ? { device: device.value } : {}),
    ...(qNum !== undefined && Number.isFinite(qNum) ? { quality: qNum } : {}),
    ...(suffix.value.trim() ? { suffix: suffix.value.trim() } : {}),
    removeOriginal: removeOriginal.value,
    dryRun,
  };
}

async function refreshDryRunPreview(): Promise<void> {
  if (!selectedFile.value) {
    previewCommands.value = [];
    previewError.value = "";
    return;
  }
  previewLoading.value = true;
  previewError.value = "";
  const { data, error, response } = await api.POST("/api/v1/encode/jobs", {
    body: buildEncodeBody(true),
  });
  previewLoading.value = false;
  if (!response.ok || !data) {
    previewCommands.value = [];
    previewError.value = apiErrorMessage(
      response.status,
      error,
      `Dry-run preview unavailable (${response.status})`,
    );
    return;
  }
  const refDto = data as unknown as { commands?: string[] };
  previewCommands.value = refDto.commands ?? [];
  if (previewCommands.value.length === 0) {
    previewError.value = "No matching video files found in the selected source.";
  }
}

function schedulePreview(): void {
  if (previewTimer) clearTimeout(previewTimer);
  previewTimer = setTimeout(() => {
    void refreshDryRunPreview();
  }, 250);
}

watch([selectedFile, encoder, device, quality, suffix, removeOriginal], () => {
  schedulePreview();
});

watch(encoder, () => {
  if (device.value && !availableDevices.value.includes(device.value)) {
    device.value = "";
  }
});

watch(encodeEnded, (done) => {
  if (done) void loadJobs();
});

watch(
  () => encodeEvents.value.length,
  () => {
    void loadJobs();
  },
);

async function startEncode(): Promise<void> {
  if (!selectedFile.value || starting.value) return;
  starting.value = true;
  submitError.value = "";
  submitMessage.value = "";
  const { data, error, response } = await api.POST("/api/v1/encode/jobs", {
    body: buildEncodeBody(false),
  });
  starting.value = false;
  if (!response.ok || !data) {
    submitError.value = apiErrorMessage(response.status, error, `Encode failed (${response.status})`);
    return;
  }
  const refDto = data as unknown as { jobId?: string };
  if (refDto.jobId) {
    activeEncodeJobId.value = refDto.jobId;
    dockTab.value = "output";
    submitMessage.value = `Started encode job ${refDto.jobId}.`;
  }
  await loadJobs();
}

function consumePendingSource(): void {
  if (pendingEncodeSource.value) {
    selectedFile.value = { ...pendingEncodeSource.value };
    pendingEncodeSource.value = null;
  }
}

function startPolling(): void {
  if (!pollTimer) {
    pollTimer = setInterval(() => void loadJobs(), 4000);
  }
}

function stopPolling(): void {
  if (pollTimer) {
    clearInterval(pollTimer);
    pollTimer = null;
  }
}

watch(pendingEncodeSource, (next) => {
  if (next) consumePendingSource();
});

onMounted(() => {
  consumePendingSource();
  void loadBackends();
  void loadFileRoots();
  void loadFiles();
  void loadJobs();
  startPolling();
});

onActivated(() => {
  consumePendingSource();
  void loadFileRoots();
  void loadJobs();
  startPolling();
});

onDeactivated(() => {
  stopPolling();
});

onBeforeUnmount(() => {
  if (previewTimer) clearTimeout(previewTimer);
  stopPolling();
});
</script>

<template>
  <div class="enc-root">
    <Teleport
      v-if="isActive"
      to="#pe-toolbar-controls"
    >
      <div
        v-if="!backendsLoading && backends.length"
        class="enc-hw-strip"
      >
        <span
          v-for="b in backends"
          :key="b.name"
          :class="['pe-tag', b.available ? 'pe-tag--ok' : 'enc-hw-off']"
          :title="b.devices?.length ? `Devices: ${b.devices.join(', ')}` : (b.reason || '')"
        >
          <span
            class="pe-status-sq"
            :style="{ background: b.available ? 'var(--ok)' : 'var(--text-3)' }"
          />
          <span class="pe-mono">{{ b.name }}</span>
        </span>
      </div>
      <button
        type="button"
        class="pe-btn-secondary pe-btn-sm"
        @click="loadBackends(); loadFileRoots(); loadFiles(currentRootId, currentDirId || undefined); loadJobs()"
      >
        <PeIcon
          name="refresh"
          :size="13"
        />
        <span>Refresh</span>
      </button>
    </Teleport>

    <div class="enc-main-split">
      <!-- Left Source Browser Pane with Root Switcher & Breadcrumbs -->
      <aside class="enc-source-pane">
        <div
          v-if="fileRoots.length > 1"
          class="enc-roots-bar"
          role="group"
          aria-label="File locations"
        >
          <button
            v-for="root in fileRoots"
            :key="root.id"
            type="button"
            :class="['enc-root-tab', { 'enc-root-tab--active': root.id === currentRootId }]"
            @click="selectRoot(root)"
          >
            {{ root.label }}
          </button>
        </div>

        <div class="enc-source-head">
          <div class="enc-crumbs">
            <button
              type="button"
              class="enc-crumb"
              @click="goToCrumb(-1)"
            >
              {{ currentRootLabel }}
            </button>
            <template
              v-for="(c, idx) in dirStack"
              :key="c.id"
            >
              <span class="enc-crumb-sep">/</span>
              <button
                type="button"
                class="enc-crumb"
                @click="goToCrumb(idx)"
              >
                {{ c.name }}
              </button>
            </template>
          </div>
          <div class="enc-source-head-actions">
            <button
              v-if="canSelectCurrentFolder"
              type="button"
              class="pe-btn-ghost pe-btn-xs"
              title="Encode this folder"
              @click="selectCurrentFolder"
            >
              <span>Use folder</span>
            </button>
            <button
              v-if="dirStack.length > 0"
              type="button"
              class="pe-btn-ghost pe-btn-xs"
              @click="goUpDir"
            >
              <PeIcon
                name="arrow-up"
                :size="11"
              />
              <span>Up</span>
            </button>
          </div>
        </div>

        <div class="enc-source-list">
          <PeState
            v-if="filesError"
            state="error"
            :message="filesError"
            @retry="loadFiles(currentRootId, currentDirId || undefined)"
          />
          <PeState
            v-else-if="filesLoading"
            state="loading"
            message="Listing files..."
          />
          <div
            v-else-if="entries.length === 0"
            class="enc-source-empty"
          >
            No files or folders in this directory.
          </div>
          <div
            v-for="e in entries"
            v-else
            :key="e.id"
            :class="['enc-source-item', { 'enc-source-item--selected': selectedFile?.id === e.id }]"
            tabindex="0"
            @click="selectedFile = e"
            @dblclick="e.isDir ? enterDir(e) : undefined"
            @keydown.enter.self="selectedFile = e"
            @keydown.space.prevent.self="selectedFile = e"
          >
            <div class="enc-source-row">
              <span class="enc-source-name">
                <PeIcon
                  :name="entryIcon(e)"
                  :size="13"
                  class="enc-source-icon"
                />
                <span class="pe-mono pe-truncate">{{ e.name }}</span>
              </span>
              <button
                v-if="e.isDir"
                type="button"
                class="pe-btn-ghost pe-btn-xs enc-open-dir"
                @click.stop="enterDir(e)"
              >
                <span>Open</span>
                <PeIcon
                  name="chevron-right"
                  :size="11"
                />
              </button>
            </div>
            <div class="enc-source-meta pe-tabular">
              <span>{{ e.isDir ? "Directory" : (e.mediaKind || "file") }}</span>
              <span v-if="!e.isDir && e.bytes !== undefined">{{ formatBytes(e.bytes) }}</span>
            </div>
          </div>
        </div>
      </aside>

      <!-- Right Workbench + Resizable Bottom Dock (Encode Jobs + Live Output Log) -->
      <div class="enc-right-col">
        <div class="enc-workbench">
          <div class="enc-selected-bar">
            <span class="enc-muted">Selected source</span>
            <span :class="['pe-tag', selectedFile ? 'pe-tag--accent' : '']">
              <PeIcon
                :name="selectedFile ? entryIcon(selectedFile) : 'file'"
                :size="13"
              />
              <span class="pe-mono">{{ selectedFile ? selectedFile.name : "None selected" }}</span>
            </span>
          </div>

          <div class="enc-grid">
            <div>
              <label
                class="pe-label"
                for="enc-encoder"
              >Hardware AV1 encoder</label>
              <PeSelect
                id="enc-encoder"
                v-model="encoder"
                :options="encoderOptions"
                aria-label="Hardware AV1 encoder"
              />
            </div>

            <div>
              <label
                class="pe-label"
                for="enc-device"
              >Device</label>
              <PeSelect
                id="enc-device"
                v-model="device"
                :options="deviceOptions"
                :disabled="availableDevices.length === 0"
                aria-label="Device"
              />
            </div>

            <div>
              <label
                class="pe-label"
                for="enc-quality"
              >Quality (1–51)</label>
              <input
                id="enc-quality"
                v-model="quality"
                class="pe-input pe-tabular"
                type="number"
                min="1"
                max="51"
              >
            </div>

            <div>
              <label
                class="pe-label"
                for="enc-suffix"
              >Output suffix</label>
              <input
                id="enc-suffix"
                v-model="suffix"
                class="pe-input pe-mono"
                type="text"
                placeholder="-av1"
              >
            </div>
          </div>

          <div
            v-if="deviceWarning"
            class="enc-warn-text"
          >
            {{ deviceWarning }}
          </div>

          <div class="enc-opts-row">
            <label class="pe-check-row">
              <input
                v-model="removeOriginal"
                type="checkbox"
                class="pe-checkbox"
              >
              <span>Remove original after successful encode</span>
            </label>
          </div>

          <div class="enc-specs-strip">
            <div class="enc-spec-cell">
              <span class="enc-spec-k">Container</span>
              <span class="enc-spec-v">Matroska (.mkv)</span>
            </div>
            <div class="enc-spec-cell">
              <span class="enc-spec-k">Audio</span>
              <span class="enc-spec-v">Stream copied</span>
            </div>
            <div class="enc-spec-cell">
              <span class="enc-spec-k">Subtitles</span>
              <span class="enc-spec-v">Stream copied</span>
            </div>
            <div class="enc-spec-cell">
              <span class="enc-spec-k">Metadata</span>
              <span class="enc-spec-v">Preserved</span>
            </div>
          </div>

          <!-- Live backend dry-run ffmpeg command preview -->
          <div>
            <div class="pe-label-row enc-preview-row">
              <span
                class="pe-label"
                style="margin: 0"
              >
                ffmpeg dry-run preview
              </span>
              <div class="enc-preview-actions">
                <button
                  type="button"
                  class="pe-btn-ghost pe-btn-copy"
                  :disabled="!selectedFile || previewLoading"
                  @click="refreshDryRunPreview"
                >
                  <PeIcon
                    name="refresh"
                    :size="11"
                  />
                  <span>{{ previewLoading ? "Probing..." : "Refresh" }}</span>
                </button>
                <button
                  type="button"
                  :class="['pe-btn-ghost pe-btn-copy', { 'pe-btn-copy--done': copiedKey === 'enc-cmd' }]"
                  :disabled="!previewText"
                  @click="copy('enc-cmd', previewText)"
                >
                  <PeIcon
                    :name="copiedKey === 'enc-cmd' ? 'check' : 'copy'"
                    :size="11"
                  />
                  <span>{{ copiedKey === "enc-cmd" ? "Copied" : "Copy" }}</span>
                </button>
              </div>
            </div>
            <pre
              v-if="previewText"
              class="pe-mono-box enc-cmd-box"
            >{{ previewText }}</pre>
            <div
              v-else
              class="pe-mono-box enc-cmd-empty"
              :style="{ color: previewError ? 'var(--warn)' : 'var(--text-3)' }"
            >
              {{
                !selectedFile
                  ? "Select a file or directory on the left to generate the exact ffmpeg command."
                  : previewLoading
                    ? "Querying backend dry-run..."
                    : previewError || "No dry-run commands returned."
              }}
            </div>
          </div>

          <div class="enc-actions-row">
            <button
              type="button"
              class="pe-btn-primary"
              :disabled="!selectedFile || starting || availableBackends.length === 0"
              @click="startEncode"
            >
              <PeIcon
                name="play"
                :size="14"
              />
              <span>{{ starting ? "Starting..." : "Start encode" }}</span>
            </button>
            <span
              v-if="availableBackends.length === 0 && !backendsLoading"
              class="enc-warn-text"
            >
              No supported hardware AV1 encoder (QSV, NVENC, AMF) reported by ffmpeg on this host.
            </span>
            <span
              v-if="submitMessage"
              style="color: var(--ok); font-size: 12px"
            >{{ submitMessage }}</span>
            <span
              v-if="submitError"
              style="color: var(--err); font-size: 12px"
            >{{ submitError }}</span>
          </div>
        </div>

        <!-- Resizable Dock: Encode Jobs + Live Streaming Output Log -->
        <PeDock
          ref="dockRef"
          storage-key="pe.dock.encode"
          :default-height="260"
          :initial-collapsed="true"
        >
          <template #tabs>
            <button
              type="button"
              :class="['pe-tab', { 'pe-tab-active': dockTab === 'jobs' }]"
              @click="dockTab = 'jobs'"
            >
              <PeIcon
                name="encode"
                :size="13"
              />
              <span>Encode jobs</span>
              <span class="pe-tab-count">{{ jobs.length }}</span>
            </button>
            <button
              type="button"
              :class="['pe-tab', { 'pe-tab-active': dockTab === 'output' }]"
              @click="dockTab = 'output'"
            >
              <PeIcon
                name="terminal"
                :size="13"
              />
              <span>Output log</span>
              <span
                v-if="encodeLogLines.length"
                class="pe-tab-count"
              >{{ encodeLogLines.length }}</span>
            </button>
          </template>

          <template #actions>
            <span
              v-if="activeEncodeJobId"
              class="pe-mono enc-dock-id"
            >{{ activeEncodeJobId }}</span>
            <span
              v-if="activeEncodeJobId && encodeConnected"
              class="pe-status-inline enc-sse-state"
              style="color: var(--ok)"
            >
              <span
                class="pe-status-sq"
                style="background: var(--ok)"
              />
              <span>Live</span>
            </span>
          </template>

          <template v-if="dockTab === 'jobs'">
            <PeState
              v-if="jobsError"
              state="error"
              :message="jobsError"
              @retry="loadJobs"
            />
            <div
              v-else-if="jobsLoading"
              class="enc-dock-empty"
            >
              Loading encode jobs...
            </div>
            <div
              v-else-if="jobs.length === 0"
              class="enc-dock-empty"
            >
              No encode jobs started in this server session.
            </div>
            <table
              v-else
              class="pe-table"
            >
              <thead>
                <tr>
                  <th style="width: 190px">
                    Job ID
                  </th>
                  <th style="width: 90px">
                    Encoder
                  </th>
                  <th style="width: 150px">
                    Progress
                  </th>
                  <th
                    class="pe-num-col"
                    style="width: 84px"
                  >
                    Files
                  </th>
                  <th style="width: 96px">
                    Status
                  </th>
                  <th>Detail</th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="j in jobs"
                  :key="j.jobId"
                  :class="['enc-job-row', { 'pe-row-selected': activeEncodeJobId === j.jobId }]"
                  tabindex="0"
                  @click="activeEncodeJobId = j.jobId; dockTab = 'output'"
                  @keydown.enter.self="activeEncodeJobId = j.jobId; dockTab = 'output'"
                >
                  <td class="pe-mono enc-muted">
                    {{ j.jobId }}
                  </td>
                  <td class="pe-mono">
                    {{ j.encoder || "auto" }}
                  </td>
                  <td>
                    <div class="enc-prog-cell">
                      <div class="pe-progress-track">
                        <div
                          class="pe-progress-fill"
                          :style="{
                            width: `${Math.round((j.progress ?? 0) * (j.progress && j.progress <= 1 ? 100 : 1))}%`,
                            background: statusColorVar(j.status),
                          }"
                        />
                      </div>
                      <span class="pe-tabular enc-prog-pct">
                        {{ Math.round((j.progress ?? 0) * (j.progress && j.progress <= 1 ? 100 : 1)) }}%
                      </span>
                    </div>
                  </td>
                  <td class="pe-num-col enc-muted">
                    {{ j.filesDone ?? 0 }}/{{ j.filesTotal ?? 0 }}
                  </td>
                  <td>
                    <span :class="statusTagClass(j.status)">
                      <span
                        class="pe-status-sq"
                        :style="{ background: statusColorVar(j.status) }"
                      />
                      <span>{{ statusLabel(j.status) }}</span>
                    </span>
                  </td>
                  <td
                    class="pe-mono pe-truncate"
                    :style="{ color: j.error ? 'var(--err)' : 'var(--text-3)' }"
                  >
                    {{ j.error || "—" }}
                  </td>
                </tr>
              </tbody>
            </table>
          </template>

          <PeLogViewer
            v-else
            :lines="encodeLogLines"
            :empty-text="activeEncodeJobId ? 'Waiting for encode output...' : 'Select or start an encode job to view its live output.'"
            copy-key="enc-job-log"
          />
        </PeDock>
      </div>
    </div>
  </div>
</template>

<style scoped>
.enc-root {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
}

.enc-hw-strip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.enc-hw-off {
  opacity: 0.65;
}

.enc-main-split {
  flex: 1;
  display: flex;
  min-height: 0;
  overflow: hidden;
}

.enc-source-pane {
  width: clamp(290px, 28%, 380px);
  flex-shrink: 0;
  border-right: 1px solid var(--hairline);
  background: var(--bg-chrome);
  display: flex;
  flex-direction: column;
  min-height: 0;
}

.enc-roots-bar {
  display: flex;
  align-items: center;
  gap: 2px;
  padding: 0 10px;
  overflow-x: auto;
  border-bottom: 1px solid var(--hairline);
  scrollbar-width: none;
  flex-shrink: 0;
}

.enc-roots-bar::-webkit-scrollbar {
  display: none;
}

.enc-root-tab {
  height: 36px;
  padding: 0 10px;
  border: none;
  border-bottom: 2px solid transparent;
  background: transparent;
  color: var(--text-2);
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
}

.enc-root-tab:hover {
  color: var(--text-1);
}

.enc-root-tab--active {
  color: var(--text-1);
  border-bottom-color: var(--accent);
}

.enc-source-head {
  padding: 10px 14px;
  border-bottom: 1px solid var(--hairline);
  background: var(--bg-surface);
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
  min-height: 44px;
}

.enc-source-head-actions {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  flex-shrink: 0;
}

.enc-crumbs {
  display: flex;
  align-items: center;
  gap: 5px;
  min-width: 0;
  overflow-x: auto;
  white-space: nowrap;
}

.enc-crumb {
  padding: 0 2px;
  border: none;
  background: transparent;
  color: var(--text-1);
  font-size: 13.5px;
  font-weight: 600;
  cursor: pointer;
}

.enc-crumb:hover {
  color: var(--accent-text);
  text-decoration: underline;
}

.enc-crumb-sep {
  color: var(--text-3);
  font-size: 12px;
}

.enc-source-list {
  flex: 1;
  overflow-y: auto;
}

.enc-source-empty {
  padding: 18px 14px;
  font-size: 13px;
  color: var(--text-3);
}

.enc-source-item {
  padding: 10px 14px;
  border-bottom: 1px solid var(--hairline);
  border-left: 3px solid transparent;
  cursor: pointer;
  display: flex;
  flex-direction: column;
  gap: 4px;
  transition: background-color 80ms ease;
}

.enc-source-item:hover {
  background: var(--bg-surface);
}

.enc-source-item--selected {
  background: var(--bg-selected);
  border-left-color: var(--accent);
}

.enc-source-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.enc-source-name {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.enc-source-icon {
  color: var(--text-3);
}

.enc-source-item--selected .enc-source-icon {
  color: var(--accent-text);
}

.enc-open-dir {
  flex-shrink: 0;
}

.enc-source-meta {
  display: flex;
  justify-content: space-between;
  font-size: 12px;
  color: var(--text-3);
  padding-left: 22px;
}

.enc-right-col {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  min-height: 0;
}

.enc-workbench {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 24px 28px;
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.enc-selected-bar {
  display: flex;
  align-items: center;
  gap: 12px;
  font-size: 14px;
  padding-bottom: 14px;
  border-bottom: 1px solid var(--hairline);
}

.enc-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 16px 20px;
}

@media (max-width: 640px) {
  .enc-grid {
    grid-template-columns: 1fr;
  }
}

.enc-opts-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 14px;
  flex-wrap: wrap;
}

.enc-specs-strip {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  border-top: 1px solid var(--hairline);
  border-bottom: 1px solid var(--hairline);
  background: var(--bg-surface);
}

.enc-spec-cell {
  padding: 10px 14px;
  border-right: 1px solid var(--hairline);
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.enc-spec-cell:last-child {
  border-right: none;
}

.enc-spec-k {
  font-size: 12px;
  color: var(--text-3);
}

.enc-spec-v {
  font-size: 13px;
  font-weight: 500;
  color: var(--text-1);
}

@media (max-width: 720px) {
  .enc-specs-strip {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .enc-spec-cell:nth-child(2) {
    border-right: none;
  }

  .enc-spec-cell:nth-child(1),
  .enc-spec-cell:nth-child(2) {
    border-bottom: 1px solid var(--hairline);
  }
}

.enc-preview-row {
  margin-bottom: 8px;
}

.enc-preview-actions {
  display: inline-flex;
  gap: 6px;
}

.enc-cmd-box {
  margin: 0;
  min-height: 88px;
  max-height: 220px;
  overflow: auto;
  white-space: pre-wrap;
  word-break: break-all;
}

.enc-cmd-empty {
  font-family: var(--pe-font-ui);
  font-size: 13.5px;
  min-height: 64px;
  display: flex;
  align-items: center;
}

.enc-actions-row {
  display: flex;
  align-items: center;
  gap: 14px;
  flex-wrap: wrap;
}

.enc-warn-text {
  font-size: 13px;
  color: var(--warn);
}

.enc-dock-id,
.enc-sse-state {
  font-size: 12.5px;
  color: var(--text-3);
}

.enc-dock-empty {
  padding: 18px 20px;
  font-size: 13px;
  color: var(--text-3);
}

.enc-job-row {
  cursor: pointer;
}

.enc-prog-cell {
  display: flex;
  align-items: center;
  gap: 8px;
}

.enc-prog-pct {
  font-size: 13px;
  width: 38px;
  text-align: right;
  color: var(--text-2);
}

.enc-muted {
  color: var(--text-2);
}

@media (max-width: 820px) {
  .enc-main-split {
    flex-direction: column;
  }

  .enc-source-pane {
    width: 100%;
    max-height: 200px;
    border-right: none;
    border-bottom: 1px solid var(--hairline);
  }
}
</style>
