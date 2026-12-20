<script setup lang="ts">
// TorrentView (M4): inspect a magnet or upload a .torrent, pick files, enqueue,
// and drive the durable queue. serve owns the run loop when it holds the runner
// lock; the status panel reports ownership and counts.
import { onMounted, ref } from "vue";
import { api, eventStream } from "../api/client";
import PvBadge from "../components/PvBadge.vue";
import PvButton from "../components/PvButton.vue";
import PvDialog from "../components/PvDialog.vue";
import PvEmpty from "../components/PvEmpty.vue";
import PvPanel from "../components/PvPanel.vue";
import PvState from "../components/PvState.vue";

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

const magnet = ref("");
const inspecting = ref(false);
const inspected = ref<TorrentInspect | null>(null);
const chosen = ref<Set<string>>(new Set());
const message = ref("");
const loadError = ref("");

const queue = ref<TorrentEntry[]>([]);
const queueLoading = ref(true);
const acting = ref<string | null>(null);
const status = ref<TorrentStatus | null>(null);

const targetDialog = ref(false);
const targetEntry = ref<TorrentEntry | null>(null);
const targetKind = ref<"none" | "vault" | "directory">("vault");
const targetValue = ref("");

async function loadQueue() {
  queueLoading.value = true;
  loadError.value = "";
  const { response } = await api.GET("/v1/torrents/queue");
  queueLoading.value = false;
  if (response.ok) {
    const body = (await response.json()) as { entries?: TorrentEntry[] };
    queue.value = body.entries ?? [];
  } else {
    loadError.value = `Could not load the queue (${response.status}).`;
  }
  const st = await api.GET("/v1/torrents/status");
  if (st.response.ok) status.value = (await st.response.json()) as TorrentStatus;
}

onMounted(loadQueue);

async function inspect() {
  const m = magnet.value.trim();
  if (!m) return;
  inspecting.value = true;
  message.value = "";
  const res = await api.POST("/v1/torrents/inspect", { body: { magnet: m } });
  inspecting.value = false;
  if (!res.response.ok) {
    const e = res.error as { error?: { message?: string } } | undefined;
    message.value = e?.error?.message ?? `Inspect failed (${res.response.status}).`;
    inspected.value = null;
    return;
  }
  const info = (await res.response.json()) as TorrentInspect;
  inspected.value = info;
  chosen.value = new Set(info.files.map((f) => f.path));
}

function toggle(path: string) {
  const next = new Set(chosen.value);
  if (next.has(path)) next.delete(path);
  else next.add(path);
  chosen.value = next;
}

async function enqueue() {
  if (!inspected.value) return;
  const selection = [...chosen.value];
  if (selection.length === 0) {
    message.value = "Select at least one file.";
    return;
  }
  message.value = "";
  const res = await api.POST("/v1/torrents/queue", {
    body: { source: magnet.value.trim(), selection, paused: false, importTarget: { kind: "vault" } },
  });
  if (!res.response.ok) {
    const e = res.error as { error?: { message?: string } } | undefined;
    message.value = e?.error?.message ?? `Enqueue failed (${res.response.status}).`;
    return;
  }
  message.value = "Enqueued (paused). Start it to run.";
  inspected.value = null;
  magnet.value = "";
  await loadQueue();
}

async function action(id: string, kind: "start" | "pause" | "retry" | "cancel") {
  acting.value = id + kind;
  message.value = "";
  // The action path is dynamic, so it bypasses the typed client and uses the
  // same auth'd headers eventStream builds.
  const { url, headers } = eventStream(`/v1/torrents/queue/${encodeURIComponent(id)}/${kind}`);
  const res = await fetch(url, { method: "POST", headers });
  acting.value = null;
  if (!res.ok) {
    message.value = `${kind} failed (${res.status}).`;
  }
  await loadQueue();
}

function openTarget(e: TorrentEntry) {
  targetEntry.value = e;
  const kind = e.importTarget?.kind;
  targetKind.value = kind === "none" || kind === "vault" || kind === "directory" ? kind : "vault";
  targetValue.value = e.importTarget?.target ?? "";
  targetDialog.value = true;
}

async function saveTarget() {
  if (!targetEntry.value) return;
  const body = {
    kind: targetKind.value,
    target: targetKind.value === "none" ? undefined : targetValue.value.trim(),
  };
  const res = await api.PUT("/v1/torrents/queue/{id}/import-target", {
    params: { path: { id: targetEntry.value.id } },
    body,
  });
  if (!res.response.ok) {
    const e = res.error as { error?: { message?: string } } | undefined;
    message.value = e?.error?.message ?? `Import target failed (${res.response.status}).`;
  }
  targetDialog.value = false;
  await loadQueue();
}

function phaseTone(phase: string): "neutral" | "accent" | "success" | "warning" | "danger" {
  switch (phase) {
    case "completed":
    case "seeding":
      return "success";
    case "failed":
      return "danger";
    case "downloading":
    case "metadata":
      return "accent";
    case "paused":
      return "warning";
    default:
      return "neutral";
  }
}

function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KiB`;
  return `${(n / (1024 * 1024)).toFixed(1)} MiB`;
}
</script>

<template>
  <div class="torrent">
    <h2 class="torrent__title">
      Torrent
    </h2>

    <PvPanel title="Inspect">
      <div class="torrent__inspect">
        <label
          class="torrent__label"
          for="torrent-magnet"
        >Magnet URI</label>
        <div class="torrent__inspect-row">
          <input
            id="torrent-magnet"
            v-model="magnet"
            class="torrent__input"
            type="text"
            placeholder="magnet:?xt=urn:btih:…"
            autocomplete="off"
          >
          <PvButton
            :loading="inspecting"
            :disabled="!magnet.trim()"
            @click="inspect"
          >
            Inspect
          </PvButton>
        </div>
      </div>
      <p
        v-if="message"
        class="torrent__message"
        role="status"
      >
        {{ message }}
      </p>
      <div
        v-if="inspected"
        class="torrent__files"
      >
        <p class="torrent__files-head">
          {{ inspected.name }} — {{ formatBytes(inspected.sizeBytes) }}
          <span
            v-if="inspected.isPrivate"
            class="torrent__private"
          >(private)</span>
        </p>
        <ul class="torrent__filelist">
          <li
            v-for="f in inspected.files"
            :key="f.path"
          >
            <label class="torrent__file">
              <input
                type="checkbox"
                :checked="chosen.has(f.path)"
                @change="toggle(f.path)"
              >
              <span class="pv-mono torrent__filepath">{{ f.path }}</span>
              <span class="pv-numeric torrent__filesize">{{ formatBytes(f.bytes) }}</span>
            </label>
          </li>
        </ul>
        <PvButton
          variant="primary"
          :disabled="chosen.size === 0"
          @click="enqueue"
        >
          Enqueue {{ chosen.size }} file{{ chosen.size === 1 ? "" : "s" }}
        </PvButton>
      </div>
    </PvPanel>

    <PvPanel title="Queue">
      <template #actions>
        <span
          v-if="status"
          class="pv-numeric torrent__runner"
        >runner: {{ status.runner }} · {{ status.active }} active · {{ status.completed }} done</span>
      </template>
      <PvState
        v-if="loadError"
        state="error"
        :message="loadError"
        @retry="loadQueue"
      />
      <PvState
        v-else-if="queueLoading"
        state="loading"
      />
      <PvEmpty
        v-else-if="queue.length === 0"
        title="Queue is empty"
        hint="Inspect a magnet and enqueue files to build the queue."
      />
      <ul
        v-else
        class="torrent__queue"
      >
        <li
          v-for="e in queue"
          :key="e.id"
          class="torrent__entry"
        >
          <div class="torrent__entry-head">
            <span class="torrent__entry-name">{{ e.name }}</span>
            <PvBadge :tone="phaseTone(e.phase)">
              {{ e.phase }}
            </PvBadge>
            <PvBadge tone="neutral">
              {{ e.desired }}
            </PvBadge>
            <span
              v-if="e.importTarget && e.importTarget.kind !== 'none'"
              class="torrent__target"
            >→ {{ e.importTarget.kind }}{{ e.importTarget.target ? ":" + e.importTarget.target : "" }}</span>
          </div>
          <p
            v-if="e.error"
            class="torrent__entry-error"
          >
            {{ e.error }}
          </p>
          <div class="torrent__entry-actions">
            <PvButton
              size="sm"
              :loading="acting === e.id + 'start'"
              @click="action(e.id, 'start')"
            >
              Start
            </PvButton>
            <PvButton
              size="sm"
              @click="action(e.id, 'pause')"
            >
              Pause
            </PvButton>
            <PvButton
              size="sm"
              @click="action(e.id, 'retry')"
            >
              Retry
            </PvButton>
            <PvButton
              size="sm"
              variant="danger"
              @click="action(e.id, 'cancel')"
            >
              Cancel
            </PvButton>
            <PvButton
              size="sm"
              variant="ghost"
              @click="openTarget(e)"
            >
              Import target
            </PvButton>
          </div>
        </li>
      </ul>
    </PvPanel>

    <PvDialog
      v-model:open="targetDialog"
      aria-label="Set import target"
    >
      <template #title>
        Import target
      </template>
      <div class="torrent__target-form">
        <label for="target-kind">Kind</label>
        <select
          id="target-kind"
          v-model="targetKind"
        >
          <option value="none">
            none
          </option>
          <option value="vault">
            vault
          </option>
          <option value="directory">
            directory
          </option>
        </select>
        <template v-if="targetKind === 'directory'">
          <label for="target-value">Target ID</label>
          <input
            id="target-value"
            v-model="targetValue"
            type="text"
          >
        </template>
        <template v-else-if="targetKind === 'vault'">
          <label for="target-value">Collection (optional)</label>
          <input
            id="target-value"
            v-model="targetValue"
            type="text"
            placeholder="torrent"
          >
        </template>
      </div>
      <template #actions>
        <PvButton @click="targetDialog = false">
          Cancel
        </PvButton>
        <PvButton
          variant="primary"
          @click="saveTarget"
        >
          Save
        </PvButton>
      </template>
    </PvDialog>
  </div>
</template>

<style scoped>
.torrent {
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-4);
  max-width: 64rem;
}
.torrent__title {
  margin: 0;
  font-family: var(--pv-font-display);
  font-size: 1.5rem;
}
.torrent__inspect {
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-2);
}
.torrent__label {
  font-size: 0.8125rem;
  color: var(--pv-text-muted);
}
.torrent__inspect-row {
  display: flex;
  gap: var(--pv-space-2);
}
.torrent__input {
  flex: 1;
  background: var(--pv-surface-1);
  border: 1px solid var(--pv-border-strong);
  border-radius: var(--pv-radius-sm);
  color: var(--pv-text);
  font-size: 0.875rem;
  padding: var(--pv-space-2) var(--pv-space-3);
}
.torrent__input:focus-visible {
  outline: 2px solid var(--pv-accent);
  outline-offset: 2px;
}
.torrent__message {
  margin: var(--pv-space-3) 0 0;
  font-size: 0.875rem;
  color: var(--pv-warning);
}
.torrent__files {
  margin-top: var(--pv-space-4);
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-3);
}
.torrent__files-head {
  margin: 0;
  font-weight: 600;
  font-size: 0.9375rem;
}
.torrent__private {
  color: var(--pv-text-faint);
  font-weight: 400;
}
.torrent__filelist {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-1);
}
.torrent__file {
  display: flex;
  align-items: center;
  gap: var(--pv-space-2);
  font-size: 0.875rem;
}
.torrent__filepath {
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.torrent__filesize {
  color: var(--pv-text-faint);
  font-size: 0.75rem;
}
.torrent__runner {
  font-size: 0.75rem;
  color: var(--pv-text-faint);
}
.torrent__queue {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-3);
}
.torrent__entry {
  border: 1px solid var(--pv-border-subtle);
  border-radius: var(--pv-radius-md);
  padding: var(--pv-space-3);
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-2);
}
.torrent__entry-head {
  display: flex;
  align-items: center;
  gap: var(--pv-space-2);
  flex-wrap: wrap;
}
.torrent__entry-name {
  font-weight: 600;
  font-size: 0.9375rem;
}
.torrent__target {
  font-size: 0.75rem;
  color: var(--pv-text-faint);
}
.torrent__entry-error {
  margin: 0;
  font-size: 0.8125rem;
  color: var(--pv-danger);
}
.torrent__entry-actions {
  display: flex;
  gap: var(--pv-space-2);
  flex-wrap: wrap;
}
.torrent__target-form {
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-2);
  font-size: 0.875rem;
}
.torrent__target-form select,
.torrent__target-form input {
  background: var(--pv-surface-1);
  border: 1px solid var(--pv-border-strong);
  border-radius: var(--pv-radius-sm);
  color: var(--pv-text);
  padding: var(--pv-space-2);
}
</style>