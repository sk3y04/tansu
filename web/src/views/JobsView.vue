<script setup lang="ts">
import { computed, onActivated, onMounted, ref, watch } from "vue";
import { api } from "../api/client";
import PeDialog from "../components/PeDialog.vue";
import PeDock from "../components/PeDock.vue";
import PeEmpty from "../components/PeEmpty.vue";
import PeIcon from "../components/PeIcon.vue";
import PeLogViewer from "../components/PeLogViewer.vue";
import PeState from "../components/PeState.vue";
import { useAppState, useViewInspector, type JobRecord } from "../composables/useAppState";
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

const STAGES = ["resolve", "collect", "process", "package", "complete"] as const;

const { jobs, selectedJobId, refreshJobs, setView } = useAppState();
const { copiedKey, copy } = useCopy();

const search = ref("");
const statusFilter = ref<"all" | "active" | "failed" | "completed">("all");
const detailTab = ref<"output" | "artifacts" | "manifest">("output");
const initialLoading = ref(jobs.value.length === 0);
const loadError = ref("");
const actionError = ref("");
const actingJobId = ref<string | null>(null);

// Cookie consent modal state
const cookieJob = ref<JobRecord | null>(null);
const cookieFile = ref("");
const confirmingCookie = ref(false);

async function load(): Promise<void> {
  loadError.value = "";
  try {
    await refreshJobs();
  } catch {
    loadError.value = "Could not load jobs.";
  } finally {
    initialLoading.value = false;
  }
}

onMounted(() => {
  void load();
});

onActivated(() => {
  void load();
});

const statusCounts = computed(() => {
  let active = 0;
  let failed = 0;
  let completed = 0;
  for (const j of jobs.value) {
    if (j.status === "running" || j.status === "queued") active++;
    else if (j.status === "failed" || j.status === "cancelled") failed++;
    else if (j.status === "completed") completed++;
  }
  return { all: jobs.value.length, active, failed, completed };
});

const filteredJobs = computed(() => {
  const q = search.value.trim().toLowerCase();
  return jobs.value.filter((j) => {
    if (statusFilter.value === "active" && j.status !== "running" && j.status !== "queued") {
      return false;
    }
    if (statusFilter.value === "failed" && j.status !== "failed" && j.status !== "cancelled") {
      return false;
    }
    if (statusFilter.value === "completed" && j.status !== "completed") {
      return false;
    }
    if (!q) return true;
    return (
      j.jobId.toLowerCase().includes(q) ||
      (j.session ?? "").toLowerCase().includes(q) ||
      j.status.toLowerCase().includes(q) ||
      j.urls.some((u) => u.toLowerCase().includes(q))
    );
  });
});

const selected = computed<JobRecord | null>(() => {
  if (selectedJobId.value) {
    const match = filteredJobs.value.find((j) => j.jobId === selectedJobId.value);
    if (match) return match;
  }
  return filteredJobs.value[0] ?? null;
});

const showInspectorPortal = computed(() => Boolean(props.active && selected.value));
useViewInspector(showInspectorPortal);

const selectedId = computed<string | null>(() =>
  props.active ? (selected.value?.jobId ?? null) : null,
);
const { events, connected, ended } = useJobEvents(selectedId);

const logLines = computed(() =>
  jobEventsToLogLines(events.value, selected.value?.warnings, selected.value?.error),
);

watch(
  () => events.value.length,
  () => {
    const last = events.value[events.value.length - 1];
    if (!last) return;
    if (last.kind === "summary" || last.kind === "cookie_consent" || last.kind === "stage_changed") {
      void refreshJobs();
    }
  },
);

const liveByteProgress = computed(() => {
  let written = 0;
  let total = 0;
  for (const ev of events.value) {
    if (typeof ev.written === "number" && ev.written > written) written = ev.written;
    if (typeof ev.total === "number" && ev.total > total) total = ev.total;
  }
  return { written, total };
});

function bytesForJob(j: JobRecord): number {
  const base = j.bytesWritten ?? 0;
  if (selected.value?.jobId === j.jobId && liveByteProgress.value.written > base) {
    return liveByteProgress.value.written;
  }
  return base;
}

function progressPercent(j: JobRecord): number {
  if (j.status === "completed") return 100;
  const total = j.counts?.total ?? j.urls.length;
  const done = (j.counts?.done ?? 0) + (j.counts?.skipped ?? 0);
  if (selected.value?.jobId === j.jobId && j.status === "running" && liveByteProgress.value.total > 0) {
    const pct = Math.round((liveByteProgress.value.written / liveByteProgress.value.total) * 100);
    return Math.min(100, Math.max(0, pct));
  }
  if (total > 0) {
    return Math.min(100, Math.max(0, Math.round((done / total) * 100)));
  }
  return 0;
}

function stageIndex(stage?: string): number {
  const idx = STAGES.indexOf((stage ?? "") as (typeof STAGES)[number]);
  return idx < 0 ? -1 : idx;
}

function jobPrimaryName(j: JobRecord): string {
  if (!j.urls.length) return j.jobId;
  if (j.urls.length === 1) return j.urls[0];
  return `${j.urls[0]} (+${j.urls.length - 1})`;
}

function jobStatusText(j: JobRecord): string {
  if (j.cookieConsent?.required) return "Consent needed";
  return statusLabel(j.status);
}

function jobStatusColor(j: JobRecord): string {
  if (j.cookieConsent?.required) return "var(--warn)";
  return statusColorVar(j.status);
}

function selectJob(j: JobRecord): void {
  selectedJobId.value = j.jobId;
}

function onRowKeyDown(e: KeyboardEvent, idx: number): void {
  if (e.key === "ArrowDown" && idx < filteredJobs.value.length - 1) {
    e.preventDefault();
    selectJob(filteredJobs.value[idx + 1]);
  } else if (e.key === "ArrowUp" && idx > 0) {
    e.preventDefault();
    selectJob(filteredJobs.value[idx - 1]);
  }
}

async function cancelJob(j: JobRecord): Promise<void> {
  actingJobId.value = j.jobId;
  actionError.value = "";
  const { error, response } = await api.POST("/api/v1/jobs/{id}/cancel", {
    params: { path: { id: j.jobId } },
  });
  actingJobId.value = null;
  if (!response.ok) {
    actionError.value = apiErrorMessage(response.status, error, `Cancel failed (${response.status})`);
  }
  await refreshJobs();
}

async function retrySessionFailed(j: JobRecord): Promise<void> {
  if (!j.session) return;
  actingJobId.value = j.jobId;
  actionError.value = "";
  const { data, error, response } = await api.POST("/api/v1/sessions/{name}/retry-failed", {
    params: { path: { name: j.session } },
  });
  actingJobId.value = null;
  if (!response.ok) {
    actionError.value = apiErrorMessage(response.status, error, `Retry failed (${response.status})`);
    return;
  }
  const refDto = data as unknown as { jobId?: string } | undefined;
  await refreshJobs();
  if (refDto?.jobId) {
    selectedJobId.value = refDto.jobId;
  }
}

function openCookieDialog(j: JobRecord): void {
  cookieJob.value = j;
  cookieFile.value = "";
  actionError.value = "";
}

async function submitCookieConsent(): Promise<void> {
  if (!cookieJob.value) return;
  confirmingCookie.value = true;
  actionError.value = "";
  const body = cookieFile.value.trim() ? { cookiesFile: cookieFile.value.trim() } : {};
  const { error, response } = await api.POST("/api/v1/jobs/{id}/confirm-cookie", {
    params: { path: { id: cookieJob.value.jobId } },
    body: body as never,
  });
  confirmingCookie.value = false;
  if (!response.ok) {
    actionError.value = apiErrorMessage(response.status, error, `Cookie consent failed (${response.status})`);
    return;
  }
  cookieJob.value = null;
  await refreshJobs();
}
</script>

<template>
  <div class="jobs-root">
    <!-- Filter & status bar -->
    <div class="jobs-subbar">
      <div class="pe-search-wrap jobs-filter-wrap">
        <PeIcon
          name="search"
          :size="13"
          class="pe-search-icon"
        />
        <input
          v-model="search"
          class="pe-input pe-input-sm"
          type="text"
          placeholder="Filter jobs..."
          aria-label="Filter jobs"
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

      <div
        class="pe-seg-group"
        role="group"
        aria-label="Filter by status"
      >
        <button
          type="button"
          :class="['pe-seg-btn', { 'pe-seg-btn--active': statusFilter === 'all' }]"
          @click="statusFilter = 'all'"
        >
          <span>All</span>
          <span class="pe-count-tag">{{ statusCounts.all }}</span>
        </button>
        <button
          type="button"
          :class="['pe-seg-btn', { 'pe-seg-btn--active': statusFilter === 'active' }]"
          @click="statusFilter = 'active'"
        >
          <span>Active</span>
          <span :class="['pe-count-tag', { 'jobs-cnt--accent': statusCounts.active > 0 }]">{{ statusCounts.active }}</span>
        </button>
        <button
          type="button"
          :class="['pe-seg-btn', { 'pe-seg-btn--active': statusFilter === 'failed' }]"
          @click="statusFilter = 'failed'"
        >
          <span>Failed</span>
          <span :class="['pe-count-tag', { 'jobs-cnt--err': statusCounts.failed > 0 }]">{{ statusCounts.failed }}</span>
        </button>
        <button
          type="button"
          :class="['pe-seg-btn', { 'pe-seg-btn--active': statusFilter === 'completed' }]"
          @click="statusFilter = 'completed'"
        >
          <span>Completed</span>
          <span :class="['pe-count-tag', { 'jobs-cnt--ok': statusCounts.completed > 0 }]">{{ statusCounts.completed }}</span>
        </button>
      </div>

      <button
        type="button"
        class="pe-btn-secondary pe-btn-sm jobs-refresh-btn"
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
      class="jobs-alert-strip"
      role="alert"
    >
      <span class="jobs-alert-msg">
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

    <!-- Top Queue Table -->
    <div class="jobs-table-pane">
      <PeState
        v-if="loadError"
        state="error"
        :message="loadError"
        @retry="load"
      />
      <PeState
        v-else-if="initialLoading && jobs.length === 0"
        state="loading"
        message="Loading jobs..."
      />
      <PeEmpty
        v-else-if="jobs.length === 0"
        icon="jobs"
        title="No jobs yet"
        hint="Start a capture to enqueue a download job and monitor live SSE progress here."
      >
        <template #actions>
          <button
            type="button"
            class="pe-btn-primary pe-btn-sm"
            @click="setView('capture')"
          >
            <PeIcon
              name="capture"
              :size="13"
            />
            <span>Open Capture</span>
          </button>
        </template>
      </PeEmpty>
      <table
        v-else
        class="pe-table"
      >
        <thead>
          <tr>
            <th>Source</th>
            <th style="width: 118px">
              Session
            </th>
            <th style="width: 72px">
              Stage
            </th>
            <th style="width: 108px">
              Progress
            </th>
            <th
              class="pe-num-col"
              style="width: 58px"
            >
              Items
            </th>
            <th
              class="pe-num-col"
              style="width: 74px"
            >
              Written
            </th>
            <th style="width: 92px">
              Status
            </th>
            <th
              class="pe-num-col"
              style="width: 118px"
            >
              Actions
            </th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="(j, idx) in filteredJobs"
            :key="j.jobId"
            :class="['jobs-row', { 'pe-row-selected': selected?.jobId === j.jobId }]"
            data-testid="job-row"
            tabindex="0"
            @click="selectJob(j)"
            @keydown.enter.self="selectJob(j)"
            @keydown.space.prevent.self="selectJob(j)"
            @keydown="onRowKeyDown($event, idx)"
          >
            <td class="jobs-cell-source pe-truncate">
              {{ jobPrimaryName(j) }}
            </td>
            <td class="pe-mono jobs-cell-muted pe-truncate">
              {{ j.session || "—" }}
            </td>
            <td class="jobs-cell-muted">
              {{ statusLabel(j.stage) }}
            </td>
            <td>
              <div class="jobs-prog-cell">
                <div class="pe-progress-track">
                  <div
                    class="pe-progress-fill"
                    :style="{ width: `${progressPercent(j)}%`, background: jobStatusColor(j) }"
                  />
                </div>
                <span class="pe-tabular jobs-prog-pct">{{ progressPercent(j) }}%</span>
              </div>
            </td>
            <td class="pe-num-col jobs-cell-muted">
              {{ j.counts?.done ?? 0 }}/{{ j.counts?.total ?? j.urls.length }}
            </td>
            <td class="pe-num-col jobs-cell-muted">
              {{ formatBytes(bytesForJob(j)) }}
            </td>
            <td>
              <span :class="j.cookieConsent?.required ? 'pe-tag pe-tag--warn' : statusTagClass(j.status)">
                <span
                  class="pe-status-sq"
                  :style="{ background: jobStatusColor(j) }"
                />
                <span>{{ jobStatusText(j) }}</span>
              </span>
            </td>
            <td
              class="pe-num-col"
              @click.stop
              @keydown.stop
            >
              <div class="jobs-row-actions">
                <button
                  v-if="j.cookieConsent?.required"
                  type="button"
                  class="pe-btn-secondary pe-btn-xs"
                  @click="openCookieDialog(j)"
                >
                  <PeIcon
                    name="shield"
                    :size="12"
                  />
                  <span>Grant cookies</span>
                </button>
                <button
                  v-if="j.status === 'running' || j.status === 'queued'"
                  type="button"
                  class="pe-btn-destructive pe-btn-xs"
                  :disabled="actingJobId === j.jobId"
                  @click="cancelJob(j)"
                >
                  <PeIcon
                    name="ban"
                    :size="12"
                  />
                  <span>Cancel</span>
                </button>
                <button
                  v-if="(j.status === 'failed' || j.status === 'cancelled') && j.session"
                  type="button"
                  class="pe-btn-secondary pe-btn-xs"
                  :disabled="actingJobId === j.jobId"
                  @click="retrySessionFailed(j)"
                >
                  <PeIcon
                    name="retry"
                    :size="12"
                  />
                  <span>Retry failed</span>
                </button>
              </div>
            </td>
          </tr>
          <tr v-if="filteredJobs.length === 0">
            <td
              colspan="8"
              class="jobs-empty-cell"
            >
              No jobs match the current filter.
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- Resizable Docked Bottom Detail Pane: Output / Artifacts / Manifest -->
    <PeDock
      v-if="selected"
      storage-key="pe.dock.jobs"
      :default-height="340"
      testid="job-dock"
    >
      <template #tabs>
        <button
          type="button"
          :class="['pe-tab', { 'pe-tab-active': detailTab === 'output' }]"
          @click="detailTab = 'output'"
        >
          <PeIcon
            name="terminal"
            :size="13"
          />
          <span>Output</span>
        </button>
        <button
          type="button"
          :class="['pe-tab', { 'pe-tab-active': detailTab === 'artifacts' }]"
          @click="detailTab = 'artifacts'"
        >
          <PeIcon
            name="package"
            :size="13"
          />
          <span>Artifacts</span>
          <span
            v-if="selected.artifacts?.length"
            class="pe-tab-count"
          >{{ selected.artifacts.length }}</span>
        </button>
        <button
          type="button"
          :class="['pe-tab', { 'pe-tab-active': detailTab === 'manifest' }]"
          @click="detailTab = 'manifest'"
        >
          <PeIcon
            name="file-json"
            :size="13"
          />
          <span>Manifest</span>
        </button>
      </template>

      <template #actions>
        <span
          v-if="selected.status === 'running' || selected.status === 'queued'"
          class="pe-status-inline jobs-sse-state"
          :style="{ color: connected ? 'var(--ok)' : 'var(--warn)' }"
        >
          <span
            class="pe-status-sq"
            :style="{ background: connected ? 'var(--ok)' : 'var(--warn)' }"
          />
          <span>{{ connected ? "SSE live" : "Reconnecting" }}</span>
        </span>
        <span
          v-else-if="ended"
          class="jobs-sse-state"
        >
          Stream closed
        </span>
        <span class="pe-mono jobs-dock-id">{{ selected.jobId }}</span>
      </template>

      <PeLogViewer
        v-if="detailTab === 'output'"
        :lines="logLines"
        :empty-text="selected.status === 'running' || selected.status === 'queued' ? 'Waiting for SSE events...' : 'No buffered stream events for this job.'"
        copy-key="job-log"
      />

      <div
        v-else-if="detailTab === 'artifacts'"
        class="jobs-artifacts-wrap"
      >
        <div
          v-if="!selected.artifacts?.length"
          class="jobs-dock-empty-pad"
        >
          No artifacts recorded for this job yet.
        </div>
        <table
          v-else
          class="pe-table"
        >
          <thead>
            <tr>
              <th>Filename</th>
              <th style="width: 84px">
                Kind
              </th>
              <th
                class="pe-num-col"
                style="width: 96px"
              >
                Size
              </th>
              <th>SHA-256</th>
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
              v-for="art in selected.artifacts"
              :key="art.sha256 + art.name"
            >
              <td class="pe-mono">
                {{ art.name }}
              </td>
              <td class="jobs-cell-muted">
                {{ art.kind || "other" }}
              </td>
              <td class="pe-num-col">
                {{ formatBytes(art.bytes) }}
              </td>
              <td
                class="pe-mono jobs-cell-muted pe-truncate"
                style="max-width: 300px"
                :title="art.sha256"
              >
                {{ art.sha256 || "—" }}
              </td>
              <td class="pe-num-col">
                <button
                  v-if="art.sha256"
                  type="button"
                  :class="['pe-btn-ghost pe-btn-copy', { 'pe-btn-copy--done': copiedKey === `art-${art.name}` }]"
                  @click="copy(`art-${art.name}`, art.sha256)"
                >
                  <PeIcon
                    :name="copiedKey === `art-${art.name}` ? 'check' : 'copy'"
                    :size="11"
                  />
                  <span>{{ copiedKey === `art-${art.name}` ? "Copied" : "Copy" }}</span>
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div
        v-else
        class="jobs-manifest-pad"
      >
        <div class="pe-kv-grid jobs-manifest-grid">
          <span class="pe-kv-k">Job ID</span>
          <span class="pe-kv-v pe-mono">{{ selected.jobId }}</span>

          <span class="pe-kv-k">Session</span>
          <span class="pe-kv-v pe-mono">{{ selected.session || "—" }}</span>

          <span class="pe-kv-k">Pipeline stage</span>
          <span class="pe-kv-v jobs-stages-inline">
            <span
              v-for="(st, idx) in STAGES"
              :key="st"
              class="jobs-stage-step"
            >
              <span
                :style="{
                  color:
                    idx < stageIndex(selected.stage)
                      ? 'var(--ok)'
                      : idx === stageIndex(selected.stage)
                        ? 'var(--accent)'
                        : 'var(--text-3)',
                  fontWeight: idx === stageIndex(selected.stage) ? 600 : 400,
                }"
              >{{ statusLabel(st) }}</span>
              <span
                v-if="idx < STAGES.length - 1"
                class="jobs-stage-arrow"
              >→</span>
            </span>
          </span>

          <span class="pe-kv-k">Source URLs</span>
          <span class="pe-kv-v pe-mono">
            <div
              v-for="u in selected.urls"
              :key="u"
            >{{ u }}</div>
          </span>

          <span class="pe-kv-k">Counts</span>
          <span class="pe-kv-v pe-tabular">
            {{ selected.counts?.done ?? 0 }} done, {{ selected.counts?.failed ?? 0 }} failed, {{ selected.counts?.skipped ?? 0 }} skipped of {{ selected.counts?.total ?? selected.urls.length }}
          </span>

          <span class="pe-kv-k">Bytes written</span>
          <span class="pe-kv-v pe-tabular">{{ formatBytes(bytesForJob(selected)) }}</span>

          <span class="pe-kv-k">Created</span>
          <span class="pe-kv-v pe-tabular">{{ formatTimestamp(selected.createdAt) }}</span>

          <span class="pe-kv-k">Finished</span>
          <span class="pe-kv-v pe-tabular">{{ formatTimestamp(selected.finishedAt) }}</span>

          <template v-if="selected.error">
            <span class="pe-kv-k">Error</span>
            <span
              class="pe-kv-v pe-mono"
              style="color: var(--err)"
            >{{ selected.error.code }}: {{ selected.error.message }}</span>
          </template>
        </div>
      </div>
    </PeDock>

    <!-- Contextual Right Inspector (mounted only when a job is selected) -->
    <Teleport
      v-if="showInspectorPortal && selected"
      to="#pe-inspector-content"
    >
      <div class="pe-insp-body">
        <div class="pe-insp-header">
          <span class="pe-insp-header-title">
            <PeIcon
              name="jobs"
              :size="14"
            />
            <span>Selected job</span>
          </span>
        </div>

        <div class="jobs-insp-title">
          {{ jobPrimaryName(selected) }}
        </div>

        <div
          v-if="selected.cookieConsent?.required"
          class="jobs-consent-box"
        >
          <div class="jobs-consent-title">
            <PeIcon
              name="shield"
              :size="13"
            />
            <span>Cookie consent required</span>
          </div>
          <div class="pe-mono jobs-consent-domains">
            {{ selected.cookieConsent.domains?.join(", ") || "Source host" }}
          </div>
          <button
            type="button"
            class="pe-btn-primary pe-btn-sm"
            @click="openCookieDialog(selected)"
          >
            <PeIcon
              name="shield"
              :size="13"
            />
            <span>Grant cookie consent</span>
          </button>
        </div>

        <div class="pe-kv-grid jobs-insp-kv">
          <span class="pe-kv-k">Job ID</span>
          <span class="pe-kv-v pe-mono">{{ selected.jobId }}</span>
          <span class="pe-kv-k">Session</span>
          <span class="pe-kv-v pe-mono">{{ selected.session || "—" }}</span>
          <span class="pe-kv-k">Status</span>
          <span class="pe-kv-v">
            <span :class="selected.cookieConsent?.required ? 'pe-tag pe-tag--warn' : statusTagClass(selected.status)">
              <span
                class="pe-status-sq"
                :style="{ background: jobStatusColor(selected) }"
              />
              <span>{{ jobStatusText(selected) }}</span>
            </span>
          </span>
          <span class="pe-kv-k">Stage</span>
          <span class="pe-kv-v">{{ statusLabel(selected.stage) }}</span>
          <span class="pe-kv-k">Progress</span>
          <span class="pe-kv-v pe-tabular">{{ progressPercent(selected) }}%</span>
          <span class="pe-kv-k">Items</span>
          <span class="pe-kv-v pe-tabular">
            {{ selected.counts?.done ?? 0 }}/{{ selected.counts?.total ?? selected.urls.length }}
          </span>
          <span class="pe-kv-k">Written</span>
          <span class="pe-kv-v pe-tabular">{{ formatBytes(bytesForJob(selected)) }}</span>
          <span class="pe-kv-k">Created</span>
          <span class="pe-kv-v pe-tabular">{{ formatTimestamp(selected.createdAt) }}</span>
          <span class="pe-kv-k">Finished</span>
          <span class="pe-kv-v pe-tabular">{{ formatTimestamp(selected.finishedAt) }}</span>
        </div>

        <div
          v-if="
            selected.status === 'running' ||
              selected.status === 'queued' ||
              ((selected.status === 'failed' || selected.status === 'cancelled') && selected.session)
          "
          class="jobs-insp-actions"
        >
          <button
            v-if="selected.status === 'running' || selected.status === 'queued'"
            type="button"
            class="pe-btn-destructive pe-btn-sm"
            :disabled="actingJobId === selected.jobId"
            @click="cancelJob(selected)"
          >
            <PeIcon
              name="ban"
              :size="13"
            />
            <span>Cancel job</span>
          </button>
          <button
            v-if="(selected.status === 'failed' || selected.status === 'cancelled') && selected.session"
            type="button"
            class="pe-btn-primary pe-btn-sm"
            :disabled="actingJobId === selected.jobId"
            @click="retrySessionFailed(selected)"
          >
            <PeIcon
              name="retry"
              :size="13"
            />
            <span>Retry failed</span>
          </button>
        </div>

        <div class="pe-form-stack">
          <div>
            <div class="pe-label-row">
              <span
                class="pe-label"
                style="margin: 0"
              >Source URI</span>
              <button
                type="button"
                :class="['pe-btn-ghost pe-btn-copy', { 'pe-btn-copy--done': copiedKey === 'job-uri' }]"
                @click="copy('job-uri', selected.urls[0] ?? '')"
              >
                <PeIcon
                  :name="copiedKey === 'job-uri' ? 'check' : 'copy'"
                  :size="11"
                />
                <span>{{ copiedKey === "job-uri" ? "Copied" : "Copy" }}</span>
              </button>
            </div>
            <div class="pe-mono-box">
              {{ selected.urls[0] ?? "—" }}
            </div>
          </div>

          <div v-if="selected.artifacts?.length">
            <div class="pe-label-row">
              <span
                class="pe-label"
                style="margin: 0"
              >
                SHA-256{{ selected.artifacts.length > 1 ? ` (1 of ${selected.artifacts.length})` : "" }}
              </span>
              <button
                type="button"
                :class="['pe-btn-ghost pe-btn-copy', { 'pe-btn-copy--done': copiedKey === 'job-sha' }]"
                @click="copy('job-sha', selected.artifacts[0].sha256)"
              >
                <PeIcon
                  :name="copiedKey === 'job-sha' ? 'check' : 'copy'"
                  :size="11"
                />
                <span>{{ copiedKey === "job-sha" ? "Copied" : "Copy" }}</span>
              </button>
            </div>
            <div
              class="pe-mono-box"
              style="color: var(--ok)"
            >
              {{ selected.artifacts[0].sha256 || "—" }}
            </div>
          </div>

          <div v-if="selected.error">
            <div class="pe-label">
              Error
            </div>
            <div
              class="pe-mono-box"
              style="color: var(--err)"
            >
              {{ selected.error.code }}: {{ selected.error.message }}
            </div>
          </div>
        </div>
      </div>
    </Teleport>

    <!-- Cookie Consent Dialog -->
    <PeDialog
      :open="cookieJob !== null"
      @update:open="cookieJob = null"
    >
      <template #title>
        Cookie consent required
      </template>
      <template #description>
        Authorize cookies for authenticated extraction.
      </template>
      <p class="jobs-dialog-text">
        This job paused because
        <strong class="pe-mono">{{ cookieJob?.cookieConsent?.domains?.join(", ") || "the source" }}</strong>
        requires authentication cookies. Leave the path blank to use the server's configured cookie jar, or specify a Netscape cookies file path.
      </p>
      <div>
        <label
          class="pe-label"
          for="jobs-cookie-file"
        >Cookies file override (optional)</label>
        <input
          id="jobs-cookie-file"
          v-model="cookieFile"
          class="pe-input pe-mono"
          type="text"
          autocomplete="off"
          placeholder="Use server default cookie jar"
        >
      </div>
      <template #actions>
        <button
          type="button"
          class="pe-btn-secondary pe-btn-sm"
          @click="cookieJob = null"
        >
          Cancel
        </button>
        <button
          type="button"
          class="pe-btn-primary pe-btn-sm"
          :disabled="confirmingCookie"
          @click="submitCookieConsent"
        >
          <PeIcon
            name="shield"
            :size="13"
          />
          <span>{{ confirmingCookie ? "Granting..." : "Grant consent" }}</span>
        </button>
      </template>
    </PeDialog>
  </div>
</template>

<style scoped>
.jobs-root {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
}

.jobs-subbar {
  padding: 12px 20px;
  border-bottom: 1px solid var(--hairline);
  background: var(--bg-surface);
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  flex-shrink: 0;
}

.jobs-filter-wrap {
  width: 260px;
}

.jobs-seg-cnt {
  font-size: 12px;
  color: var(--text-3);
}

.jobs-cnt--accent {
  background: var(--accent-soft);
  border-color: var(--accent-border);
  color: var(--accent-text);
}

.jobs-cnt--err {
  background: var(--err-soft);
  border-color: var(--err-border);
  color: var(--err);
}

.jobs-cnt--ok {
  background: var(--ok-soft);
  border-color: var(--ok-border);
  color: var(--ok);
}

.jobs-insp-actions {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
  margin-bottom: 16px;
}

.jobs-refresh-btn {
  margin-left: auto;
}

.jobs-alert-strip {
  padding: 8px 20px;
  border-bottom: 1px solid var(--hairline);
  border-left: 3px solid var(--err);
  background: var(--bg-elevated);
  color: var(--err);
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-size: 13px;
  flex-shrink: 0;
}

.jobs-alert-msg {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

.jobs-table-pane {
  flex: 1;
  min-height: 0;
  overflow: auto;
  display: flex;
  flex-direction: column;
}

.jobs-row {
  cursor: pointer;
}

.jobs-cell-source {
  font-weight: 500;
  max-width: 240px;
}

.jobs-cell-muted {
  color: var(--text-2);
  max-width: 118px;
}

.jobs-prog-cell {
  display: flex;
  align-items: center;
  gap: 8px;
}

.jobs-prog-pct {
  font-size: 13px;
  width: 38px;
  text-align: right;
  color: var(--text-2);
}

.jobs-row-actions {
  display: inline-flex;
  gap: 6px;
  justify-content: flex-end;
}

.jobs-empty-cell {
  padding: 24px 16px;
  color: var(--text-3);
}

.jobs-sse-state,
.jobs-dock-id {
  font-size: 12.5px;
  color: var(--text-3);
}

.jobs-dock-empty-pad {
  padding: 18px 20px;
  font-size: 13px;
  color: var(--text-3);
}

.jobs-artifacts-wrap {
  height: 100%;
}

.jobs-manifest-pad {
  padding: 16px 20px;
}

.jobs-manifest-grid {
  max-width: 720px;
}

.jobs-stages-inline {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}

.jobs-stage-step {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.jobs-stage-arrow {
  color: var(--text-3);
}

.jobs-insp-title {
  font-weight: 500;
  margin-bottom: 12px;
  word-break: break-word;
}

.jobs-insp-kv {
  margin-bottom: 14px;
}

.jobs-consent-box {
  margin-bottom: 14px;
  padding: 10px;
  background: var(--bg-chrome);
  border: 1px solid var(--warn);
  border-radius: 4px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.jobs-consent-title {
  font-size: 12px;
  font-weight: 600;
  color: var(--warn);
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.jobs-consent-domains {
  color: var(--text-2);
  word-break: break-all;
}

.jobs-dialog-text {
  margin: 0;
  font-size: 13px;
  color: var(--text-2);
}
</style>
