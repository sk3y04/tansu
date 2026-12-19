<script setup lang="ts">
// JobsView (M2): job list with timeline stage, live SSE progress (counts and
// bytes, not spinners), cancel, and the cookie-confirm dialog.
import { computed, onMounted, ref } from "vue";
import { api } from "../api/client";
import { useJobEvents, type JobEvent } from "../composables/useJobEvents";
import PvBadge from "../components/PvBadge.vue";
import PvButton from "../components/PvButton.vue";
import PvDialog from "../components/PvDialog.vue";
import PvEmpty from "../components/PvEmpty.vue";
import PvPanel from "../components/PvPanel.vue";
import PvProgress from "../components/PvProgress.vue";
import PvState from "../components/PvState.vue";

interface Job {
  jobId: string;
  status: string;
  session?: string;
  urls: string[];
  stage?: string;
  counts?: { total?: number; done?: number; failed?: number; skipped?: number };
  bytesWritten?: number;
  artifacts?: { name: string; sha256: string; bytes: number }[];
  warnings?: string[];
  error?: { code?: string; message?: string };
  cookieConsent?: { required?: boolean; domains?: string[] };
}

const jobs = ref<Job[]>([]);
const loading = ref(true);
const loadError = ref("");
const selected = ref<Job | null>(null);
const cookieJob = ref<Job | null>(null);
const cookieFile = ref("");
const acting = ref(false);

const STAGES = ["resolve", "collect", "process", "package", "complete"] as const;

async function load() {
  loading.value = true;
  loadError.value = "";
  const { response, error } = await api.GET("/v1/jobs");
  loading.value = false;
  if (response.ok) {
    const body = (await response.json()) as { jobs?: Job[] };
    jobs.value = body.jobs ?? [];
    // Keep the selection fresh.
    if (selected.value) {
      selected.value = jobs.value.find((j) => j.jobId === selected.value?.jobId) ?? null;
    }
  } else {
    loadError.value = JSON.stringify((error as unknown as { error?: unknown })?.error ?? response.status);
  }
}

onMounted(() => {
  void load();
  // Light polling keeps the list fresh even without an open SSE stream.
  setInterval(() => void load(), 5000);
});

// The SSE stream follows the selected job; switching selection reconnects.
const selectedId = computed(() => selected.value?.jobId ?? null);
const { events, connected } = useJobEvents(selectedId);

// Latest progress numbers come from SSE events; counts come from the job DTO.
const liveProgress = computed(() => {
  let written = 0;
  let total = 0;
  for (const ev of events.value as JobEvent[]) {
    if (ev.written !== undefined) written = Math.max(written, ev.written);
    if (ev.total !== undefined) total = Math.max(total, ev.total);
  }
  const c = selected.value?.counts;
  const done = c?.done ?? 0;
  const tot = c?.total ?? 0;
  return { written, total: total || written, done, tot };
});

function stageIndex(stage?: string): number {
  const i = STAGES.indexOf((stage ?? "") as (typeof STAGES)[number]);
  return i < 0 ? 0 : i;
}

function statusTone(status?: string): "neutral" | "accent" | "success" | "warning" | "danger" {
  switch (status) {
    case "completed":
      return "success";
    case "running":
    case "queued":
      return "accent";
    case "failed":
      return "danger";
    case "cancelled":
      return "warning";
    default:
      return "neutral";
  }
}

async function cancel(job: Job) {
  acting.value = true;
  await api.POST("/v1/jobs/{id}/cancel", { params: { path: { id: job.jobId } } });
  acting.value = false;
  void load();
}

function openCookieDialog(job: Job) {
  cookieJob.value = job;
  cookieFile.value = "";
}

async function confirmCookie() {
  if (!cookieJob.value) return;
  acting.value = true;
  const body = cookieFile.value.trim() ? { cookiesFile: cookieFile.value.trim() } : {};
  await api.POST("/v1/jobs/{id}/confirm-cookie", {
    params: { path: { id: cookieJob.value.jobId } },
    body: body as never,
  });
  acting.value = false;
  cookieJob.value = null;
  void load();
}

function fmtBytes(n?: number): string {
  if (!n) return "0 B";
  const units = ["B", "KB", "MB", "GB"];
  let v = n;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v.toFixed(i === 0 ? 0 : 1)} ${units[i]}`;
}
</script>

<template>
  <div class="jobs">
    <h2 class="jobs__title">
      Jobs
    </h2>
    <PvState
      v-if="loadError"
      state="error"
      :message="loadError"
      @retry="load"
    />
    <PvState
      v-else-if="loading && jobs.length === 0"
      state="loading"
    />
    <PvEmpty
      v-else-if="jobs.length === 0"
      title="No jobs yet"
      hint="Capture a URL to start your first job."
    />
    <div
      v-else
      class="jobs__grid"
    >
      <PvPanel
        title="Jobs"
        class="jobs__list"
      >
        <ul class="jobs__items">
          <li
            v-for="job in jobs"
            :key="job.jobId"
          >
            <button
              class="jobs__item"
              :class="{ 'jobs__item--active': selected?.jobId === job.jobId }"
              @click="selected = job"
            >
              <span class="jobs__item-url">{{ job.urls[0] ?? job.jobId }}</span>
              <PvBadge :tone="statusTone(job.status)">
                {{ job.status }}
              </PvBadge>
            </button>
          </li>
        </ul>
      </PvPanel>

      <PvPanel
        v-if="selected"
        :title="selected.jobId"
        class="jobs__detail"
      >
        <template #actions>
          <PvButton
            v-if="selected.status === 'running' || selected.status === 'queued'"
            size="sm"
            variant="danger"
            :loading="acting"
            @click="cancel(selected)"
          >
            Cancel
          </PvButton>
        </template>

        <!-- Timeline: Resolve → Collect → Process → Package → Complete. -->
        <ol class="jobs__timeline">
          <li
            v-for="(s, i) in STAGES"
            :key="s"
            class="jobs__stage"
            :class="{
              'jobs__stage--done': i < stageIndex(selected.stage),
              'jobs__stage--active': i === stageIndex(selected.stage),
            }"
          >
            {{ s }}
          </li>
        </ol>

        <PvProgress
          v-if="selected.status === 'running'"
          :value="liveProgress.done"
          :max="Math.max(1, liveProgress.tot)"
          :label="`${liveProgress.done}/${liveProgress.tot} items · ${fmtBytes(selected.bytesWritten)} written`"
        />
        <p
          v-else-if="selected.counts"
          class="jobs__counts pv-numeric"
        >
          {{ selected.counts.done ?? 0 }}/{{ selected.counts.total ?? 0 }} done ·
          {{ selected.counts.failed ?? 0 }} failed · {{ fmtBytes(selected.bytesWritten) }}
        </p>

        <p
          v-if="!connected && selected.status === 'running'"
          class="jobs__sse-hint"
        >
          live stream reconnecting…
        </p>

        <div
          v-if="selected.cookieConsent?.required"
          class="jobs__consent"
        >
          <PvBadge tone="warning">
            cookie consent required
          </PvBadge>
          <span class="jobs__consent-domains">{{ selected.cookieConsent.domains?.join(", ") }}</span>
          <PvButton
            size="sm"
            variant="primary"
            @click="openCookieDialog(selected)"
          >
            Grant
          </PvButton>
        </div>

        <ul
          v-if="selected.error"
          class="jobs__errors"
        >
          <li class="pv-mono">
            {{ selected.error.code }}: {{ selected.error.message }}
          </li>
        </ul>
        <ul
          v-if="selected.warnings?.length"
          class="jobs__warnings"
        >
          <li
            v-for="(w, i) in selected.warnings"
            :key="i"
          >
            {{ w }}
          </li>
        </ul>

        <table
          v-if="selected.artifacts?.length"
          class="jobs__artifacts"
        >
          <thead>
            <tr>
              <th>Artifact</th>
              <th>Size</th>
              <th>SHA-256</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="a in selected.artifacts"
              :key="a.sha256 + a.name"
            >
              <td>{{ a.name }}</td>
              <td class="pv-numeric">
                {{ fmtBytes(a.bytes) }}
              </td>
              <td class="pv-mono jobs__sha">
                {{ a.sha256.slice(0, 12) }}…
              </td>
            </tr>
          </tbody>
        </table>

        <div
          v-if="events.length"
          class="jobs__events"
        >
          <div
            v-for="(ev, i) in events.slice(-8)"
            :key="i"
            class="jobs__event pv-mono"
          >
            {{ ev.kind }}{{ ev.url ? " · " + ev.url : "" }}{{ ev.error ? " · " + ev.error.message : "" }}
          </div>
        </div>
      </PvPanel>
    </div>

    <PvDialog
      :open="cookieJob !== null"
      @update:open="cookieJob = null"
    >
      <template #title>
        Cookie consent
      </template>
      <p>
        This job needs cookies for
        <strong>{{ cookieJob?.cookieConsent?.domains?.join(", ") || "the source" }}</strong>.
        Point it at a Netscape cookies file, or grant with the server's current cookie
        configuration.
      </p>
      <input
        v-model="cookieFile"
        type="text"
        placeholder="cookies file (optional)"
        class="jobs__cookie-input"
      >
      <template #actions>
        <PvButton @click="cookieJob = null">
          Cancel
        </PvButton>
        <PvButton
          variant="primary"
          :loading="acting"
          @click="confirmCookie"
        >
          Grant consent
        </PvButton>
      </template>
    </PvDialog>
  </div>
</template>

<style scoped>
.jobs {
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-4);
}
.jobs__title {
  margin: 0;
  font-family: var(--pv-font-display);
  font-size: 1.5rem;
}
.jobs__grid {
  display: grid;
  grid-template-columns: minmax(16rem, 24rem) 1fr;
  gap: var(--pv-space-4);
  align-items: start;
}
.jobs__items {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-1);
}
.jobs__item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--pv-space-2);
  width: 100%;
  text-align: left;
  background: transparent;
  border: 1px solid transparent;
  border-radius: var(--pv-radius-sm);
  color: var(--pv-text-muted);
  cursor: pointer;
  font-size: 0.875rem;
  padding: var(--pv-space-2);
}
.jobs__item:hover {
  background: var(--pv-surface-1);
  color: var(--pv-text);
}
.jobs__item--active {
  background: var(--pv-accent-soft);
  border-color: var(--pv-accent-border);
  color: var(--pv-text);
}
.jobs__item-url {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-family: var(--pv-font-mono);
  font-size: 0.8125rem;
}
.jobs__timeline {
  display: flex;
  gap: var(--pv-space-1);
  list-style: none;
  margin: 0 0 var(--pv-space-4);
  padding: 0;
  flex-wrap: wrap;
}
.jobs__stage {
  font-size: 0.75rem;
  letter-spacing: 0.02em;
  color: var(--pv-text-faint);
  padding: var(--pv-space-1) var(--pv-space-2);
  border: 1px solid var(--pv-border-subtle);
  border-radius: var(--pv-radius-sm);
  text-transform: capitalize;
}
.jobs__stage--done {
  color: var(--pv-success);
  border-color: color-mix(in oklch, var(--pv-success) 40%, transparent);
}
.jobs__stage--active {
  color: var(--pv-text);
  background: var(--pv-accent-soft);
  border-color: var(--pv-accent-border);
}
.jobs__counts {
  font-size: 0.875rem;
  color: var(--pv-text-muted);
}
.jobs__sse-hint {
  font-size: 0.75rem;
  color: var(--pv-text-faint);
}
.jobs__consent {
  display: flex;
  align-items: center;
  gap: var(--pv-space-3);
  margin-top: var(--pv-space-3);
  flex-wrap: wrap;
}
.jobs__consent-domains {
  font-family: var(--pv-font-mono);
  font-size: 0.8125rem;
  color: var(--pv-text-muted);
}
.jobs__errors,
.jobs__warnings {
  margin: var(--pv-space-3) 0 0;
  padding-left: var(--pv-space-4);
  font-size: 0.8125rem;
}
.jobs__errors {
  color: var(--pv-danger);
}
.jobs__warnings {
  color: var(--pv-warning);
}
.jobs__artifacts {
  width: 100%;
  border-collapse: collapse;
  margin-top: var(--pv-space-4);
  font-size: 0.8125rem;
}
.jobs__artifacts th,
.jobs__artifacts td {
  text-align: left;
  padding: var(--pv-space-1) var(--pv-space-2);
  border-bottom: 1px solid var(--pv-border-subtle);
}
.jobs__sha {
  color: var(--pv-text-faint);
}
.jobs__events {
  margin-top: var(--pv-space-4);
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-1);
}
.jobs__event {
  font-size: 0.75rem;
  color: var(--pv-text-muted);
}
.jobs__cookie-input {
  width: 100%;
  margin-top: var(--pv-space-3);
  background: var(--pv-surface-1);
  border: 1px solid var(--pv-border-strong);
  border-radius: var(--pv-radius-sm);
  color: var(--pv-text);
  font-family: var(--pv-font-mono);
  padding: var(--pv-space-2) var(--pv-space-3);
}
@media (max-width: 900px) {
  .jobs__grid {
    grid-template-columns: 1fr;
  }
}
</style>