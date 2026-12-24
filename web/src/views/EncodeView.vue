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

// File browser under downloads root
const dirStack = ref<{ id: string; name: string }[]>([]);
const entries = ref<FileEntry[]>([]);
const filesLoading = ref(true);
const filesError = ref("");
const selectedFile = ref<FileEntry | null>(null);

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
const activeEncodeJobId = ref<string | null>(null);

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

const deviceOptions = computed<{ value: string; label: string }[]>(() => [
  {
    value: "",
    label: availableDevices.value.length ? "Default device" : "Auto / none detected",
  },
  ...availableDevices.value.map((d) => ({ value: d, label: d })),
]);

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

async function loadFiles(dirId?: string): Promise<void> {
  filesLoading.value = true;
  filesError.value = "";
  const { data, error, response } = await api.GET("/api/v1/files", {
    params: dirId ? { query: { dir: dirId } } : undefined,
  });
  filesLoading.value = false;
  if (!response.ok || !data) {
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

function enterDir(entry: FileEntry): void {
  if (!entry.isDir) return;
  dirStack.value = [...dirStack.value, { id: entry.id, name: entry.name }];
  void loadFiles(entry.id);
}

function goUpDir(): void {
  if (dirStack.value.length === 0) return;
  const next = dirStack.value.slice(0, -1);
  dirStack.value = next;
  const parent = next[next.length - 1];
  void loadFiles(parent?.id);
}

function goToCrumb(idx: number): void {
  const next = idx < 0 ? [] : dirStack.value.slice(0, idx + 1);
  dirStack.value = next;
  const parent = next[next.length - 1];
  void loadFiles(parent?.id);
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
  void loadFiles();
  void loadJobs();
  startPolling();
});

onActivated(() => {
  consumePendingSource();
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
          class="pe-status-inline enc-hw-item"
          :title="b.devices?.length ? `Devices: ${b.devices.join(', ')}` : (b.reason || '')"
        >
          <span
            class="pe-status-sq"
            :style="{ background: b.available ? 'var(--ok)' : 'var(--text-3)' }"
          />
          <span
            class="pe-mono"
            :style="{ color: b.available ? 'var(--text-1)' : 'var(--text-3)' }"
          >{{ b.name }}</span>
        </span>
      </div>
      <button
        type="button"
        class="pe-btn-secondary pe-btn-sm"
        @click="loadFiles(dirStack[dirStack.length - 1]?.id); loadJobs()"
      >
        <PeIcon
          name="refresh"
          :size="13"
        />
        <span>Refresh</span>
      </button>
    </Teleport>

    <div class="enc-main-split">
      <!-- Left Source Browser Pane with Breadcrumbs -->
      <aside class="enc-source-pane">
        <div class="enc-source-head">
          <div class="enc-crumbs">
            <button
              type="button"
              class="enc-crumb"
              @click="goToCrumb(-1)"
            >
              Downloads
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

        <div class="enc-source-list">
          <PeState
            v-if="filesError"
            state="error"
            :message="filesError"
            @retry="loadFiles(dirStack[dirStack.length - 1]?.id)"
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
            <span class="pe-mono">{{ selectedFile ? selectedFile.name : "None selected" }}</span>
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

          <div class="enc-opts-row">
            <label class="pe-check-row">
              <input
                v-model="removeOriginal"
                type="checkbox"
                class="pe-checkbox"
              >
              <span>Remove original after successful encode</span>
            </label>
            <span class="enc-spec-note">
              Container: Matroska (.mkv), audio &amp; subtitles stream-copied, metadata preserved
            </span>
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
          storage-key="pe.dock.encode"
          :default-height="230"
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
  gap: 10px;
  font-size: 12px;
}

.enc-hw-item {
  font-weight: 400;
}

.enc-main-split {
  flex: 1;
  display: flex;
  min-height: 0;
  overflow: hidden;
}

.enc-source-pane {
  width: 248px;
  flex-shrink: 0;
  border-right: 1px solid var(--hairline);
  background: var(--bg-chrome);
  display: flex;
  flex-direction: column;
  min-height: 0;
}

.enc-source-head {
  padding: 6px 10px;
  border-bottom: 1px solid var(--hairline);
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 6px;
  min-height: 36px;
}

.enc-crumbs {
  display: flex;
  align-items: center;
  gap: 4px;
  min-width: 0;
  overflow-x: auto;
  white-space: nowrap;
}

.enc-crumb {
  padding: 0 2px;
  border: none;
  background: transparent;
  color: var(--text-2);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
}

.enc-crumb:hover {
  color: var(--text-1);
  text-decoration: underline;
}

.enc-crumb-sep {
  color: var(--text-3);
  font-size: 11px;
}

.enc-source-list {
  flex: 1;
  overflow-y: auto;
}

.enc-source-empty {
  padding: 14px 12px;
  font-size: 12px;
  color: var(--text-3);
}

.enc-source-item {
  padding: 7px 10px;
  border-bottom: 1px solid var(--hairline);
  border-left: 2px solid transparent;
  cursor: pointer;
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.enc-source-item:hover {
  background: var(--bg-elevated);
}

.enc-source-item--selected {
  background: var(--bg-selected);
  border-left-color: var(--accent);
}

.enc-source-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
}

.enc-source-name {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.enc-source-icon {
  color: var(--text-3);
}

.enc-source-item--selected .enc-source-icon {
  color: var(--accent);
}

.enc-open-dir {
  flex-shrink: 0;
}

.enc-source-meta {
  display: flex;
  justify-content: space-between;
  font-size: 11px;
  color: var(--text-3);
  padding-left: 19px;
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
  padding: 16px 20px;
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.enc-selected-bar {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: 12.5px;
  padding-bottom: 10px;
  border-bottom: 1px solid var(--hairline);
}

.enc-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(180px, 1fr));
  gap: 12px;
}

.enc-opts-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.enc-spec-note {
  font-size: 12px;
  color: var(--text-3);
}

.enc-preview-row {
  margin-bottom: 6px;
}

.enc-preview-actions {
  display: inline-flex;
  gap: 4px;
}

.enc-cmd-box {
  margin: 0;
  max-height: 150px;
  overflow: auto;
  white-space: pre-wrap;
  word-break: break-all;
}

.enc-cmd-empty {
  font-family: var(--pe-font-ui);
  font-size: 12px;
}

.enc-actions-row {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
}

.enc-warn-text {
  font-size: 12px;
  color: var(--warn);
}

.enc-dock-id,
.enc-sse-state {
  font-size: 12px;
  color: var(--text-3);
}

.enc-dock-empty {
  padding: 14px;
  font-size: 12px;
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
  font-size: 12px;
  width: 34px;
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
