<script setup lang="ts">
import { computed, onActivated, onMounted, ref } from "vue";
import { api } from "../api/client";
import PeDialog from "../components/PeDialog.vue";
import PeEmpty from "../components/PeEmpty.vue";
import PeIcon from "../components/PeIcon.vue";
import PeSelect from "../components/PeSelect.vue";
import PeState from "../components/PeState.vue";
import { useAppState, useViewInspector } from "../composables/useAppState";
import { useCopy } from "../composables/useCopy";
import {
  apiErrorMessage,
  formatTimestamp,
  statusColorVar,
  statusLabel,
} from "../composables/useFormat";

const props = withDefaults(defineProps<{ active?: boolean }>(), { active: true });

interface HistoryRun {
  id: string;
  url: string;
  at?: string;
  site?: string;
  itemCount?: number;
  outputDir?: string;
  status?: string;
}

const { openCaptureWithUrl } = useAppState();
const { copiedKey, copy } = useCopy();

const runs = ref<HistoryRun[]>([]);
const loading = ref(true);
const loadError = ref("");
const actionError = ref("");
const actingId = ref<string | null>(null);
const clearDialogOpen = ref(false);
const clearing = ref(false);

const search = ref("");
const statusFilter = ref<"all" | "completed" | "partial" | "failed">("all");
const statusFilterOptions: { value: "all" | "completed" | "partial" | "failed"; label: string }[] = [
  { value: "all", label: "All statuses" },
  { value: "completed", label: "Completed" },
  { value: "partial", label: "Partial" },
  { value: "failed", label: "Failed" },
];
const selectedId = ref<string | null>(null);

const filtered = computed(() => {
  const q = search.value.trim().toLowerCase();
  return runs.value.filter((r) => {
    if (statusFilter.value !== "all" && (r.status ?? "").toLowerCase() !== statusFilter.value) {
      return false;
    }
    if (q) {
      const hay = `${r.id} ${r.url} ${r.site ?? ""} ${r.outputDir ?? ""}`.toLowerCase();
      if (!hay.includes(q)) return false;
    }
    return true;
  });
});

const selected = computed<HistoryRun | null>(() => {
  if (selectedId.value) {
    const match = runs.value.find((r) => r.id === selectedId.value);
    if (match) return match;
  }
  return filtered.value[0] ?? null;
});

const showInspectorPortal = computed(() => Boolean(props.active && selected.value));
useViewInspector(showInspectorPortal);

async function load(): Promise<void> {
  loading.value = runs.value.length === 0;
  loadError.value = "";
  const { data, error, response } = await api.GET("/api/v1/history");
  loading.value = false;
  if (!response.ok || !data) {
    loadError.value = apiErrorMessage(response.status, error, `Could not load history (${response.status})`);
    return;
  }
  const body = data as unknown as { runs?: HistoryRun[] };
  runs.value = body.runs ?? [];
  if (!selectedId.value && runs.value.length > 0) {
    selectedId.value = runs.value[0].id;
  }
}

onMounted(() => {
  void load();
});

onActivated(() => {
  void load();
});

async function removeRun(id: string): Promise<void> {
  actingId.value = id;
  actionError.value = "";
  const { error, response } = await api.DELETE("/api/v1/history/{id}", {
    params: { path: { id } },
  });
  actingId.value = null;
  if (!response.ok) {
    actionError.value = apiErrorMessage(response.status, error, `Delete failed (${response.status})`);
    return;
  }
  if (selectedId.value === id) selectedId.value = null;
  await load();
}

async function clearAll(): Promise<void> {
  clearing.value = true;
  actionError.value = "";
  const { error, response } = await api.DELETE("/api/v1/history");
  clearing.value = false;
  clearDialogOpen.value = false;
  if (!response.ok) {
    actionError.value = apiErrorMessage(response.status, error, `Clear failed (${response.status})`);
    return;
  }
  selectedId.value = null;
  await load();
}
</script>

<template>
  <div class="hist-root">
    <div class="hist-subbar">
      <div class="pe-search-wrap hist-search">
        <PeIcon
          name="search"
          :size="13"
          class="pe-search-icon"
        />
        <input
          v-model="search"
          class="pe-input pe-input-sm"
          type="text"
          placeholder="Filter history..."
          aria-label="Filter history"
        >
        <button
          v-if="search"
          type="button"
          class="pe-search-clear"
          aria-label="Clear filter"
          @click="search = ''"
        >
          <PeIcon
            name="close"
            :size="12"
          />
        </button>
      </div>
      <div class="hist-filter">
        <PeSelect
          v-model="statusFilter"
          :options="statusFilterOptions"
          size="sm"
          aria-label="Filter by status"
        />
      </div>
      <div class="hist-bar-right">
        <button
          type="button"
          class="pe-btn-secondary pe-btn-sm"
          @click="load"
        >
          <PeIcon
            name="refresh"
            :size="13"
          />
          <span>Refresh</span>
        </button>
        <button
          type="button"
          class="pe-btn-destructive pe-btn-sm"
          :disabled="runs.length === 0"
          @click="clearDialogOpen = true"
        >
          <PeIcon
            name="trash"
            :size="13"
          />
          <span>Clear all</span>
        </button>
      </div>
    </div>

    <div
      v-if="actionError"
      class="hist-alert"
      role="alert"
    >
      <span class="hist-alert-msg">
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

    <div class="hist-scroll">
      <PeState
        v-if="loadError"
        state="error"
        :message="loadError"
        @retry="load"
      />
      <PeState
        v-else-if="loading"
        state="loading"
        message="Loading history..."
      />
      <PeEmpty
        v-else-if="runs.length === 0"
        icon="history"
        title="No history recorded"
        hint="Completed runs recorded in the tansu history log appear here."
      />
      <table
        v-else
        class="pe-table"
      >
        <thead>
          <tr>
            <th style="width: 140px">
              Run ID
            </th>
            <th>Source URL</th>
            <th style="width: 110px">
              Site
            </th>
            <th
              class="pe-num-col"
              style="width: 68px"
            >
              Items
            </th>
            <th style="width: 150px">
              Output dir
            </th>
            <th style="width: 96px">
              Status
            </th>
            <th
              class="pe-num-col"
              style="width: 154px"
            >
              Timestamp
            </th>
            <th
              class="pe-num-col"
              style="width: 84px"
            >
              Action
            </th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="r in filtered"
            :key="r.id"
            :class="['hist-row', { 'pe-row-selected': selected?.id === r.id }]"
            tabindex="0"
            @click="selectedId = r.id"
            @keydown.enter.self="selectedId = r.id"
            @keydown.space.prevent.self="selectedId = r.id"
          >
            <td class="pe-mono hist-muted pe-truncate">
              {{ r.id }}
            </td>
            <td class="hist-cell-url pe-truncate">
              {{ r.url || "—" }}
            </td>
            <td class="hist-muted">
              {{ r.site || "—" }}
            </td>
            <td class="pe-num-col">
              {{ r.itemCount ?? 0 }}
            </td>
            <td class="pe-mono hist-muted pe-truncate">
              {{ r.outputDir || "—" }}
            </td>
            <td>
              <span
                class="pe-status-inline"
                :style="{ color: statusColorVar(r.status) }"
              >
                <span
                  class="pe-status-sq"
                  :style="{ background: statusColorVar(r.status) }"
                />
                <span>{{ statusLabel(r.status) }}</span>
              </span>
            </td>
            <td class="pe-num-col hist-muted">
              {{ formatTimestamp(r.at) }}
            </td>
            <td
              class="pe-num-col"
              @click.stop
              @keydown.stop
            >
              <button
                type="button"
                class="pe-btn-ghost pe-btn-xs"
                :disabled="actingId === r.id"
                @click="removeRun(r.id)"
              >
                <PeIcon
                  name="trash"
                  :size="11"
                />
                <span>Delete</span>
              </button>
            </td>
          </tr>
          <tr v-if="filtered.length === 0">
            <td
              colspan="8"
              class="hist-empty-cell"
            >
              No history entries match the active filter.
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <Teleport
      v-if="showInspectorPortal && selected"
      to="#pe-inspector-content"
    >
      <div class="pe-insp-body">
        <div class="pe-insp-header">
          <span class="pe-insp-header-title">
            <PeIcon
              name="history"
              :size="14"
            />
            <span>History run</span>
          </span>
        </div>
        <div class="pe-kv-grid hist-insp-kv">
          <span class="pe-kv-k">Run ID</span>
          <span class="pe-kv-v pe-mono">{{ selected.id }}</span>
          <span class="pe-kv-k">Site</span>
          <span class="pe-kv-v">{{ selected.site || "—" }}</span>
          <span class="pe-kv-k">Status</span>
          <span class="pe-kv-v">
            <span
              class="pe-status-inline"
              :style="{ color: statusColorVar(selected.status) }"
            >
              <span
                class="pe-status-sq"
                :style="{ background: statusColorVar(selected.status) }"
              />
              <span>{{ statusLabel(selected.status) }}</span>
            </span>
          </span>
          <span class="pe-kv-k">Items</span>
          <span class="pe-kv-v pe-tabular">{{ selected.itemCount ?? 0 }}</span>
          <span class="pe-kv-k">Recorded</span>
          <span class="pe-kv-v pe-tabular">{{ formatTimestamp(selected.at) }}</span>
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
                :class="['pe-btn-ghost pe-btn-copy', { 'pe-btn-copy--done': copiedKey === 'hist-url' }]"
                @click="copy('hist-url', selected.url)"
              >
                <PeIcon
                  :name="copiedKey === 'hist-url' ? 'check' : 'copy'"
                  :size="11"
                />
                <span>{{ copiedKey === "hist-url" ? "Copied" : "Copy" }}</span>
              </button>
            </div>
            <div class="pe-mono-box">
              {{ selected.url || "—" }}
            </div>
          </div>

          <div v-if="selected.outputDir">
            <div class="pe-label">
              Relative output directory
            </div>
            <div class="pe-mono-box">
              {{ selected.outputDir }}
            </div>
          </div>

          <div class="hist-insp-actions">
            <button
              v-if="selected.url"
              type="button"
              class="pe-btn-secondary pe-btn-sm"
              @click="openCaptureWithUrl(selected.url)"
            >
              <PeIcon
                name="capture"
                :size="13"
              />
              <span>Re-capture URL</span>
            </button>
            <button
              type="button"
              class="pe-btn-destructive pe-btn-sm"
              @click="removeRun(selected.id)"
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

    <PeDialog
      :open="clearDialogOpen"
      @update:open="clearDialogOpen = $event"
    >
      <template #title>
        Clear history
      </template>
      <template #description>
        Remove all recorded runs from the history log.
      </template>
      <p style="margin: 0">
        Remove all {{ runs.length }} entries from the persistent history log? Captured files on disk are not deleted.
      </p>
      <template #actions>
        <button
          type="button"
          class="pe-btn-secondary pe-btn-sm"
          @click="clearDialogOpen = false"
        >
          Cancel
        </button>
        <button
          type="button"
          class="pe-btn-destructive pe-btn-sm"
          :disabled="clearing"
          @click="clearAll"
        >
          <PeIcon
            name="trash"
            :size="13"
          />
          <span>{{ clearing ? "Clearing..." : "Clear all" }}</span>
        </button>
      </template>
    </PeDialog>
  </div>
</template>

<style scoped>
.hist-root {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
}

.hist-subbar {
  padding: 8px 16px;
  border-bottom: 1px solid var(--hairline);
  background: var(--bg-canvas);
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  flex-shrink: 0;
}

.hist-search {
  width: 220px;
}

.hist-filter {
  width: 132px;
}

.hist-bar-right {
  margin-left: auto;
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

.hist-alert {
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

.hist-alert-msg {
  display: inline-flex;
  align-items: center;
  gap: 7px;
}

.hist-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
}

.hist-row {
  cursor: pointer;
}

.hist-cell-url {
  max-width: 320px;
}

.hist-muted {
  color: var(--text-2);
}

.hist-empty-cell {
  padding: 18px 12px;
  color: var(--text-3);
}

.hist-insp-kv {
  margin-bottom: 14px;
}

.hist-insp-actions {
  display: flex;
  gap: 8px;
}
</style>
