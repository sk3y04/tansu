<script setup lang="ts">
import { computed, onActivated, onMounted, ref, watch } from "vue";
import { api } from "../api/client";
import PeDock from "../components/PeDock.vue";
import PeEmpty from "../components/PeEmpty.vue";
import PeIcon from "../components/PeIcon.vue";
import PeLogViewer from "../components/PeLogViewer.vue";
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
import { useJobEvents } from "../composables/useJobEvents";
import { jobEventsToLogLines } from "../composables/useLogFormat";

const props = withDefaults(defineProps<{ active?: boolean }>(), { active: true });

interface CollectionEntry {
  name: string;
  url: string;
  site?: string;
  addedAt?: string;
  lastSyncAt?: string;
  lastSyncStatus?: string;
  seenCount?: number;
}

interface VaultCollection {
  name: string;
  revisions?: number;
  captures?: number;
}

const { refreshVaultSummary } = useAppState();
const { copiedKey, copy } = useCopy();

const collections = ref<CollectionEntry[]>([]);
const vaultCollections = ref<VaultCollection[]>([]);
const vaultRevisions = ref<string[]>([]);
const loading = ref(true);
const loadError = ref("");
const actionError = ref("");

const newName = ref("");
const newUrl = ref("");
const adding = ref(false);
const selectedName = ref<string | null>(null);
const deletingName = ref<string | null>(null);

const syncTask = ref<{ name: string; taskId: string } | null>(null);
const syncTaskId = computed<string | null>(() => syncTask.value?.taskId ?? null);
const { events, ended } = useJobEvents(syncTaskId);

const selected = computed<CollectionEntry | null>(() => {
  if (selectedName.value) {
    const match = collections.value.find((c) => c.name === selectedName.value);
    if (match) return match;
  }
  return collections.value[0] ?? null;
});

const showInspectorPortal = computed(() => Boolean(props.active && selected.value));
useViewInspector(showInspectorPortal);

const syncLogLines = computed(() => jobEventsToLogLines(events.value));

const activeSync = computed(() => {
  if (!syncTask.value) return null;
  const evs = events.value;
  const last = evs[evs.length - 1];
  const stageEv = [...evs].reverse().find((e) => e.stage);
  const progEv = [...evs].reverse().find((e) => e.kind === "progress" && e.total);
  const summaryEv = [...evs].reverse().find((e) => e.kind === "summary");
  return {
    name: syncTask.value.name,
    stage: stageEv?.stage ?? last?.stage ?? "",
    done: ended.value,
    state: summaryEv?.state ?? (ended.value ? "completed" : "running"),
    summary: summaryEv?.summary,
    error: summaryEv?.error?.message ?? "",
    progress: progEv ? { written: progEv.written ?? 0, total: progEv.total ?? 0 } : null,
  };
});

watch(ended, (done) => {
  if (done) {
    void load();
    void refreshVaultSummary();
  }
});

async function load(): Promise<void> {
  loading.value = collections.value.length === 0;
  loadError.value = "";
  const [colRes, vaultColRes] = await Promise.all([
    api.GET("/api/v1/collections"),
    api.GET("/api/v1/vault/collections"),
  ]);
  loading.value = false;

  if (!colRes.response.ok || !colRes.data) {
    loadError.value = apiErrorMessage(
      colRes.response.status,
      colRes.error,
      `Could not load collections (${colRes.response.status})`,
    );
    return;
  }
  const body = colRes.data as unknown as { collections?: CollectionEntry[] };
  collections.value = body.collections ?? [];
  if (!selectedName.value && collections.value.length > 0) {
    selectedName.value = collections.value[0].name;
  }

  if (vaultColRes.response.ok && vaultColRes.data) {
    const vcBody = vaultColRes.data as unknown as {
      collections?: VaultCollection[];
      revisions?: string[];
    };
    vaultCollections.value = vcBody.collections ?? [];
    vaultRevisions.value = vcBody.revisions ?? [];
  }
}

onMounted(() => {
  void load();
});

onActivated(() => {
  void load();
});

async function addCollection(): Promise<void> {
  const name = newName.value.trim();
  const url = newUrl.value.trim();
  if (!name || !url || adding.value) return;
  adding.value = true;
  actionError.value = "";
  const { error, response } = await api.POST("/api/v1/collections", { body: { name, url } });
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

async function syncCollection(name: string): Promise<void> {
  actionError.value = "";
  selectedName.value = name;
  const { data, error, response } = await api.POST("/api/v1/collections/{name}/sync", {
    params: { path: { name } },
  });
  if (!response.ok || !data) {
    actionError.value = apiErrorMessage(response.status, error, `Sync failed (${response.status})`);
    return;
  }
  const refDto = data as unknown as { jobId?: string };
  if (refDto.jobId) {
    syncTask.value = { name, taskId: refDto.jobId };
  }
}

async function deleteCollection(name: string): Promise<void> {
  deletingName.value = name;
  actionError.value = "";
  const { error, response } = await api.DELETE("/api/v1/collections/{name}", {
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
  <div class="col-root">
    <!-- Add synced collection strip -->
    <form
      class="col-add-bar"
      @submit.prevent="addCollection"
    >
      <input
        v-model="newName"
        class="pe-input col-name-input"
        type="text"
        autocomplete="off"
        placeholder="Collection name"
        aria-label="Collection name"
      >
      <input
        v-model="newUrl"
        class="pe-input pe-mono col-url-input"
        type="url"
        autocomplete="off"
        placeholder="https://... (incremental feed, playlist, or profile URL)"
        aria-label="Collection source URL"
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
        <span>{{ adding ? "Adding..." : "Add collection" }}</span>
      </button>
      <button
        type="button"
        class="pe-btn-secondary"
        title="Refresh collections"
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
      class="col-alert"
      role="alert"
    >
      <span class="col-alert-msg">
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
      v-if="activeSync"
      class="col-sync-strip"
      role="status"
    >
      <div class="col-sync-info">
        <strong>{{ activeSync.name }}</strong>
        <span :style="{ color: statusColorVar(activeSync.state) }">
          {{ activeSync.done ? statusLabel(activeSync.state) : (activeSync.stage ? statusLabel(activeSync.stage) : "Syncing") }}
        </span>
        <span
          v-if="activeSync.summary"
          class="pe-tabular col-muted"
        >
          {{ activeSync.summary.done ?? 0 }} new, {{ activeSync.summary.failed ?? 0 }} failed, {{ activeSync.summary.skipped ?? 0 }} skipped
        </span>
        <span
          v-else-if="activeSync.progress"
          class="pe-tabular col-muted"
        >
          {{ formatBytes(activeSync.progress.written) }} / {{ formatBytes(activeSync.progress.total) }}
        </span>
        <span
          v-if="activeSync.error"
          style="color: var(--err)"
        >{{ activeSync.error }}</span>
      </div>
    </div>

    <div class="col-scroll">
      <PeState
        v-if="loadError"
        state="error"
        :message="loadError"
        @retry="load"
      />
      <PeState
        v-else-if="loading"
        state="loading"
        message="Loading collections..."
      />
      <PeEmpty
        v-else-if="collections.length === 0"
        icon="collections"
        title="No synced collections"
        hint="Collections track seen item IDs so each sync downloads only new media from a feed, playlist, or profile."
      />
      <table
        v-else
        class="pe-table"
      >
        <thead>
          <tr>
            <th style="width: 170px">
              Name
            </th>
            <th>Source URL</th>
            <th style="width: 96px">
              Site
            </th>
            <th
              class="pe-num-col"
              style="width: 72px"
            >
              Seen
            </th>
            <th
              class="pe-num-col"
              style="width: 150px"
            >
              Last sync
            </th>
            <th style="width: 108px">
              Status
            </th>
            <th
              class="pe-num-col"
              style="width: 140px"
            >
              Actions
            </th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="c in collections"
            :key="c.name"
            :class="['col-row', { 'pe-row-selected': selected?.name === c.name }]"
            tabindex="0"
            @click="selectedName = c.name"
            @keydown.enter.self="selectedName = c.name"
            @keydown.space.prevent.self="selectedName = c.name"
          >
            <td class="col-cell-name">
              {{ c.name }}
            </td>
            <td class="pe-mono col-cell-url pe-truncate">
              {{ c.url }}
            </td>
            <td class="col-muted">
              {{ c.site || "—" }}
            </td>
            <td class="pe-num-col">
              {{ c.seenCount ?? 0 }}
            </td>
            <td class="pe-num-col col-muted">
              {{ formatTimestamp(c.lastSyncAt) }}
            </td>
            <td>
              <span :class="c.lastSyncStatus ? statusTagClass(c.lastSyncStatus) : 'pe-tag'">
                <span
                  class="pe-status-sq"
                  :style="{ background: statusColorVar(c.lastSyncStatus) }"
                />
                <span>{{ c.lastSyncStatus ? statusLabel(c.lastSyncStatus) : "Never synced" }}</span>
              </span>
            </td>
            <td
              class="pe-num-col"
              @click.stop
              @keydown.stop
            >
              <div class="col-actions">
                <button
                  type="button"
                  class="pe-btn-secondary pe-btn-xs"
                  :disabled="activeSync?.name === c.name && !activeSync.done"
                  @click="syncCollection(c.name)"
                >
                  <PeIcon
                    name="refresh"
                    :size="11"
                  />
                  <span>Sync</span>
                </button>
                <button
                  type="button"
                  class="pe-btn-destructive pe-btn-xs"
                  :disabled="deletingName === c.name"
                  @click="deleteCollection(c.name)"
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

      <template v-if="vaultCollections.length > 0">
        <div class="col-section-bar">
          <span>Vault archive collections</span>
          <span class="pe-tabular col-muted">{{ vaultRevisions.length }} total revisions</span>
        </div>
        <table class="pe-table">
          <thead>
            <tr>
              <th>Vault collection</th>
              <th
                class="pe-num-col"
                style="width: 120px"
              >
                Captures
              </th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="vc in vaultCollections"
              :key="vc.name"
            >
              <td class="pe-mono">
                {{ vc.name }}
              </td>
              <td class="pe-num-col col-muted">
                {{ vc.captures ?? vc.revisions ?? "—" }}
              </td>
            </tr>
          </tbody>
        </table>
      </template>
    </div>

    <!-- Resizable Live Sync Output Dock -->
    <PeDock
      v-if="syncTask"
      storage-key="pe.dock.collections"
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
          <span>Sync output: {{ syncTask.name }}</span>
        </button>
      </template>
      <template #actions>
        <button
          type="button"
          class="pe-btn-ghost pe-btn-xs"
          @click="syncTask = null"
        >
          <PeIcon
            name="close"
            :size="11"
          />
          <span>Close</span>
        </button>
      </template>
      <PeLogViewer
        :lines="syncLogLines"
        empty-text="Waiting for sync output..."
        copy-key="col-sync-log"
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
              name="collections"
              :size="14"
            />
            <span>{{ selected.name }}</span>
          </span>
        </div>
        <div class="pe-kv-grid col-insp-kv">
          <span class="pe-kv-k">Site</span>
          <span class="pe-kv-v">{{ selected.site || "—" }}</span>
          <span class="pe-kv-k">Seen items</span>
          <span class="pe-kv-v pe-tabular">{{ selected.seenCount ?? 0 }}</span>
          <span class="pe-kv-k">Added</span>
          <span class="pe-kv-v pe-tabular">{{ formatTimestamp(selected.addedAt) }}</span>
          <span class="pe-kv-k">Last sync</span>
          <span class="pe-kv-v pe-tabular">{{ formatTimestamp(selected.lastSyncAt) }}</span>
          <span class="pe-kv-k">Status</span>
          <span class="pe-kv-v">
            <span
              class="pe-status-inline"
              :style="{ color: statusColorVar(selected.lastSyncStatus) }"
            >
              <span
                class="pe-status-sq"
                :style="{ background: statusColorVar(selected.lastSyncStatus) }"
              />
              <span>{{ selected.lastSyncStatus ? statusLabel(selected.lastSyncStatus) : "Never synced" }}</span>
            </span>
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
                :class="['pe-btn-ghost pe-btn-copy', { 'pe-btn-copy--done': copiedKey === 'col-url' }]"
                @click="copy('col-url', selected.url)"
              >
                <PeIcon
                  :name="copiedKey === 'col-url' ? 'check' : 'copy'"
                  :size="11"
                />
                <span>{{ copiedKey === "col-url" ? "Copied" : "Copy" }}</span>
              </button>
            </div>
            <div class="pe-mono-box">
              {{ selected.url }}
            </div>
          </div>

          <div class="col-insp-actions">
            <button
              type="button"
              class="pe-btn-primary pe-btn-sm"
              :disabled="activeSync?.name === selected.name && !activeSync.done"
              @click="syncCollection(selected.name)"
            >
              <PeIcon
                name="refresh"
                :size="13"
              />
              <span>Sync now</span>
            </button>
            <button
              type="button"
              class="pe-btn-destructive pe-btn-sm"
              @click="deleteCollection(selected.name)"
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
.col-root {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
}

.col-add-bar {
  padding: 14px 20px;
  border-bottom: 1px solid var(--hairline);
  background: var(--bg-surface);
  display: flex;
  gap: 10px;
  align-items: center;
  flex-shrink: 0;
}

.col-name-input {
  width: 210px;
  flex-shrink: 0;
}

.col-url-input {
  flex: 1;
  min-width: 0;
}

.col-alert {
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

.col-alert-msg {
  display: inline-flex;
  align-items: center;
  gap: 7px;
}

.col-sync-strip {
  padding: 8px 16px;
  border-bottom: 1px solid var(--hairline);
  background: var(--bg-elevated);
  font-size: 12px;
}

.col-sync-info {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.col-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
}

.col-row {
  cursor: pointer;
}

.col-cell-name {
  font-weight: 500;
}

.col-cell-url {
  color: var(--text-2);
  max-width: 340px;
}

.col-muted {
  color: var(--text-2);
}

.col-actions {
  display: inline-flex;
  gap: 4px;
  justify-content: flex-end;
}

.col-section-bar {
  padding: 8px 16px;
  margin-top: 16px;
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

.col-insp-kv {
  margin-bottom: 14px;
}

.col-insp-actions {
  display: flex;
  gap: 8px;
}

@media (max-width: 720px) {
  .col-add-bar {
    flex-direction: column;
    align-items: stretch;
  }

  .col-name-input {
    width: 100%;
  }
}
</style>
