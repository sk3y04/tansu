<script setup lang="ts">
import { computed, onActivated, onMounted, ref } from "vue";
import { api } from "../api/client";
import PeEmpty from "../components/PeEmpty.vue";
import PeIcon from "../components/PeIcon.vue";
import PeState from "../components/PeState.vue";
import { useAppState, useViewInspector } from "../composables/useAppState";
import {
  apiErrorMessage,
  formatTimestamp,
  statusColorVar,
  statusLabel,
} from "../composables/useFormat";

const props = withDefaults(defineProps<{ active?: boolean }>(), { active: true });

interface SessionEntry {
  url: string;
  status: string;
  attempts?: number;
  lastError?: string;
}

interface SessionRecord {
  name: string;
  createdAt?: string;
  updatedAt?: string;
  entries: SessionEntry[];
}

const { openJobInJobsView, refreshJobs } = useAppState();

const sessions = ref<SessionRecord[]>([]);
const loading = ref(true);
const loadError = ref("");
const actionError = ref("");
const actingKey = ref<string | null>(null);
const startedJob = ref<{ jobId: string; session: string } | null>(null);

const search = ref("");
const selectedName = ref<string | null>(null);

const filtered = computed(() => {
  const q = search.value.trim().toLowerCase();
  if (!q) return sessions.value;
  return sessions.value.filter(
    (s) =>
      s.name.toLowerCase().includes(q) ||
      s.entries.some((e) => e.url.toLowerCase().includes(q)),
  );
});

const selected = computed<SessionRecord | null>(() => {
  if (selectedName.value) {
    const match = sessions.value.find((s) => s.name === selectedName.value);
    if (match) return match;
  }
  return filtered.value[0] ?? null;
});

const showInspectorPortal = computed(() => Boolean(props.active && selected.value));
useViewInspector(showInspectorPortal);

function sessionCounts(s: SessionRecord) {
  let succeeded = 0;
  let failed = 0;
  let pending = 0;
  let running = 0;
  let skipped = 0;
  for (const e of s.entries ?? []) {
    if (e.status === "succeeded") succeeded++;
    else if (e.status === "failed") failed++;
    else if (e.status === "running") running++;
    else if (e.status === "skipped") skipped++;
    else pending++;
  }
  return { total: (s.entries ?? []).length, succeeded, failed, pending, running, skipped };
}

function sessionStatus(s: SessionRecord): string {
  const c = sessionCounts(s);
  if (c.total === 0) return "empty";
  if (c.running > 0) return "running";
  if (c.failed > 0 && c.pending === 0) return "failed";
  if (c.pending > 0) return "pending";
  return "completed";
}

async function load(): Promise<void> {
  loading.value = sessions.value.length === 0;
  loadError.value = "";
  const { data, error, response } = await api.GET("/api/v1/sessions");
  loading.value = false;
  if (!response.ok || !data) {
    loadError.value = apiErrorMessage(response.status, error, `Could not load sessions (${response.status})`);
    return;
  }
  const body = data as unknown as { sessions?: SessionRecord[] };
  sessions.value = body.sessions ?? [];
  if (!selectedName.value && sessions.value.length > 0) {
    selectedName.value = sessions.value[0].name;
  }
}

onMounted(() => {
  void load();
});

onActivated(() => {
  void load();
});

async function runAction(kind: "resume" | "retry" | "delete", name: string): Promise<void> {
  actingKey.value = `${name}:${kind}`;
  actionError.value = "";
  startedJob.value = null;

  const res =
    kind === "delete"
      ? await api.DELETE("/api/v1/sessions/{name}", { params: { path: { name } } })
      : kind === "resume"
        ? await api.POST("/api/v1/sessions/{name}/resume", { params: { path: { name } } })
        : await api.POST("/api/v1/sessions/{name}/retry-failed", { params: { path: { name } } });

  actingKey.value = null;
  if (!res.response.ok) {
    actionError.value = apiErrorMessage(
      res.response.status,
      res.error,
      `${kind} failed (${res.response.status})`,
    );
    return;
  }

  if (kind === "delete") {
    if (selectedName.value === name) selectedName.value = null;
  } else if ("data" in res && res.data) {
    const refDto = res.data as unknown as { jobId?: string };
    if (refDto.jobId) {
      startedJob.value = { jobId: refDto.jobId, session: name };
      await refreshJobs();
    }
  }
  await load();
}
</script>

<template>
  <div class="ses-root">
    <div class="ses-subbar">
      <div class="pe-search-wrap ses-search">
        <PeIcon
          name="search"
          :size="13"
          class="pe-search-icon"
        />
        <input
          v-model="search"
          class="pe-input pe-input-sm"
          type="text"
          placeholder="Filter sessions..."
          aria-label="Filter sessions"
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
      <button
        type="button"
        class="pe-btn-secondary pe-btn-sm ses-refresh"
        @click="load"
      >
        <PeIcon
          name="refresh"
          :size="13"
        />
        <span>Refresh</span>
      </button>
    </div>

    <div
      v-if="actionError"
      class="ses-strip ses-strip--err"
      role="alert"
    >
      <span class="ses-strip-msg">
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
      v-if="startedJob"
      class="ses-strip"
      role="status"
    >
      <span class="ses-strip-msg">
        <PeIcon
          name="check"
          :size="13"
          style="color: var(--ok)"
        />
        <span>
          Started <strong class="pe-mono">{{ startedJob.jobId }}</strong> for session
          <span class="pe-mono">{{ startedJob.session }}</span>
        </span>
      </span>
      <button
        type="button"
        class="pe-btn-secondary pe-btn-xs"
        @click="openJobInJobsView(startedJob.jobId)"
      >
        <PeIcon
          name="jobs"
          :size="12"
        />
        <span>View live job</span>
      </button>
    </div>

    <div class="ses-scroll">
      <PeState
        v-if="loadError"
        state="error"
        :message="loadError"
        @retry="load"
      />
      <PeState
        v-else-if="loading"
        state="loading"
        message="Loading sessions..."
      />
      <PeEmpty
        v-else-if="sessions.length === 0"
        icon="sessions"
        title="No resumable sessions"
        hint="Sessions are saved automatically whenever you start a download job so interrupted or failed URLs can be resumed."
      />
      <table
        v-else
        class="pe-table"
      >
        <thead>
          <tr>
            <th>Session</th>
            <th
              class="pe-num-col"
              style="width: 78px"
            >
              Entries
            </th>
            <th
              class="pe-num-col"
              style="width: 110px"
            >
              Done / Failed
            </th>
            <th style="width: 96px">
              Status
            </th>
            <th
              class="pe-num-col"
              style="width: 152px"
            >
              Created
            </th>
            <th
              class="pe-num-col"
              style="width: 152px"
            >
              Updated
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
            v-for="s in filtered"
            :key="s.name"
            :class="['ses-row', { 'pe-row-selected': selected?.name === s.name }]"
            tabindex="0"
            @click="selectedName = s.name"
            @keydown.enter.self="selectedName = s.name"
            @keydown.space.prevent.self="selectedName = s.name"
          >
            <td class="pe-mono ses-cell-name pe-truncate">
              {{ s.name }}
            </td>
            <td class="pe-num-col">
              {{ sessionCounts(s).total }}
            </td>
            <td class="pe-num-col">
              <span>{{ sessionCounts(s).succeeded }}</span>
              <span class="ses-muted"> / </span>
              <span :style="{ color: sessionCounts(s).failed > 0 ? 'var(--err)' : 'var(--text-2)' }">
                {{ sessionCounts(s).failed }}
              </span>
            </td>
            <td>
              <span
                class="pe-status-inline"
                :style="{ color: statusColorVar(sessionStatus(s)) }"
              >
                <span
                  class="pe-status-sq"
                  :style="{ background: statusColorVar(sessionStatus(s)) }"
                />
                <span>{{ statusLabel(sessionStatus(s)) }}</span>
              </span>
            </td>
            <td class="pe-num-col ses-muted">
              {{ formatTimestamp(s.createdAt) }}
            </td>
            <td class="pe-num-col ses-muted">
              {{ formatTimestamp(s.updatedAt) }}
            </td>
            <td
              class="pe-num-col"
              @click.stop
              @keydown.stop
            >
              <div class="ses-actions">
                <button
                  v-if="sessionCounts(s).pending > 0 || sessionCounts(s).failed > 0"
                  type="button"
                  class="pe-btn-secondary pe-btn-xs"
                  :disabled="actingKey === `${s.name}:resume`"
                  @click="runAction('resume', s.name)"
                >
                  <PeIcon
                    name="play"
                    :size="11"
                  />
                  <span>Resume</span>
                </button>
                <button
                  v-if="sessionCounts(s).failed > 0"
                  type="button"
                  class="pe-btn-ghost pe-btn-xs"
                  :disabled="actingKey === `${s.name}:retry`"
                  @click="runAction('retry', s.name)"
                >
                  <PeIcon
                    name="retry"
                    :size="11"
                  />
                  <span>Retry failed</span>
                </button>
                <button
                  type="button"
                  class="pe-btn-destructive pe-btn-xs"
                  :disabled="actingKey === `${s.name}:delete`"
                  @click="runAction('delete', s.name)"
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
          <tr v-if="filtered.length === 0">
            <td
              colspan="7"
              class="ses-empty-cell"
            >
              No sessions match "{{ search }}".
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
              name="sessions"
              :size="14"
            />
            <span class="pe-mono">{{ selected.name }}</span>
          </span>
        </div>
        <div class="pe-kv-grid ses-insp-kv">
          <span class="pe-kv-k">Status</span>
          <span class="pe-kv-v">
            <span
              class="pe-status-inline"
              :style="{ color: statusColorVar(sessionStatus(selected)) }"
            >
              <span
                class="pe-status-sq"
                :style="{ background: statusColorVar(sessionStatus(selected)) }"
              />
              <span>{{ statusLabel(sessionStatus(selected)) }}</span>
            </span>
          </span>
          <span class="pe-kv-k">Total URLs</span>
          <span class="pe-kv-v pe-tabular">{{ sessionCounts(selected).total }}</span>
          <span class="pe-kv-k">Succeeded</span>
          <span class="pe-kv-v pe-tabular">{{ sessionCounts(selected).succeeded }}</span>
          <span class="pe-kv-k">Failed</span>
          <span class="pe-kv-v pe-tabular">{{ sessionCounts(selected).failed }}</span>
          <span class="pe-kv-k">Created</span>
          <span class="pe-kv-v pe-tabular">{{ formatTimestamp(selected.createdAt) }}</span>
          <span class="pe-kv-k">Updated</span>
          <span class="pe-kv-v pe-tabular">{{ formatTimestamp(selected.updatedAt) }}</span>
        </div>

        <div class="pe-insp-section-title">
          <span>Session URLs</span>
          <span class="pe-tabular ses-muted">{{ selected.entries.length }}</span>
        </div>
        <div class="ses-entry-list">
          <div
            v-for="e in selected.entries"
            :key="e.url"
            class="ses-entry-item"
          >
            <div class="pe-mono ses-entry-url">
              {{ e.url }}
            </div>
            <div class="ses-entry-meta">
              <span :style="{ color: statusColorVar(e.status) }">{{ statusLabel(e.status) }}</span>
              <span
                v-if="e.attempts"
                class="pe-tabular ses-muted"
              >attempts: {{ e.attempts }}</span>
            </div>
            <div
              v-if="e.lastError"
              class="pe-mono ses-entry-err"
            >
              {{ e.lastError }}
            </div>
          </div>
        </div>
      </div>
    </Teleport>
  </div>
</template>

<style scoped>
.ses-root {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
}

.ses-subbar {
  padding: 8px 16px;
  border-bottom: 1px solid var(--hairline);
  background: var(--bg-canvas);
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}

.ses-search {
  width: 220px;
}

.ses-refresh {
  margin-left: auto;
}

.ses-strip {
  padding: 6px 16px;
  border-bottom: 1px solid var(--hairline);
  border-left: 2px solid var(--ok);
  background: var(--bg-elevated);
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-size: 12px;
  flex-shrink: 0;
}

.ses-strip-msg {
  display: inline-flex;
  align-items: center;
  gap: 7px;
}

.ses-strip--err {
  border-left-color: var(--err);
  color: var(--err);
}

.ses-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
}

.ses-row {
  cursor: pointer;
}

.ses-cell-name {
  max-width: 260px;
}

.ses-muted {
  color: var(--text-2);
}

.ses-actions {
  display: inline-flex;
  gap: 4px;
  justify-content: flex-end;
}

.ses-empty-cell {
  padding: 18px 12px;
  color: var(--text-3);
}

.ses-insp-kv {
  margin-bottom: 14px;
}

.ses-entry-list {
  display: flex;
  flex-direction: column;
  border-top: 1px solid var(--hairline);
}

.ses-entry-item {
  padding: 8px 0;
  border-bottom: 1px solid var(--hairline);
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.ses-entry-url {
  word-break: break-all;
  color: var(--text-1);
}

.ses-entry-meta {
  display: flex;
  justify-content: space-between;
  font-size: 12px;
}

.ses-entry-err {
  color: var(--err);
  word-break: break-word;
}
</style>
