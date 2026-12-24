<script setup lang="ts">
import { computed, onActivated, onBeforeUnmount, onDeactivated, onMounted, ref, watch } from "vue";
import { api, eventStream } from "../api/client";
import PeDialog from "../components/PeDialog.vue";
import PeDock from "../components/PeDock.vue";
import PeEmpty from "../components/PeEmpty.vue";
import PeIcon from "../components/PeIcon.vue";
import PeSelect from "../components/PeSelect.vue";
import PeState from "../components/PeState.vue";
import { useAppState, useViewInspector } from "../composables/useAppState";
import { useCopy } from "../composables/useCopy";
import {
  apiErrorMessage,
  formatBytes,
  formatTimestamp,
  statusColorVar,
  statusLabel,
  statusTagClass,
} from "../composables/useFormat";

interface TorrentFile {
  path: string;
  bytes: number;
  selected: boolean;
}

interface TorrentInspect {
  infoHash: string;
  name: string;
  sizeBytes: number;
  isPrivate?: boolean;
  files: TorrentFile[];
  fromUpload?: boolean;
  sourceMagnet?: string;
}

interface ImportTarget {
  kind: string;
  target?: string;
}

interface TorrentEntry {
  id: string;
  name: string;
  desired: string;
  phase: string;
  importTarget?: ImportTarget;
  addedAt?: string;
  error?: string;
}

interface TorrentStatus {
  runner: string;
  active: number;
  paused: number;
  completed: number;
  bytesDownloaded: number;
}

const { activeView, pendingTorrentFile, pendingTorrentMagnet } = useAppState();
const { copiedKey, copy } = useCopy();

const isActive = computed(() => activeView.value === "torrent");

const magnetInput = ref("");
const fileInputRef = ref<HTMLInputElement | null>(null);
const inspecting = ref(false);
const inspected = ref<TorrentInspect | null>(null);
const fileFilter = ref("");
const chosenPaths = ref<Set<string>>(new Set());
const enqueuePaused = ref(false);
const enqueueTargetKind = ref<"none" | "vault">("vault");
const enqueueTargetCol = ref("");
const enqueueing = ref(false);

const enqueueTargetOptions: { value: "none" | "vault"; label: string }[] = [
  { value: "vault", label: "Import: Vault" },
  { value: "none", label: "Import: None" },
];

const modalTargetOptions: { value: "none" | "vault"; label: string }[] = [
  { value: "vault", label: "Vault collection" },
  { value: "none", label: "None (download root only)" },
];

const queue = ref<TorrentEntry[]>([]);
const status = ref<TorrentStatus | null>(null);
const loading = ref(true);
const loadError = ref("");
const notice = ref("");
const errorBanner = ref("");
const actingKey = ref<string | null>(null);

const selectedEntryId = ref<string | null>(null);
const dockTab = ref<"inspect" | "details">("inspect");
const dockRef = ref<InstanceType<typeof PeDock> | null>(null);

// Import target modal
const targetDialogOpen = ref(false);
const targetEntry = ref<TorrentEntry | null>(null);
const targetKind = ref<"none" | "vault">("vault");
const targetValue = ref("");
const savingTarget = ref(false);

let pollTimer: ReturnType<typeof setInterval> | null = null;

const selectedEntry = computed<TorrentEntry | null>(() => {
  if (selectedEntryId.value) {
    const found = queue.value.find((e) => e.id === selectedEntryId.value);
    if (found) return found;
  }
  return queue.value[0] ?? null;
});

const showInspectorPortal = computed(() => Boolean(isActive.value && selectedEntry.value));
useViewInspector(showInspectorPortal);

watch([inspected, selectedEntry], ([nextInspect, nextEntry]) => {
  if (nextInspect || nextEntry) {
    dockRef.value?.expand?.();
  }
});

const filteredInspectedFiles = computed(() => {
  if (!inspected.value) return [];
  const q = fileFilter.value.trim().toLowerCase();
  if (!q) return inspected.value.files;
  return inspected.value.files.filter((f) => f.path.toLowerCase().includes(q));
});

const selectedInspectBytes = computed(() => {
  if (!inspected.value) return 0;
  return inspected.value.files
    .filter((f) => chosenPaths.value.has(f.path))
    .reduce((acc, f) => acc + f.bytes, 0);
});

const allInspectChosen = computed(() =>
  Boolean(
    inspected.value &&
      inspected.value.files.length > 0 &&
      inspected.value.files.every((f) => chosenPaths.value.has(f.path)),
  ),
);

function canStart(e: TorrentEntry): boolean {
  const p = e.phase.toLowerCase();
  const d = e.desired.toLowerCase();
  if (p === "completed" || p === "cancelled") return false;
  return d === "paused" || p === "paused" || p === "queued";
}

function canPause(e: TorrentEntry): boolean {
  const p = e.phase.toLowerCase();
  const d = e.desired.toLowerCase();
  if (p === "completed" || p === "cancelled" || p === "failed") return false;
  return d !== "paused" && p !== "paused";
}

function canRetry(e: TorrentEntry): boolean {
  const p = e.phase.toLowerCase();
  return p === "failed" || p === "error" || p === "cancelled";
}

function canCancel(e: TorrentEntry): boolean {
  const p = e.phase.toLowerCase();
  return p !== "completed" && p !== "cancelled";
}

function hasActiveEntries(): boolean {
  return queue.value.some((e) => {
    const p = e.phase.toLowerCase();
    return p === "downloading" || p === "metadata" || p === "queued" || p === "starting" || p === "enqueuing";
  });
}

function syncPolling(): void {
  if (isActive.value && hasActiveEntries()) {
    if (!pollTimer) {
      pollTimer = setInterval(() => void loadQueue(), 4000);
    }
  } else if (pollTimer) {
    clearInterval(pollTimer);
    pollTimer = null;
  }
}

async function loadQueue(): Promise<void> {
  loading.value = queue.value.length === 0;
  loadError.value = "";
  const [qRes, sRes] = await Promise.all([
    api.GET("/api/v1/torrents/queue"),
    api.GET("/api/v1/torrents/status"),
  ]);
  loading.value = false;

  if (!qRes.response.ok || !qRes.data) {
    loadError.value = apiErrorMessage(
      qRes.response.status,
      qRes.error,
      `Could not load torrent queue (${qRes.response.status})`,
    );
    return;
  }
  const body = qRes.data as unknown as { entries?: TorrentEntry[] };
  queue.value = body.entries ?? [];
  if (!selectedEntryId.value && queue.value.length > 0) {
    selectedEntryId.value = queue.value[0].id;
  }
  if (sRes.response.ok && sRes.data) {
    status.value = sRes.data as unknown as TorrentStatus;
  }
  syncPolling();
}

async function inspectMagnet(): Promise<void> {
  const m = magnetInput.value.trim();
  if (!m || inspecting.value) return;
  inspecting.value = true;
  errorBanner.value = "";
  notice.value = "";
  const { data, error, response } = await api.POST("/api/v1/torrents/inspect", {
    body: { magnet: m },
  });
  inspecting.value = false;
  if (!response.ok || !data) {
    errorBanner.value = apiErrorMessage(response.status, error, `Inspect failed (${response.status})`);
    return;
  }
  const info = data as unknown as TorrentInspect;
  inspected.value = { ...info, fromUpload: false, sourceMagnet: m };
  chosenPaths.value = new Set(info.files.map((f) => f.path));
  fileFilter.value = "";
  dockTab.value = "inspect";
}

async function inspectFile(file: File): Promise<void> {
  inspecting.value = true;
  errorBanner.value = "";
  notice.value = "";
  const form = new FormData();
  form.append("torrent", file);
  const { url, headers } = eventStream("/api/v1/torrents/inspect");
  try {
    const res = await fetch(url, { method: "POST", headers, body: form });
    inspecting.value = false;
    if (!res.ok) {
      let msg = `Inspect failed (${res.status})`;
      try {
        const errDoc = (await res.json()) as { error?: { code?: string; message?: string } };
        msg = apiErrorMessage(res.status, errDoc, msg);
      } catch {
        /* ignore */
      }
      errorBanner.value = msg;
      return;
    }
    const info = (await res.json()) as TorrentInspect;
    inspected.value = { ...info, fromUpload: true };
    chosenPaths.value = new Set(info.files.map((f) => f.path));
    fileFilter.value = "";
    dockTab.value = "inspect";
  } catch {
    inspecting.value = false;
    errorBanner.value = "Could not upload .torrent file for inspection.";
  }
}

function handleFilePick(e: Event): void {
  const input = e.target as HTMLInputElement;
  const file = input.files?.[0];
  input.value = "";
  if (file) void inspectFile(file);
}

function toggleFile(path: string): void {
  const next = new Set(chosenPaths.value);
  if (next.has(path)) next.delete(path);
  else next.add(path);
  chosenPaths.value = next;
}

function toggleAllFiles(): void {
  if (!inspected.value) return;
  if (allInspectChosen.value) {
    chosenPaths.value = new Set();
  } else {
    chosenPaths.value = new Set(inspected.value.files.map((f) => f.path));
  }
}

async function enqueueInspected(): Promise<void> {
  if (!inspected.value || enqueueing.value) return;
  const source = inspected.value.sourceMagnet || magnetInput.value.trim();
  if (!source) {
    errorBanner.value = "Paste a magnet URI above to enqueue (uploaded .torrent preview is read-only).";
    return;
  }
  const selection = [...chosenPaths.value];
  if (selection.length === 0) {
    errorBanner.value = "Select at least one file before enqueueing.";
    return;
  }
  enqueueing.value = true;
  errorBanner.value = "";
  notice.value = "";
  const importTarget =
    enqueueTargetKind.value === "none"
      ? { kind: "none" as const }
      : {
          kind: "vault" as const,
          ...(enqueueTargetCol.value.trim() ? { target: enqueueTargetCol.value.trim() } : {}),
        };

  const { data, error, response } = await api.POST("/api/v1/torrents/queue", {
    body: {
      source,
      selection,
      paused: enqueuePaused.value,
      importTarget,
    },
  });
  enqueueing.value = false;
  if (!response.ok) {
    errorBanner.value = apiErrorMessage(response.status, error, `Enqueue failed (${response.status})`);
    return;
  }
  const added = data as unknown as TorrentEntry | undefined;
  notice.value = `Enqueued ${added?.name || inspected.value.name} (${selection.length} files).`;
  inspected.value = null;
  magnetInput.value = "";
  if (added?.id) selectedEntryId.value = added.id;
  dockTab.value = "details";
  await loadQueue();
}

async function runQueueAction(id: string, action: "start" | "pause" | "retry" | "cancel"): Promise<void> {
  actingKey.value = `${id}:${action}`;
  errorBanner.value = "";
  notice.value = "";
  const res =
    action === "start"
      ? await api.POST("/api/v1/torrents/queue/{id}/start", { params: { path: { id } } })
      : action === "pause"
        ? await api.POST("/api/v1/torrents/queue/{id}/pause", { params: { path: { id } } })
        : action === "retry"
          ? await api.POST("/api/v1/torrents/queue/{id}/retry", { params: { path: { id } } })
          : await api.POST("/api/v1/torrents/queue/{id}/cancel", { params: { path: { id } } });

  actingKey.value = null;
  if (!res.response.ok) {
    errorBanner.value = apiErrorMessage(
      res.response.status,
      res.error,
      `${action} failed (${res.response.status})`,
    );
  }
  await loadQueue();
}

function selectQueueRow(entry: TorrentEntry): void {
  selectedEntryId.value = entry.id;
  if (!inspected.value) {
    dockTab.value = "details";
  }
}

function openTargetDialog(entry: TorrentEntry): void {
  targetEntry.value = entry;
  targetKind.value = entry.importTarget?.kind === "none" ? "none" : "vault";
  targetValue.value = entry.importTarget?.target ?? "";
  targetDialogOpen.value = true;
}

async function saveImportTarget(): Promise<void> {
  if (!targetEntry.value) return;
  savingTarget.value = true;
  errorBanner.value = "";
  const body =
    targetKind.value === "none"
      ? { kind: "none" as const }
      : {
          kind: "vault" as const,
          ...(targetValue.value.trim() ? { target: targetValue.value.trim() } : {}),
        };
  const { error, response } = await api.PUT("/api/v1/torrents/queue/{id}/import-target", {
    params: { path: { id: targetEntry.value.id } },
    body,
  });
  savingTarget.value = false;
  targetDialogOpen.value = false;
  if (!response.ok) {
    errorBanner.value = apiErrorMessage(
      response.status,
      error,
      `Set import target failed (${response.status})`,
    );
    return;
  }
  await loadQueue();
}

function formatImportTarget(t?: ImportTarget): string {
  if (!t || t.kind === "none") return "None";
  return t.target ? `${t.kind}:${t.target}` : t.kind;
}

function consumePending(): void {
  if (pendingTorrentFile.value) {
    const f = pendingTorrentFile.value;
    pendingTorrentFile.value = null;
    void inspectFile(f);
  }
  if (pendingTorrentMagnet.value) {
    const m = pendingTorrentMagnet.value;
    pendingTorrentMagnet.value = null;
    magnetInput.value = m;
    void inspectMagnet();
  }
}

watch(pendingTorrentFile, (file) => {
  if (file) consumePending();
});

watch(pendingTorrentMagnet, (magnet) => {
  if (magnet) consumePending();
});

onMounted(() => {
  void loadQueue();
  consumePending();
});

onActivated(() => {
  void loadQueue();
  consumePending();
});

onDeactivated(() => {
  if (pollTimer) {
    clearInterval(pollTimer);
    pollTimer = null;
  }
});

onBeforeUnmount(() => {
  if (pollTimer) {
    clearInterval(pollTimer);
    pollTimer = null;
  }
});
</script>

<template>
  <div class="tor-root">
    <Teleport
      v-if="isActive"
      to="#pe-toolbar-controls"
    >
      <div
        v-if="status"
        class="tor-status-readout pe-tabular"
      >
        <span :class="['pe-tag', status.runner === 'owned' ? 'pe-tag--ok' : 'pe-tag--warn']">
          <span
            class="pe-status-sq"
            :style="{ background: status.runner === 'owned' ? 'var(--ok)' : 'var(--warn)' }"
          />
          <span>Runner: {{ status.runner }}</span>
        </span>
        <span class="pe-tag">Active: {{ status.active }}</span>
        <span class="pe-tag">Completed: {{ status.completed }}</span>
      </div>
      <button
        type="button"
        class="pe-btn-secondary pe-btn-sm"
        @click="loadQueue"
      >
        <PeIcon
          name="refresh"
          :size="13"
        />
        <span>Refresh</span>
      </button>
    </Teleport>

    <!-- Magnet / .torrent inspect strip -->
    <div class="tor-intake">
      <input
        v-model="magnetInput"
        class="pe-input pe-mono tor-magnet-input"
        type="text"
        autocomplete="off"
        placeholder="magnet:?xt=urn:btih:..."
        aria-label="Magnet URI"
        @keydown.enter="inspectMagnet"
      >
      <button
        type="button"
        class="pe-btn-primary"
        :disabled="!magnetInput.trim() || inspecting"
        @click="inspectMagnet"
      >
        <PeIcon
          name="search"
          :size="14"
        />
        <span>{{ inspecting ? "Inspecting..." : "Inspect magnet" }}</span>
      </button>
      <input
        ref="fileInputRef"
        type="file"
        accept=".torrent"
        class="pe-sr-only"
        aria-label="Choose .torrent file"
        @change="handleFilePick"
      >
      <button
        type="button"
        class="pe-btn-secondary"
        :disabled="inspecting"
        @click="fileInputRef?.click()"
      >
        <PeIcon
          name="upload"
          :size="14"
        />
        <span>Preview .torrent</span>
      </button>
    </div>

    <div
      v-if="errorBanner || notice"
      :class="['tor-strip', { 'tor-strip--err': Boolean(errorBanner) }]"
      role="status"
    >
      <span class="tor-strip-msg">
        <PeIcon
          :name="errorBanner ? 'alert' : 'check'"
          :size="13"
        />
        <span>{{ errorBanner || notice }}</span>
      </span>
      <button
        type="button"
        class="pe-btn-ghost pe-btn-xs"
        @click="errorBanner = ''; notice = ''"
      >
        <PeIcon
          name="close"
          :size="12"
        />
        <span>Dismiss</span>
      </button>
    </div>

    <!-- Top Queue Table -->
    <div class="tor-table-pane">
      <PeState
        v-if="loadError"
        state="error"
        :message="loadError"
        @retry="loadQueue"
      />
      <PeState
        v-else-if="loading"
        state="loading"
        message="Loading torrent queue..."
      />
      <PeEmpty
        v-else-if="queue.length === 0"
        icon="torrent"
        title="Torrent queue is empty"
        hint="Inspect a magnet URI above, pick the exact files you want in the resizable bottom pane, and enqueue them."
      >
        <template #actions>
          <button
            type="button"
            class="pe-btn-secondary pe-btn-sm"
            :disabled="inspecting"
            @click="fileInputRef?.click()"
          >
            <PeIcon
              name="upload"
              :size="13"
            />
            <span>Preview local .torrent</span>
          </button>
        </template>
      </PeEmpty>
      <table
        v-else
        class="pe-table"
      >
        <thead>
          <tr>
            <th>Name</th>
            <th style="width: 140px">
              Entry ID
            </th>
            <th style="width: 90px">
              Desired
            </th>
            <th style="width: 108px">
              Phase
            </th>
            <th style="width: 120px">
              Import target
            </th>
            <th
              class="pe-num-col"
              style="width: 150px"
            >
              Added
            </th>
            <th
              class="pe-num-col"
              style="width: 210px"
            >
              Actions
            </th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="e in queue"
            :key="e.id"
            :class="['tor-row', { 'pe-row-selected': selectedEntry?.id === e.id }]"
            tabindex="0"
            @click="selectQueueRow(e)"
            @keydown.enter.self="selectQueueRow(e)"
            @keydown.space.prevent.self="selectQueueRow(e)"
          >
            <td class="tor-cell-name pe-truncate">
              {{ e.name }}
            </td>
            <td class="pe-mono tor-muted pe-truncate">
              {{ e.id }}
            </td>
            <td class="tor-muted">
              {{ statusLabel(e.desired) }}
            </td>
            <td>
              <span :class="statusTagClass(e.phase)">
                <span
                  class="pe-status-sq"
                  :style="{ background: statusColorVar(e.phase) }"
                />
                <span>{{ statusLabel(e.phase) }}</span>
              </span>
            </td>
            <td class="pe-mono tor-muted">
              {{ formatImportTarget(e.importTarget) }}
            </td>
            <td class="pe-num-col tor-muted">
              {{ formatTimestamp(e.addedAt) }}
            </td>
            <td
              class="pe-num-col"
              @click.stop
              @keydown.stop
            >
              <div class="tor-actions">
                <button
                  v-if="canStart(e)"
                  type="button"
                  class="pe-btn-secondary pe-btn-xs"
                  :disabled="actingKey === `${e.id}:start`"
                  @click="runQueueAction(e.id, 'start')"
                >
                  <PeIcon
                    name="play"
                    :size="11"
                  />
                  <span>Start</span>
                </button>
                <button
                  v-if="canPause(e)"
                  type="button"
                  class="pe-btn-ghost pe-btn-xs"
                  :disabled="actingKey === `${e.id}:pause`"
                  @click="runQueueAction(e.id, 'pause')"
                >
                  <PeIcon
                    name="pause"
                    :size="11"
                  />
                  <span>Pause</span>
                </button>
                <button
                  v-if="canRetry(e)"
                  type="button"
                  class="pe-btn-secondary pe-btn-xs"
                  :disabled="actingKey === `${e.id}:retry`"
                  @click="runQueueAction(e.id, 'retry')"
                >
                  <PeIcon
                    name="retry"
                    :size="11"
                  />
                  <span>Retry</span>
                </button>
                <button
                  type="button"
                  class="pe-btn-ghost pe-btn-xs"
                  title="Configure import target"
                  @click="openTargetDialog(e)"
                >
                  <PeIcon
                    name="target"
                    :size="11"
                  />
                  <span>Target</span>
                </button>
                <button
                  v-if="canCancel(e)"
                  type="button"
                  class="pe-btn-destructive pe-btn-xs"
                  :disabled="actingKey === `${e.id}:cancel`"
                  @click="runQueueAction(e.id, 'cancel')"
                >
                  <PeIcon
                    name="ban"
                    :size="11"
                  />
                  <span>Cancel</span>
                </button>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- Resizable Docked Bottom Pane: Inspect files / Entry details -->
    <PeDock
      ref="dockRef"
      storage-key="pe.dock.torrent"
      :default-height="300"
      :initial-collapsed="true"
    >
      <template #tabs>
        <button
          type="button"
          :class="['pe-tab', { 'pe-tab-active': dockTab === 'inspect' }]"
          @click="dockTab = 'inspect'"
        >
          <PeIcon
            name="folder"
            :size="13"
          />
          <span>Inspect files</span>
          <span
            v-if="inspected"
            class="pe-tab-count"
          >{{ inspected.files.length }}</span>
        </button>
        <button
          type="button"
          :class="['pe-tab', { 'pe-tab-active': dockTab === 'details' }]"
          @click="dockTab = 'details'"
        >
          <PeIcon
            name="file-json"
            :size="13"
          />
          <span>Entry details</span>
        </button>
      </template>

      <template #actions>
        <div
          v-if="dockTab === 'inspect' && inspected"
          class="tor-dock-summary pe-tabular"
        >
          <span>Selected: {{ formatBytes(selectedInspectBytes) }} / {{ formatBytes(inspected.sizeBytes) }}</span>
          <button
            type="button"
            class="pe-btn-ghost pe-btn-xs"
            @click="toggleAllFiles"
          >
            <PeIcon
              name="check"
              :size="11"
            />
            <span>{{ allInspectChosen ? "None" : "All" }}</span>
          </button>
          <button
            type="button"
            class="pe-btn-primary pe-btn-xs"
            :disabled="chosenPaths.size === 0 || enqueueing || inspected.fromUpload"
            @click="enqueueInspected"
          >
            <PeIcon
              name="plus"
              :size="12"
            />
            <span>{{ enqueueing ? "Enqueueing..." : `Enqueue (${chosenPaths.size})` }}</span>
          </button>
        </div>
      </template>

      <template v-if="dockTab === 'inspect'">
        <div
          v-if="!inspected"
          class="tor-dock-empty"
        >
          Inspect a magnet URI or .torrent file above to review files and select what to download.
        </div>
        <div v-else>
          <div class="tor-inspect-meta">
            <span style="font-weight: 500">{{ inspected.name }}</span>
            <span class="pe-mono tor-muted">{{ inspected.infoHash }}</span>
            <span
              v-if="inspected.isPrivate"
              style="color: var(--warn)"
            >Private</span>
            <span
              v-if="inspected.fromUpload"
              class="tor-muted"
            >Read-only preview from .torrent file; paste a magnet URI above to enqueue.</span>
            <div
              v-else
              class="tor-enqueue-opts"
            >
              <div class="pe-search-wrap tor-file-filter">
                <PeIcon
                  name="search"
                  :size="12"
                  class="pe-search-icon"
                />
                <input
                  v-model="fileFilter"
                  class="pe-input pe-input-sm"
                  type="text"
                  placeholder="Filter files..."
                  aria-label="Filter inspected files"
                >
              </div>
              <label class="pe-check-row">
                <input
                  v-model="enqueuePaused"
                  type="checkbox"
                  class="pe-checkbox"
                >
                <span>Add paused</span>
              </label>
              <div style="width: 122px">
                <PeSelect
                  v-model="enqueueTargetKind"
                  :options="enqueueTargetOptions"
                  size="sm"
                  aria-label="Import target kind"
                />
              </div>
              <input
                v-if="enqueueTargetKind === 'vault'"
                v-model="enqueueTargetCol"
                class="pe-input pe-input-sm"
                style="width: 126px"
                placeholder="collection (torrent)"
                aria-label="Vault collection"
              >
            </div>
          </div>

          <table class="pe-table">
            <thead>
              <tr>
                <th style="width: 34px" />
                <th>Path</th>
                <th
                  class="pe-num-col"
                  style="width: 100px"
                >
                  Size
                </th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="f in filteredInspectedFiles"
                :key="f.path"
                :class="['tor-row', { 'tor-file-skip': !chosenPaths.has(f.path) }]"
                tabindex="0"
                @click="toggleFile(f.path)"
                @keydown.enter.self="toggleFile(f.path)"
                @keydown.space.prevent.self="toggleFile(f.path)"
              >
                <td>
                  <input
                    type="checkbox"
                    class="pe-checkbox"
                    :checked="chosenPaths.has(f.path)"
                    :aria-label="`Select ${f.path}`"
                    @click.stop
                    @change="toggleFile(f.path)"
                  >
                </td>
                <td class="pe-mono">
                  {{ f.path }}
                </td>
                <td class="pe-num-col">
                  {{ formatBytes(f.bytes) }}
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </template>

      <div
        v-else
        class="tor-details-pad"
      >
        <div
          v-if="!selectedEntry"
          class="tor-dock-empty"
        >
          Select a queue entry to inspect its state and import target.
        </div>
        <div
          v-else
          class="pe-kv-grid"
          style="max-width: 680px"
        >
          <span class="pe-kv-k">Entry ID</span>
          <span class="pe-kv-v pe-mono">{{ selectedEntry.id }}</span>
          <span class="pe-kv-k">Name</span>
          <span class="pe-kv-v">{{ selectedEntry.name }}</span>
          <span class="pe-kv-k">Desired</span>
          <span class="pe-kv-v">{{ statusLabel(selectedEntry.desired) }}</span>
          <span class="pe-kv-k">Phase</span>
          <span
            class="pe-kv-v"
            :style="{ color: statusColorVar(selectedEntry.phase) }"
          >{{ statusLabel(selectedEntry.phase) }}</span>
          <span class="pe-kv-k">Import target</span>
          <span class="pe-kv-v pe-mono">{{ formatImportTarget(selectedEntry.importTarget) }}</span>
          <span class="pe-kv-k">Added</span>
          <span class="pe-kv-v pe-tabular">{{ formatTimestamp(selectedEntry.addedAt) }}</span>
          <template v-if="selectedEntry.error">
            <span class="pe-kv-k">Last error</span>
            <span
              class="pe-kv-v pe-mono"
              style="color: var(--err)"
            >{{ selectedEntry.error }}</span>
          </template>
        </div>
      </div>
    </PeDock>

    <Teleport
      v-if="showInspectorPortal && selectedEntry"
      to="#pe-inspector-content"
    >
      <div class="pe-insp-body">
        <div class="pe-insp-header">
          <span class="pe-insp-header-title">
            <PeIcon
              name="torrent"
              :size="14"
            />
            <span>Selected torrent</span>
          </span>
        </div>
        <div style="font-weight: 500; margin-bottom: 10px">
          {{ selectedEntry.name }}
        </div>
        <div class="pe-kv-grid tor-insp-kv">
          <span class="pe-kv-k">ID</span>
          <span class="pe-kv-v pe-mono">{{ selectedEntry.id }}</span>
          <span class="pe-kv-k">Desired</span>
          <span class="pe-kv-v">{{ statusLabel(selectedEntry.desired) }}</span>
          <span class="pe-kv-k">Phase</span>
          <span class="pe-kv-v">
            <span
              class="pe-status-inline"
              :style="{ color: statusColorVar(selectedEntry.phase) }"
            >
              <span
                class="pe-status-sq"
                :style="{ background: statusColorVar(selectedEntry.phase) }"
              />
              <span>{{ statusLabel(selectedEntry.phase) }}</span>
            </span>
          </span>
          <span class="pe-kv-k">Import</span>
          <span class="pe-kv-v pe-mono">{{ formatImportTarget(selectedEntry.importTarget) }}</span>
          <span class="pe-kv-k">Added</span>
          <span class="pe-kv-v pe-tabular">{{ formatTimestamp(selectedEntry.addedAt) }}</span>
        </div>
        <div
          v-if="selectedEntry.error"
          class="pe-mono-box"
          style="color: var(--err); margin-bottom: 10px"
        >
          {{ selectedEntry.error }}
        </div>
        <div class="tor-insp-actions">
          <button
            type="button"
            class="pe-btn-secondary pe-btn-sm"
            @click="openTargetDialog(selectedEntry)"
          >
            <PeIcon
              name="target"
              :size="13"
            />
            <span>Import target</span>
          </button>
          <button
            type="button"
            :class="['pe-btn-ghost pe-btn-sm', { 'pe-btn-copy--done': copiedKey === 'tor-id' }]"
            @click="copy('tor-id', selectedEntry.id)"
          >
            <PeIcon
              :name="copiedKey === 'tor-id' ? 'check' : 'copy'"
              :size="13"
            />
            <span>{{ copiedKey === "tor-id" ? "Copied ID" : "Copy ID" }}</span>
          </button>
        </div>
      </div>
    </Teleport>

    <PeDialog
      :open="targetDialogOpen"
      @update:open="targetDialogOpen = $event"
    >
      <template #title>
        Set import target
      </template>
      <template #description>
        Configure where completed torrent captures are imported.
      </template>
      <div class="pe-form-stack">
        <div>
          <label
            class="pe-label"
            for="tor-target-kind"
          >Target kind</label>
          <PeSelect
            id="tor-target-kind"
            v-model="targetKind"
            :options="modalTargetOptions"
            aria-label="Target kind"
          />
        </div>
        <div v-if="targetKind === 'vault'">
          <label
            class="pe-label"
            for="tor-target-col"
          >Vault collection (optional)</label>
          <input
            id="tor-target-col"
            v-model="targetValue"
            class="pe-input pe-mono"
            type="text"
            placeholder="torrent"
          >
        </div>
      </div>
      <template #actions>
        <button
          type="button"
          class="pe-btn-secondary pe-btn-sm"
          @click="targetDialogOpen = false"
        >
          Cancel
        </button>
        <button
          type="button"
          class="pe-btn-primary pe-btn-sm"
          :disabled="savingTarget"
          @click="saveImportTarget"
        >
          <PeIcon
            name="save"
            :size="13"
          />
          <span>{{ savingTarget ? "Saving..." : "Save" }}</span>
        </button>
      </template>
    </PeDialog>
  </div>
</template>

<style scoped>
.tor-root {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
}

.tor-status-readout {
  display: flex;
  align-items: center;
  gap: 8px;
}

.tor-intake {
  padding: 14px 20px;
  border-bottom: 1px solid var(--hairline);
  background: var(--bg-surface);
  display: flex;
  gap: 10px;
  align-items: center;
  flex-shrink: 0;
  flex-wrap: wrap;
}

.tor-magnet-input {
  flex: 1 1 280px;
  min-width: 200px;
}

.tor-strip {
  padding: 8px 20px;
  border-bottom: 1px solid var(--hairline);
  border-left: 3px solid var(--ok);
  background: var(--bg-elevated);
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-size: 13px;
  flex-shrink: 0;
}

.tor-strip-msg {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

.tor-strip--err {
  border-left-color: var(--err);
  color: var(--err);
}

.tor-table-pane {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
}

.tor-row {
  cursor: pointer;
}

.tor-file-skip {
  opacity: 0.45;
}

.tor-cell-name {
  font-weight: 500;
  max-width: 280px;
}

.tor-muted {
  color: var(--text-2);
}

.tor-actions {
  display: inline-flex;
  gap: 4px;
  justify-content: flex-end;
}

.tor-dock-summary {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: 13px;
  color: var(--text-2);
}

.tor-dock-empty {
  padding: 18px 20px;
  font-size: 13px;
  color: var(--text-3);
}

.tor-inspect-meta {
  padding: 10px 16px;
  border-bottom: 1px solid var(--hairline);
  background: var(--bg-surface);
  display: flex;
  align-items: center;
  gap: 14px;
  flex-wrap: wrap;
  font-size: 13px;
}

.tor-enqueue-opts {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-left: auto;
  flex-wrap: wrap;
}

.tor-file-filter {
  width: 150px;
}

.tor-details-pad {
  padding: 12px 14px;
}

.tor-insp-kv {
  margin-bottom: 14px;
}

.tor-insp-actions {
  display: flex;
  gap: 8px;
}
</style>
