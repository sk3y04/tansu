<script setup lang="ts">
// SoulseekView (M4): the slskd control surface — health banner, connection
// settings (API key write-only), single-flight search, durable download jobs,
// curated shares and the reconcile watch toggle.
import { onMounted, ref } from "vue";
import { api } from "../api/client";
import PvBadge from "../components/PvBadge.vue";
import PvButton from "../components/PvButton.vue";
import PvEmpty from "../components/PvEmpty.vue";
import PvPanel from "../components/PvPanel.vue";
import PvState from "../components/PvState.vue";

interface Health {
  state: string;
  warnings?: string[];
  detail?: string;
}
interface Settings {
  baseUrl: string;
  apiKeyConfigured: boolean;
  downloadsRoot?: string;
  enabled: boolean;
}
interface SearchFile {
  fileId: string;
  username?: string;
  filename: string;
  size: number;
  bitRate?: number;
  extensions?: string;
}
interface SearchResults {
  query: string;
  elapsedMs?: number;
  coalesced?: boolean;
  files: SearchFile[];
}
interface Job {
  id: string;
  state: string;
  query?: string;
  fileCount?: number;
  bytesTotal?: number;
  createdAt?: string;
  error?: string;
}
interface Share {
  name: string;
  directory?: string;
  fileCount?: number;
}
interface Watch {
  enabled: boolean;
  intervalSeconds: number;
  lastReconcileAt?: string;
}

const health = ref<Health | null>(null);
const healthLoading = ref(true);

const settings = ref<Settings | null>(null);
const formBaseUrl = ref("");
const formEnabled = ref(true);
const formApiKey = ref("");
const savingSettings = ref(false);

const query = ref("");
const searching = ref(false);
const results = ref<SearchResults | null>(null);
const searchError = ref("");

const jobs = ref<Job[]>([]);
const jobsLoading = ref(true);
const cancelling = ref<string | null>(null);

const shares = ref<Share[]>([]);

const watch = ref<Watch | null>(null);
const watchInterval = ref(60);
const savingWatch = ref(false);

const message = ref("");

async function loadHealth() {
  healthLoading.value = true;
  const { response } = await api.GET("/v1/soulseek/health");
  healthLoading.value = false;
  if (response.ok) health.value = (await response.json()) as Health;
}

async function loadSettings() {
  const { response } = await api.GET("/v1/soulseek/settings");
  if (response.ok) {
    settings.value = (await response.json()) as Settings;
    formBaseUrl.value = settings.value.baseUrl;
    formEnabled.value = settings.value.enabled;
  }
}

async function saveSettings() {
  savingSettings.value = true;
  message.value = "";
  const body: Record<string, unknown> = { baseUrl: formBaseUrl.value.trim(), enabled: formEnabled.value };
  if (formApiKey.value.trim() !== "") body["apiKey"] = formApiKey.value;
  const res = await api.PUT("/v1/soulseek/settings", { body });
  savingSettings.value = false;
  if (!res.response.ok) {
    const e = res.error as { error?: { message?: string } } | undefined;
    message.value = e?.error?.message ?? `Save failed (${res.response.status}).`;
    return;
  }
  formApiKey.value = "";
  await loadSettings();
  await loadHealth();
}

async function search() {
  const q = query.value.trim();
  if (!q) return;
  searching.value = true;
  searchError.value = "";
  const res = await api.POST("/v1/soulseek/search", { body: { query: q } });
  searching.value = false;
  if (!res.response.ok) {
    const e = res.error as { error?: { message?: string } } | undefined;
    searchError.value = e?.error?.message ?? `Search failed (${res.response.status}).`;
    results.value = null;
    return;
  }
  results.value = (await res.response.json()) as SearchResults;
}

async function loadJobs() {
  jobsLoading.value = true;
  const { response } = await api.GET("/v1/soulseek/jobs");
  jobsLoading.value = false;
  if (response.ok) {
    const body = (await response.json()) as { jobs?: Job[] };
    jobs.value = body.jobs ?? [];
  }
}

async function cancelJob(id: string) {
  cancelling.value = id;
  const res = await api.POST("/v1/soulseek/jobs/{id}/cancel", { params: { path: { id } } });
  cancelling.value = null;
  if (!res.response.ok) {
    const e = res.error as { error?: { message?: string } } | undefined;
    message.value = e?.error?.message ?? `Cancel failed (${res.response.status}).`;
  }
  await loadJobs();
}

async function loadShares() {
  const { response } = await api.GET("/v1/soulseek/shares");
  if (response.ok) {
    const body = (await response.json()) as { shares?: Share[] };
    shares.value = body.shares ?? [];
  }
}

async function loadWatch() {
  const { response } = await api.GET("/v1/soulseek/watch");
  if (response.ok) {
    watch.value = (await response.json()) as Watch;
    watchInterval.value = watch.value.intervalSeconds;
  }
}

async function saveWatch() {
  savingWatch.value = true;
  const res = await api.PUT("/v1/soulseek/watch", { body: { enabled: watch.value?.enabled ?? false, intervalSeconds: watchInterval.value } });
  savingWatch.value = false;
  if (!res.response.ok) {
    const e = res.error as { error?: { message?: string } } | undefined;
    message.value = e?.error?.message ?? `Watch save failed (${res.response.status}).`;
  }
  await loadWatch();
}

function toggleWatch() {
  if (watch.value) watch.value.enabled = !watch.value.enabled;
}

function healthTone(state?: string): "neutral" | "accent" | "success" | "warning" | "danger" {
  switch (state) {
    case "reachable":
      return "success";
    case "disconnected":
      return "warning";
    case "unreachable":
    case "auth_error":
      return "danger";
    default:
      return "neutral";
  }
}

function jobTone(state?: string): "neutral" | "accent" | "success" | "warning" | "danger" {
  switch (state) {
    case "completed":
      return "success";
    case "failed":
    case "import_failed":
      return "danger";
    case "downloading":
    case "enqueuing":
      return "accent";
    case "interrupted":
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

onMounted(() => {
  void loadHealth();
  void loadSettings();
  void loadJobs();
  void loadShares();
  void loadWatch();
});
</script>

<template>
  <div class="slsk">
    <h2 class="slsk__title">
      Soulseek
    </h2>

    <div
      v-if="health"
      class="slsk__health"
      role="status"
    >
      <PvBadge :tone="healthTone(health.state)">
        {{ health.state }}
      </PvBadge>
      <span
        v-if="health.detail"
        class="slsk__health-detail"
      >{{ health.detail }}</span>
      <ul
        v-if="health.warnings && health.warnings.length"
        class="slsk__warnings"
      >
        <li
          v-for="(w, i) in health.warnings"
          :key="i"
        >
          {{ w }}
        </li>
      </ul>
    </div>
    <PvState
      v-else-if="healthLoading"
      state="loading"
    />

    <p
      v-if="message"
      class="slsk__message"
      role="status"
    >
      {{ message }}
    </p>

    <PvPanel title="Connection">
      <form
        class="slsk__settings"
        @submit.prevent="saveSettings"
      >
        <label
          class="slsk__label"
          for="slsk-url"
        >Base URL</label>
        <input
          id="slsk-url"
          v-model="formBaseUrl"
          class="slsk__input"
          type="url"
          placeholder="http://127.0.0.1:5030"
        >
        <label
          class="slsk__label"
          for="slsk-key"
        >API key</label>
        <input
          id="slsk-key"
          v-model="formApiKey"
          class="slsk__input"
          :type="formApiKey ? 'text' : 'password'"
          :placeholder="settings && settings.apiKeyConfigured ? '•••••• (stored; type to replace)' : 'not set'"
          autocomplete="off"
        >
        <label class="slsk__toggle">
          <input
            v-model="formEnabled"
            type="checkbox"
          >
          Enabled
        </label>
        <PvButton
          type="submit"
          variant="primary"
          :loading="savingSettings"
        >
          Save
        </PvButton>
      </form>
    </PvPanel>

    <PvPanel title="Search">
      <form
        class="slsk__search"
        @submit.prevent="search"
      >
        <label
          class="slsk__sr"
          for="slsk-q"
        >Search query</label>
        <input
          id="slsk-q"
          v-model="query"
          class="slsk__input"
          type="search"
          placeholder="Search for files…"
        >
        <PvButton
          type="submit"
          :loading="searching"
        >
          Search
        </PvButton>
      </form>
      <p
        v-if="searchError"
        class="slsk__error"
      >
        {{ searchError }}
      </p>
      <p
        v-else-if="results"
        class="slsk__results-meta"
      >
        {{ results.files.length }} file(s)
        <template v-if="results.elapsedMs">
          in {{ results.elapsedMs }} ms
        </template>
        <span
          v-if="results.coalesced"
          class="slsk__coalesced"
        >(coalesced)</span>
      </p>
      <ul
        v-if="results && results.files.length"
        class="slsk__results"
      >
        <li
          v-for="f in results.files"
          :key="f.fileId"
          class="slsk__result"
        >
          <span class="slsk__result-name">{{ f.filename }}</span>
          <span
            v-if="f.username"
            class="slsk__result-peer"
          >@{{ f.username }}</span>
          <span class="pv-numeric slsk__result-size">{{ formatBytes(f.size) }}</span>
        </li>
      </ul>
    </PvPanel>

    <PvPanel title="Jobs">
      <PvState
        v-if="jobsLoading"
        state="loading"
      />
      <PvEmpty
        v-else-if="jobs.length === 0"
        title="No download jobs"
        hint="Enqueued Soulseek downloads appear here."
      />
      <ul
        v-else
        class="slsk__jobs"
      >
        <li
          v-for="j in jobs"
          :key="j.id"
          class="slsk__job"
        >
          <div class="slsk__job-head">
            <span class="slsk__job-query">{{ j.query || j.id }}</span>
            <PvBadge :tone="jobTone(j.state)">
              {{ j.state }}
            </PvBadge>
            <span
              v-if="j.fileCount"
              class="pv-numeric slsk__job-files"
            >{{ j.fileCount }} file(s)</span>
            <span
              v-if="j.bytesTotal"
              class="pv-numeric slsk__job-bytes"
            >{{ formatBytes(j.bytesTotal) }}</span>
          </div>
          <p
            v-if="j.error"
            class="slsk__job-error"
          >
            {{ j.error }}
          </p>
          <PvButton
            size="sm"
            variant="danger"
            :loading="cancelling === j.id"
            @click="cancelJob(j.id)"
          >
            Cancel
          </PvButton>
        </li>
      </ul>
    </PvPanel>

    <PvPanel title="Shares">
      <PvEmpty
        v-if="shares.length === 0"
        title="No curated shares"
        hint="Shares configured for slskd appear here."
      />
      <ul
        v-else
        class="slsk__shares"
      >
        <li
          v-for="s in shares"
          :key="s.name"
        >
          {{ s.name }}
          <span
            v-if="s.fileCount"
            class="pv-numeric slsk__share-count"
          >{{ s.fileCount }} file(s)</span>
        </li>
      </ul>
    </PvPanel>

    <PvPanel title="Watch">
      <div class="slsk__watch">
        <label class="slsk__toggle">
          <input
            type="checkbox"
            :checked="watch?.enabled ?? false"
            @change="toggleWatch"
          >
          Reconcile watch
        </label>
        <label
          class="slsk__label"
          for="slsk-interval"
        >Interval (s)</label>
        <input
          id="slsk-interval"
          v-model.number="watchInterval"
          class="slsk__input slsk__input--sm"
          type="number"
          min="10"
        >
        <PvButton
          size="sm"
          :loading="savingWatch"
          @click="saveWatch"
        >
          Save
        </PvButton>
      </div>
    </PvPanel>
  </div>
</template>

<style scoped>
.slsk {
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-4);
  max-width: 64rem;
}
.slsk__title {
  margin: 0;
  font-family: var(--pv-font-display);
  font-size: 1.5rem;
}
.slsk__health {
  display: flex;
  align-items: center;
  gap: var(--pv-space-3);
  flex-wrap: wrap;
  padding: var(--pv-space-3) var(--pv-space-4);
  border: 1px solid var(--pv-border-subtle);
  border-radius: var(--pv-radius-lg);
  background: var(--pv-bg-elevated);
}
.slsk__health-detail {
  font-size: 0.875rem;
  color: var(--pv-text-muted);
}
.slsk__warnings {
  flex-basis: 100%;
  margin: 0;
  padding-left: var(--pv-space-4);
  font-size: 0.8125rem;
  color: var(--pv-warning);
}
.slsk__message {
  margin: 0;
  font-size: 0.875rem;
  color: var(--pv-warning);
}
.slsk__settings,
.slsk__search {
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-2);
}
.slsk__search {
  flex-direction: row;
  align-items: center;
}
.slsk__label {
  font-size: 0.8125rem;
  color: var(--pv-text-muted);
}
.slsk__sr {
  position: absolute;
  width: 1px;
  height: 1px;
  overflow: hidden;
  clip: rect(0 0 0 0);
  white-space: nowrap;
}
.slsk__input {
  background: var(--pv-surface-1);
  border: 1px solid var(--pv-border-strong);
  border-radius: var(--pv-radius-sm);
  color: var(--pv-text);
  font-size: 0.875rem;
  padding: var(--pv-space-2) var(--pv-space-3);
}
.slsk__search .slsk__input {
  flex: 1;
}
.slsk__input--sm {
  width: 6rem;
}
.slsk__input:focus-visible {
  outline: 2px solid var(--pv-accent);
  outline-offset: 2px;
}
.slsk__toggle {
  display: flex;
  align-items: center;
  gap: var(--pv-space-2);
  font-size: 0.875rem;
}
.slsk__error {
  margin: var(--pv-space-3) 0 0;
  font-size: 0.875rem;
  color: var(--pv-danger);
}
.slsk__results-meta {
  margin: var(--pv-space-3) 0 0;
  font-size: 0.8125rem;
  color: var(--pv-text-muted);
}
.slsk__coalesced {
  color: var(--pv-accent);
}
.slsk__results,
.slsk__jobs,
.slsk__shares {
  list-style: none;
  margin: var(--pv-space-3) 0 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-2);
  font-size: 0.875rem;
}
.slsk__result,
.slsk__job {
  display: flex;
  align-items: center;
  gap: var(--pv-space-2);
  flex-wrap: wrap;
}
.slsk__result-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 24rem;
}
.slsk__result-peer,
.slsk__result-size {
  color: var(--pv-text-faint);
  font-size: 0.75rem;
}
.slsk__job-head {
  display: flex;
  align-items: center;
  gap: var(--pv-space-2);
  flex-wrap: wrap;
  flex: 1;
}
.slsk__job-query {
  font-weight: 500;
}
.slsk__job-files,
.slsk__job-bytes {
  color: var(--pv-text-faint);
  font-size: 0.75rem;
}
.slsk__job-error {
  flex-basis: 100%;
  margin: 0;
  font-size: 0.8125rem;
  color: var(--pv-danger);
}
.slsk__share-count {
  color: var(--pv-text-faint);
  font-size: 0.75rem;
}
.slsk__watch {
  display: flex;
  align-items: center;
  gap: var(--pv-space-3);
  flex-wrap: wrap;
}
</style>