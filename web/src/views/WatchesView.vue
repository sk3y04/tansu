<script setup lang="ts">
import { computed, onActivated, onMounted, ref, watch } from "vue";
import { api } from "../api/client";
import PeDock from "../components/PeDock.vue";
import PeEmpty from "../components/PeEmpty.vue";
import PeIcon from "../components/PeIcon.vue";
import PeLogViewer from "../components/PeLogViewer.vue";
import PeState from "../components/PeState.vue";
import { useViewInspector } from "../composables/useAppState";
import { useCopy } from "../composables/useCopy";
import {
  apiErrorMessage,
  formatBytes,
  formatDurationMs,
  formatTimestamp,
  statusColorVar,
  statusLabel,
  statusTagClass,
} from "../composables/useFormat";
import { useJobEvents } from "../composables/useJobEvents";
import { jobEventsToLogLines } from "../composables/useLogFormat";

const props = withDefaults(defineProps<{ active?: boolean }>(), { active: true });

interface WatchEntry {
  name: string;
  url: string;
  addedAt?: string;
  lastRunAt?: string;
  lastRunStatus?: string;
  lastRunDurationMs?: number;
}

const { copiedKey, copy } = useCopy();

const watches = ref<WatchEntry[]>([]);
const loading = ref(true);
const loadError = ref("");
const actionError = ref("");

const newName = ref("");
const newUrl = ref("");
const adding = ref(false);
const selectedName = ref<string | null>(null);
const deletingName = ref<string | null>(null);

const runTask = ref<{ name: string; taskId: string } | null>(null);
const runTaskId = computed<string | null>(() => runTask.value?.taskId ?? null);
const { events, ended } = useJobEvents(runTaskId);

const selected = computed<WatchEntry | null>(() => {
  if (selectedName.value) {
    const found = watches.value.find((w) => w.name === selectedName.value);
    if (found) return found;
  }
  return watches.value[0] ?? null;
});

const showInspectorPortal = computed(() => Boolean(props.active && selected.value));
useViewInspector(showInspectorPortal);

const runLogLines = computed(() => jobEventsToLogLines(events.value));

const activeRun = computed(() => {
  if (!runTask.value) return null;
  const evs = events.value;
  const last = evs[evs.length - 1];
  const stageEv = [...evs].reverse().find((e) => e.stage);
  const progEv = [...evs].reverse().find((e) => e.kind === "progress" && e.total);
  const summaryEv = [...evs].reverse().find((e) => e.kind === "summary");
  return {
    name: runTask.value.name,
    taskId: runTask.value.taskId,
    stage: stageEv?.stage ?? last?.stage ?? "",
    done: ended.value,
    state: summaryEv?.state ?? (ended.value ? "completed" : "running"),
    error: summaryEv?.error?.message ?? "",
    progress: progEv ? { written: progEv.written ?? 0, total: progEv.total ?? 0 } : null,
  };
});

watch(ended, (isDone) => {
  if (isDone) void load();
});

async function load(): Promise<void> {
  loading.value = watches.value.length === 0;
  loadError.value = "";
  const { data, error, response } = await api.GET("/api/v1/watches");
  loading.value = false;
  if (!response.ok || !data) {
    loadError.value = apiErrorMessage(response.status, error, `Could not load watches (${response.status})`);
    return;
  }
  const body = data as unknown as { watches?: WatchEntry[] };
  watches.value = body.watches ?? [];
  if (!selectedName.value && watches.value.length > 0) {
    selectedName.value = watches.value[0].name;
  }
}

onMounted(() => {
  void load();
});

onActivated(() => {
  void load();
});

async function addWatch(): Promise<void> {
  const name = newName.value.trim();
  const url = newUrl.value.trim();
  if (!name || !url || adding.value) return;
  adding.value = true;
  actionError.value = "";
  const { error, response } = await api.POST("/api/v1/watches", { body: { name, url } });
  adding.value = false;
  if (!response.ok) {
    actionError.value = apiErrorMessage(response.status, error, `Add failed (${response.status})`);
    return;
  }
  newName.value = "";
  newUrl.value = "";
  selectedName.value = name;
  await load();
}

async function runWatch(name: string): Promise<void> {
  actionError.value = "";
  selectedName.value = name;
  const { data, error, response } = await api.POST("/api/v1/watches/{name}/run", {
    params: { path: { name } },
  });
  if (!response.ok || !data) {
    actionError.value = apiErrorMessage(response.status, error, `Run failed (${response.status})`);
    return;
  }
  const refDto = data as unknown as { jobId?: string };
  if (refDto.jobId) {
    runTask.value = { name, taskId: refDto.jobId };
  }
}

async function deleteWatch(name: string): Promise<void> {
  deletingName.value = name;
  actionError.value = "";
  const { error, response } = await api.DELETE("/api/v1/watches/{name}", {
    params: { path: { name } },
  });
  deletingName.value = null;
  if (!response.ok) {
    actionError.value = apiErrorMessage(response.status, error, `Delete failed (${response.status})`);
    return;
  }
  if (selectedName.value === name) selectedName.value = null;
  await load();
}
</script>

<template>
  <div class="w-root">
    <!-- Add watch strip -->
    <form
      class="w-add-bar"
      @submit.prevent="addWatch"
    >
      <input
        v-model="newName"
        class="pe-input w-name-input"
        type="text"
        autocomplete="off"
        placeholder="Watch name"
        aria-label="Watch name"
      >
      <input
        v-model="newUrl"
        class="pe-input pe-mono w-url-input"
        type="url"
        autocomplete="off"
        placeholder="https://... (channel, artist, or source URL)"
        aria-label="Watch URL"
      >
      <button
        type="submit"
        class="pe-btn-primary"
        :disabled="!newName.trim() || !newUrl.trim() || adding"
      >
        <PeIcon
          name="plus"
          :size="14"
        />
        <span>{{ adding ? "Adding..." : "Add watch" }}</span>
      </button>
      <button
        type="button"
        class="pe-btn-secondary"
        title="Refresh watches"
        @click="load"
      >
        <PeIcon
          name="refresh"
          :size="14"
        />
      </button>
    </form>

    <div
      v-if="actionError"
      class="w-alert"
      role="alert"
    >
      <span class="w-alert-msg">
        <PeIcon
          name="alert"
          :size="13"
        />
        <span>{{ actionError }}</span>
      </span>
      <button
        type="button"
        class="pe-btn-ghost pe-btn-xs"
        @click="actionError = ''"
      >
        <PeIcon
          name="close"
          :size="12"
        />
        <span>Dismiss</span>
      </button>
    </div>

    <div
      v-if="activeRun"
      class="w-run-strip"
      role="status"
    >
      <div class="w-run-info">
        <strong>{{ activeRun.name }}</strong>
        <span :style="{ color: statusColorVar(activeRun.state) }">
          {{ activeRun.done ? statusLabel(activeRun.state) : (activeRun.stage ? statusLabel(activeRun.stage) : "Running") }}
        </span>
        <span
          v-if="activeRun.progress"
          class="pe-tabular w-muted"
        >
          {{ formatBytes(activeRun.progress.written) }} / {{ formatBytes(activeRun.progress.total) }}
        </span>
        <span
          v-if="activeRun.error"
          style="color: var(--err)"
        >{{ activeRun.error }}</span>
      </div>
      <div
        v-if="activeRun.progress && activeRun.progress.total > 0"
        class="pe-progress-track w-run-bar"
      >
        <div
          class="pe-progress-fill"
          :style="{ width: `${Math.min(100, Math.round((activeRun.progress.written / activeRun.progress.total) * 100))}%` }"
        />
      </div>
    </div>

    <div class="w-table-pane">
      <PeState
        v-if="loadError"
        state="error"
        :message="loadError"
        @retry="load"
      />
      <PeState
        v-else-if="loading"
        state="loading"
        message="Loading watches..."
      />
      <PeEmpty
        v-else-if="watches.length === 0"
        icon="watches"
        title="No watches configured"
        hint="Watches save a named source URL so you can re-run it on demand with one click."
      />
      <table
        v-else
        class="pe-table"
      >
        <thead>
          <tr>
            <th style="width: 180px">
              Name
            </th>
            <th>Source URL</th>
            <th
              class="pe-num-col"
              style="width: 150px"
            >
              Last run
            </th>
            <th
              class="pe-num-col"
              style="width: 88px"
            >
              Duration
            </th>
            <th style="width: 100px">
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
            v-for="w in watches"
            :key="w.name"
            :class="['w-row', { 'pe-row-selected': selected?.name === w.name }]"
            tabindex="0"
            @click="selectedName = w.name"
            @keydown.enter.self="selectedName = w.name"
            @keydown.space.prevent.self="selectedName = w.name"
          >
            <td class="w-cell-name">
              {{ w.name }}
            </td>
            <td class="pe-mono w-cell-url pe-truncate">
              {{ w.url }}
            </td>
            <td class="pe-num-col w-muted">
              {{ formatTimestamp(w.lastRunAt) }}
            </td>
            <td class="pe-num-col w-muted">
              {{ w.lastRunAt ? formatDurationMs(w.lastRunDurationMs) : "—" }}
            </td>
            <td>
              <span
                class="pe-status-inline"
                :style="{ color: statusColorVar(w.lastRunStatus) }"
              >
                <span
                  class="pe-status-sq"
                  :style="{ background: statusColorVar(w.lastRunStatus) }"
                />
                <span>{{ w.lastRunStatus ? statusLabel(w.lastRunStatus) : "Never run" }}</span>
              </span>
            </td>
            <td
              class="pe-num-col"
              @click.stop
              @keydown.stop
            >
              <div class="w-actions">
                <button
                  type="button"
                  class="pe-btn-secondary pe-btn-xs"
                  :disabled="activeRun?.name === w.name && !activeRun.done"
                  @click="runWatch(w.name)"
                >
                  <PeIcon
                    name="play"
                    :size="11"
                  />
                  <span>Run now</span>
                </button>
                <button
                  type="button"
                  class="pe-btn-destructive pe-btn-xs"
                  :disabled="deletingName === w.name"
                  @click="deleteWatch(w.name)"
                >
                  <PeIcon
                    name="trash"
                    :size="11"
                  />
                  <span>Delete</span>
                </button>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- Resizable Live Watch Output Dock -->
    <PeDock
      v-if="runTask"
      storage-key="pe.dock.watches"
      :default-height="220"
    >
      <template #tabs>
        <button
          type="button"
          class="pe-tab pe-tab-active"
        >
          <PeIcon
            name="terminal"
            :size="13"
          />
          <span>Run output: {{ runTask.name }}</span>
        </button>
      </template>
      <template #actions>
        <button
          type="button"
          class="pe-btn-ghost pe-btn-xs"
          @click="runTask = null"
        >
          <PeIcon
            name="close"
            :size="11"
          />
          <span>Close</span>
        </button>
      </template>
      <PeLogViewer
        :lines="runLogLines"
        empty-text="Waiting for watch output..."
        copy-key="watch-run-log"
      />
    </PeDock>

    <Teleport
      v-if="showInspectorPortal && selected"
      to="#pe-inspector-content"
    >
      <div class="pe-insp-body">
        <div class="pe-insp-header">
          <span class="pe-insp-header-title">
            <PeIcon
              name="watches"
              :size="14"
            />
            <span>{{ selected.name }}</span>
          </span>
        </div>
        <div class="pe-kv-grid w-insp-kv">
          <span class="pe-kv-k">Status</span>
          <span class="pe-kv-v">
            <span :class="selected.lastRunStatus ? statusTagClass(selected.lastRunStatus) : 'pe-tag'">
              <span
                class="pe-status-sq"
                :style="{ background: statusColorVar(selected.lastRunStatus) }"
              />
              <span>{{ selected.lastRunStatus ? statusLabel(selected.lastRunStatus) : "Never run" }}</span>
            </span>
          </span>
          <span class="pe-kv-k">Added</span>
          <span class="pe-kv-v pe-tabular">{{ formatTimestamp(selected.addedAt) }}</span>
          <span class="pe-kv-k">Last run</span>
          <span class="pe-kv-v pe-tabular">{{ formatTimestamp(selected.lastRunAt) }}</span>
          <span class="pe-kv-k">Duration</span>
          <span class="pe-kv-v pe-tabular">
            {{ selected.lastRunAt ? formatDurationMs(selected.lastRunDurationMs) : "—" }}
          </span>
        </div>

        <div class="pe-form-stack">
          <div>
            <div class="pe-label-row">
              <span
                class="pe-label"
                style="margin: 0"
              >Source URL</span>
              <button
                type="button"
                :class="['pe-btn-ghost pe-btn-copy', { 'pe-btn-copy--done': copiedKey === 'w-url' }]"
                @click="copy('w-url', selected.url)"
              >
                <PeIcon
                  :name="copiedKey === 'w-url' ? 'check' : 'copy'"
                  :size="11"
                />
                <span>{{ copiedKey === "w-url" ? "Copied" : "Copy" }}</span>
              </button>
            </div>
            <div class="pe-mono-box">
              {{ selected.url }}
            </div>
          </div>

          <div class="w-insp-actions">
            <button
              type="button"
              class="pe-btn-primary pe-btn-sm"
              :disabled="activeRun?.name === selected.name && !activeRun.done"
              @click="runWatch(selected.name)"
            >
              <PeIcon
                name="play"
                :size="13"
              />
              <span>Run now</span>
            </button>
            <button
              type="button"
              class="pe-btn-destructive pe-btn-sm"
              @click="deleteWatch(selected.name)"
            >
              <PeIcon
                name="trash"
                :size="13"
              />
              <span>Delete</span>
            </button>
          </div>
        </div>
      </div>
    </Teleport>
  </div>
</template>

<style scoped>
.w-root {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
}

.w-add-bar {
  padding: 14px 20px;
  border-bottom: 1px solid var(--hairline);
  background: var(--bg-surface);
  display: flex;
  gap: 10px;
  align-items: center;
  flex-shrink: 0;
}

.w-name-input {
  width: 210px;
  flex-shrink: 0;
}

.w-url-input {
  flex: 1;
  min-width: 0;
}

.w-alert {
  padding: 6px 16px;
  border-bottom: 1px solid var(--hairline);
  border-left: 2px solid var(--err);
  background: var(--bg-elevated);
  color: var(--err);
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-size: 12px;
}

.w-alert-msg {
  display: inline-flex;
  align-items: center;
  gap: 7px;
}

.w-run-strip {
  padding: 8px 16px;
  border-bottom: 1px solid var(--hairline);
  background: var(--bg-elevated);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  font-size: 12px;
}

.w-run-info {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.w-run-bar {
  max-width: 220px;
}

.w-table-pane {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
}

.w-row {
  cursor: pointer;
}

.w-cell-name {
  font-weight: 500;
}

.w-cell-url {
  color: var(--text-2);
  max-width: 360px;
}

.w-muted {
  color: var(--text-2);
}

.w-actions {
  display: inline-flex;
  gap: 4px;
  justify-content: flex-end;
}

.w-insp-kv {
  margin-bottom: 14px;
}

.w-insp-actions {
  display: flex;
  gap: 8px;
}

@media (max-width: 720px) {
  .w-add-bar {
    flex-direction: column;
    align-items: stretch;
  }

  .w-name-input {
    width: 100%;
  }
}
</style>
