<script setup lang="ts">
import { computed, onActivated, onMounted, ref, watch } from "vue";
import { api } from "../api/client";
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

interface SoulseekHealth {
  state: string;
  warnings?: string[];
  detail?: string;
}

interface SoulseekSettings {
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

interface SoulseekJob {
  id: string;
  state: string;
  query?: string;
  fileCount?: number;
  bytesTotal?: number;
  createdAt?: string;
  error?: string;
}

interface SoulseekShare {
  name: string;
  directory?: string;
  fileCount?: number;
}

interface SoulseekWatch {
  enabled: boolean;
  intervalSeconds: number;
  lastReconcileAt?: string;
}

const { activeView } = useAppState();
const { copiedKey, copy } = useCopy();
const isActive = computed(() => activeView.value === "soulseek");

const health = ref<SoulseekHealth | null>(null);
const settings = ref<SoulseekSettings | null>(null);
const connectionDialogOpen = ref(false);
const formBaseUrl = ref("");
const formApiKey = ref("");
const formDownloadsRoot = ref("");
const formEnabled = ref(false);
const savingSettings = ref(false);

const query = ref("");
const formatFilter = ref("Any");
const minBitrate = ref("0");

const formatFilterOptions = [
  { value: "Any", label: "Any format" },
  { value: "FLAC", label: "FLAC" },
  { value: "WAV", label: "WAV" },
  { value: "MP3", label: "MP3" },
  { value: "OPUS", label: "OPUS" },
  { value: "OGG", label: "OGG" },
  { value: "M4A", label: "M4A" },
];

const minBitrateOptions = [
  { value: "0", label: "Any bitrate" },
  { value: "320", label: "320+ kbps" },
  { value: "900", label: "Lossless (900+)" },
];
const searching = ref(false);
const searchError = ref("");
const results = ref<SearchResults | null>(null);
const selectedFileId = ref<string | null>(null);

const jobs = ref<SoulseekJob[]>([]);
const jobsLoading = ref(true);
const cancellingId = ref<string | null>(null);

const shares = ref<SoulseekShare[]>([]);
const watchCfg = ref<SoulseekWatch | null>(null);
const watchEnabled = ref(false);
const watchInterval = ref(60);
const savingWatch = ref(false);

const dockTab = ref<"jobs" | "shares" | "watch">("jobs");
const dockRef = ref<InstanceType<typeof PeDock> | null>(null);
const notice = ref("");
const errorBanner = ref("");

watch([() => jobs.value.length, () => shares.value.length], ([jobCount, shareCount]) => {
  if (jobCount > 0 || shareCount > 0) {
    dockRef.value?.expand?.();
  }
});

const isConfigured = computed(() => Boolean(settings.value?.enabled && settings.value?.apiKeyConfigured));

const healthLabel = computed(() => {
  if (!health.value) return "Checking...";
  if (!settings.value?.enabled) return "Not configured";
  return statusLabel(health.value.state);
});

const healthColor = computed(() => {
  if (!settings.value?.enabled) return "var(--text-3)";
  return statusColorVar(health.value?.state);
});

function extensionOf(f: SearchFile): string {
  if (f.extensions) return f.extensions.replace(/^\./, "").toUpperCase();
  const ext = f.filename.split(".").pop() ?? "";
  return ext.toUpperCase();
}

const filteredFiles = computed(() => {
  const list = results.value?.files ?? [];
  const minBr = Number(minBitrate.value) || 0;
  return list.filter((f) => {
    if (formatFilter.value !== "Any" && extensionOf(f) !== formatFilter.value) {
      return false;
    }
    if (minBr > 0 && (f.bitRate ?? 0) < minBr) {
      return false;
    }
    return true;
  });
});

const selectedFile = computed<SearchFile | null>(() => {
  if (!results.value) return null;
  if (selectedFileId.value) {
    const found = results.value.files.find((f) => f.fileId === selectedFileId.value);
    if (found) return found;
  }
  return filteredFiles.value[0] ?? null;
});

const showInspectorPortal = computed(() => Boolean(isActive.value && selectedFile.value));
useViewInspector(showInspectorPortal);

async function loadAll(): Promise<void> {
  jobsLoading.value = jobs.value.length === 0;
  const [hRes, sRes, jRes, shRes, wRes] = await Promise.all([
    api.GET("/api/v1/soulseek/health"),
    api.GET("/api/v1/soulseek/settings"),
    api.GET("/api/v1/soulseek/jobs"),
    api.GET("/api/v1/soulseek/shares"),
    api.GET("/api/v1/soulseek/watch"),
  ]);
  jobsLoading.value = false;

  if (hRes.response.ok && hRes.data) {
    health.value = hRes.data as unknown as SoulseekHealth;
  }
  if (sRes.response.ok && sRes.data) {
    const s = sRes.data as unknown as SoulseekSettings;
    settings.value = s;
    formBaseUrl.value = s.baseUrl ?? "";
    formDownloadsRoot.value = s.downloadsRoot ?? "";
    formEnabled.value = Boolean(s.enabled);
  }
  if (jRes.response.ok && jRes.data) {
    const jb = jRes.data as unknown as { jobs?: SoulseekJob[] };
    jobs.value = jb.jobs ?? [];
  }
  if (shRes.response.ok && shRes.data) {
    const sh = shRes.data as unknown as { shares?: SoulseekShare[] };
    shares.value = sh.shares ?? [];
  }
  if (wRes.response.ok && wRes.data) {
    const w = wRes.data as unknown as SoulseekWatch;
    watchCfg.value = w;
    watchEnabled.value = Boolean(w.enabled);
    watchInterval.value = w.intervalSeconds || 60;
  }
}

onMounted(() => {
  void loadAll();
});

onActivated(() => {
  void loadAll();
});

async function runSearch(): Promise<void> {
  const q = query.value.trim();
  if (!q || searching.value) return;
  searching.value = true;
  searchError.value = "";
  const { data, error, response } = await api.POST("/api/v1/soulseek/search", {
    body: { query: q },
  });
  searching.value = false;
  if (!response.ok || !data) {
    searchError.value = apiErrorMessage(response.status, error, `Search failed (${response.status})`);
    results.value = null;
    return;
  }
  results.value = data as unknown as SearchResults;
  selectedFileId.value = results.value.files[0]?.fileId ?? null;
}

async function saveSettings(): Promise<void> {
  savingSettings.value = true;
  errorBanner.value = "";
  notice.value = "";
  const body: { baseUrl?: string; apiKey?: string; downloadsRoot?: string; enabled?: boolean } = {
    baseUrl: formBaseUrl.value.trim(),
    downloadsRoot: formDownloadsRoot.value.trim(),
    enabled: formEnabled.value,
  };
  if (formApiKey.value.trim() !== "") {
    body.apiKey = formApiKey.value;
  }
  const { error, response } = await api.PUT("/api/v1/soulseek/settings", { body });
  savingSettings.value = false;
  if (!response.ok) {
    errorBanner.value = apiErrorMessage(response.status, error, `Save failed (${response.status})`);
    return;
  }
  formApiKey.value = "";
  connectionDialogOpen.value = false;
  notice.value = "Saved slskd connection settings.";
  await loadAll();
}

async function cancelJob(id: string): Promise<void> {
  cancellingId.value = id;
  errorBanner.value = "";
  const { error, response } = await api.POST("/api/v1/soulseek/jobs/{id}/cancel", {
    params: { path: { id } },
  });
  cancellingId.value = null;
  if (!response.ok) {
    errorBanner.value = apiErrorMessage(response.status, error, `Cancel failed (${response.status})`);
    return;
  }
  await loadAll();
}

async function saveWatch(): Promise<void> {
  savingWatch.value = true;
  errorBanner.value = "";
  notice.value = "";
  const { error, response } = await api.PUT("/api/v1/soulseek/watch", {
    body: { enabled: watchEnabled.value, intervalSeconds: Number(watchInterval.value) },
  });
  savingWatch.value = false;
  if (!response.ok) {
    errorBanner.value = apiErrorMessage(
      response.status,
      error,
      `Watch save failed (${response.status})`,
    );
    return;
  }
  notice.value = "Updated Soulseek reconcile watch settings.";
  await loadAll();
}
</script>

<template>
  <div class="slsk-root">
    <Teleport
      v-if="isActive"
      to="#pe-toolbar-controls"
    >
      <span
        :class="health?.state ? statusTagClass(health.state) : 'pe-tag'"
        :title="health?.detail || ''"
      >
        <span
          class="pe-status-sq"
          :style="{ background: healthColor }"
        />
        <span>slskd: {{ healthLabel }}</span>
      </span>
      <button
        type="button"
        class="pe-btn-secondary pe-btn-sm"
        @click="connectionDialogOpen = true"
      >
        <PeIcon
          name="sliders"
          :size="13"
        />
        <span>Connection</span>
      </button>
      <button
        type="button"
        class="pe-btn-secondary pe-btn-sm"
        @click="loadAll"
      >
        <PeIcon
          name="refresh"
          :size="13"
        />
        <span>Refresh</span>
      </button>
    </Teleport>

    <!-- Search & filter strip -->
    <form
      class="slsk-filter-bar"
      @submit.prevent="runSearch"
    >
      <div class="pe-search-wrap slsk-query-input">
        <PeIcon
          name="search"
          :size="14"
          class="pe-search-icon"
        />
        <input
          v-model="query"
          class="pe-input"
          type="text"
          placeholder="Search Soulseek..."
          aria-label="Search Soulseek"
        >
        <button
          v-if="query"
          type="button"
          class="pe-search-clear"
          aria-label="Clear query"
          @click="query = ''"
        >
          <PeIcon
            name="close"
            :size="12"
          />
        </button>
      </div>
      <button
        type="submit"
        class="pe-btn-primary"
        :disabled="!query.trim() || searching"
      >
        <PeIcon
          name="search"
          :size="14"
        />
        <span>{{ searching ? "Searching..." : "Search" }}</span>
      </button>
      <div style="width: 132px">
        <PeSelect
          v-model="formatFilter"
          :options="formatFilterOptions"
          aria-label="Filter by format"
        />
      </div>
      <div style="width: 156px">
        <PeSelect
          v-model="minBitrate"
          :options="minBitrateOptions"
          aria-label="Minimum bitrate"
        />
      </div>
      <span
        v-if="results"
        class="pe-tabular slsk-meta-note"
      >
        {{ filteredFiles.length }} of {{ results.files.length }} files
        <template v-if="results.elapsedMs"> ({{ results.elapsedMs }} ms)</template>
        <template v-if="results.coalesced"> coalesced</template>
      </span>
    </form>

    <div
      v-if="errorBanner || searchError || notice"
      :class="['slsk-strip', { 'slsk-strip--err': Boolean(errorBanner || searchError) }]"
      role="status"
    >
      <span class="slsk-strip-msg">
        <PeIcon
          :name="errorBanner || searchError ? 'alert' : 'check'"
          :size="13"
        />
        <span>{{ errorBanner || searchError || notice }}</span>
      </span>
      <button
        type="button"
        class="pe-btn-ghost pe-btn-xs"
        @click="errorBanner = ''; searchError = ''; notice = ''"
      >
        <PeIcon
          name="close"
          :size="12"
        />
        <span>Dismiss</span>
      </button>
    </div>

    <!-- Search Results Table -->
    <div class="slsk-results-pane">
      <PeEmpty
        v-if="!results"
        icon="soulseek"
        :title="isConfigured ? 'Search Soulseek via slskd' : 'Connect an external slskd instance'"
        :hint="
          isConfigured
            ? 'Enter a track, artist, or album query above to browse peer results. Direct transfer queueing from search is available via the tansu soulseek CLI.'
            : 'Configure your slskd URL and API key to search peers, monitor transfers, and reconcile shares.'
        "
      >
        <template
          v-if="!isConfigured"
          #actions
        >
          <button
            type="button"
            class="pe-btn-primary"
            @click="connectionDialogOpen = true"
          >
            <PeIcon
              name="sliders"
              :size="14"
            />
            <span>Configure slskd</span>
          </button>
        </template>
      </PeEmpty>
      <PeEmpty
        v-else-if="filteredFiles.length === 0"
        icon="search"
        title="No matching files"
        hint="Try widening your query or clearing format and bitrate filters."
      />
      <table
        v-else
        class="pe-table"
      >
        <thead>
          <tr>
            <th>Filename</th>
            <th style="width: 140px">
              User
            </th>
            <th
              class="pe-num-col"
              style="width: 108px"
            >
              Size
            </th>
            <th style="width: 82px">
              Format
            </th>
            <th
              class="pe-num-col"
              style="width: 100px"
            >
              Bitrate
            </th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="f in filteredFiles"
            :key="f.fileId"
            :class="['slsk-row', { 'pe-row-selected': selectedFile?.fileId === f.fileId }]"
            tabindex="0"
            @click="selectedFileId = f.fileId"
            @keydown.enter.self="selectedFileId = f.fileId"
            @keydown.space.prevent.self="selectedFileId = f.fileId"
          >
            <td class="pe-mono slsk-cell-file pe-truncate">
              {{ f.filename }}
            </td>
            <td>{{ f.username || "—" }}</td>
            <td
              class="pe-num-col"
              :title="`${f.size.toLocaleString()} bytes`"
            >
              {{ formatBytes(f.size) }}
            </td>
            <td class="slsk-muted">
              {{ extensionOf(f) || "—" }}
            </td>
            <td class="pe-num-col slsk-muted">
              {{ f.bitRate ? `${f.bitRate} kbps` : "—" }}
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- Resizable Docked Bottom Tabbed Pane: Jobs / Curated Shares / Reconcile Watch -->
    <PeDock
      ref="dockRef"
      storage-key="pe.dock.soulseek"
      :default-height="260"
      :initial-collapsed="true"
    >
      <template #tabs>
        <button
          type="button"
          :class="['pe-tab', { 'pe-tab-active': dockTab === 'jobs' }]"
          @click="dockTab = 'jobs'"
        >
          <PeIcon
            name="jobs"
            :size="13"
          />
          <span>Jobs</span>
          <span class="pe-tab-count">{{ jobs.length }}</span>
        </button>
        <button
          type="button"
          :class="['pe-tab', { 'pe-tab-active': dockTab === 'shares' }]"
          @click="dockTab = 'shares'"
        >
          <PeIcon
            name="folder"
            :size="13"
          />
          <span>Curated shares</span>
          <span class="pe-tab-count">{{ shares.length }}</span>
        </button>
        <button
          type="button"
          :class="['pe-tab', { 'pe-tab-active': dockTab === 'watch' }]"
          @click="dockTab = 'watch'"
        >
          <PeIcon
            name="watches"
            :size="13"
          />
          <span>Reconcile watch</span>
        </button>
      </template>

      <template v-if="dockTab === 'jobs'">
        <PeState
          v-if="jobsLoading"
          state="loading"
          message="Loading Soulseek jobs..."
        />
        <div
          v-else-if="jobs.length === 0"
          class="slsk-dock-empty"
        >
          No durable Soulseek download jobs recorded.
        </div>
        <table
          v-else
          class="pe-table"
        >
          <thead>
            <tr>
              <th style="width: 150px">
                Job ID
              </th>
              <th>Query</th>
              <th
                class="pe-num-col"
                style="width: 72px"
              >
                Files
              </th>
              <th
                class="pe-num-col"
                style="width: 96px"
              >
                Size
              </th>
              <th style="width: 108px">
                State
              </th>
              <th
                class="pe-num-col"
                style="width: 148px"
              >
                Created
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
              v-for="j in jobs"
              :key="j.id"
            >
              <td class="pe-mono slsk-muted pe-truncate">
                {{ j.id }}
              </td>
              <td class="pe-truncate">
                {{ j.query || "—" }}
              </td>
              <td class="pe-num-col">
                {{ j.fileCount ?? 0 }}
              </td>
              <td class="pe-num-col">
                {{ formatBytes(j.bytesTotal) }}
              </td>
              <td>
                <span
                  class="pe-status-inline"
                  :style="{ color: statusColorVar(j.state) }"
                >
                  <span
                    class="pe-status-sq"
                    :style="{ background: statusColorVar(j.state) }"
                  />
                  <span>{{ statusLabel(j.state) }}</span>
                </span>
              </td>
              <td class="pe-num-col slsk-muted">
                {{ formatTimestamp(j.createdAt) }}
              </td>
              <td class="pe-num-col">
                <button
                  type="button"
                  class="pe-btn-destructive pe-btn-xs"
                  :disabled="cancellingId === j.id"
                  @click="cancelJob(j.id)"
                >
                  <PeIcon
                    name="ban"
                    :size="11"
                  />
                  <span>Cancel</span>
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </template>

      <template v-else-if="dockTab === 'shares'">
        <div
          v-if="shares.length === 0"
          class="slsk-dock-empty"
        >
          No curated Soulseek shares configured.
        </div>
        <table
          v-else
          class="pe-table"
        >
          <thead>
            <tr>
              <th>Alias folder</th>
              <th>Rule ID</th>
              <th
                class="pe-num-col"
                style="width: 90px"
              >
                Files
              </th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="sh in shares"
              :key="sh.name + (sh.directory ?? '')"
            >
              <td style="font-weight: 500">
                {{ sh.name }}
              </td>
              <td class="pe-mono slsk-muted">
                {{ sh.directory || "—" }}
              </td>
              <td class="pe-num-col">
                {{ sh.fileCount ?? 0 }}
              </td>
            </tr>
          </tbody>
        </table>
      </template>

      <div
        v-else
        class="slsk-watch-pad"
      >
        <div class="slsk-watch-row">
          <label class="pe-switch-row">
            <input
              v-model="watchEnabled"
              type="checkbox"
              role="switch"
              class="pe-switch"
            >
            <span>Enable reconcile watch</span>
          </label>
          <div class="slsk-watch-interval">
            <label
              class="pe-label"
              for="slsk-interval"
              style="margin: 0"
            >Interval (seconds)</label>
            <input
              id="slsk-interval"
              v-model.number="watchInterval"
              class="pe-input pe-input-sm pe-tabular"
              style="width: 88px"
              type="number"
              min="10"
            >
          </div>
          <button
            type="button"
            class="pe-btn-primary pe-btn-sm"
            :disabled="savingWatch"
            @click="saveWatch"
          >
            <PeIcon
              name="save"
              :size="13"
            />
            <span>{{ savingWatch ? "Saving..." : "Save" }}</span>
          </button>
        </div>
        <div
          v-if="watchCfg?.lastReconcileAt"
          class="slsk-muted pe-tabular"
          style="font-size: 12px; margin-top: 10px"
        >
          Last reconcile: {{ formatTimestamp(watchCfg.lastReconcileAt) }}
        </div>
      </div>
    </PeDock>

    <!-- Contextual Right Inspector (only when a search result is selected) -->
    <Teleport
      v-if="showInspectorPortal && selectedFile"
      to="#pe-inspector-content"
    >
      <div class="pe-insp-body">
        <div class="pe-insp-header">
          <span class="pe-insp-header-title">
            <PeIcon
              name="audio"
              :size="14"
            />
            <span>Selected file</span>
          </span>
        </div>
        <div
          class="pe-kv-grid"
          style="margin-bottom: 12px"
        >
          <span class="pe-kv-k">User</span>
          <span class="pe-kv-v">{{ selectedFile.username || "—" }}</span>
          <span class="pe-kv-k">Size</span>
          <span class="pe-kv-v pe-tabular">{{ formatBytes(selectedFile.size) }}</span>
          <span class="pe-kv-k">Format</span>
          <span class="pe-kv-v">{{ extensionOf(selectedFile) || "—" }}</span>
          <span class="pe-kv-k">Bitrate</span>
          <span class="pe-kv-v pe-tabular">
            {{ selectedFile.bitRate ? `${selectedFile.bitRate} kbps` : "—" }}
          </span>
        </div>
        <div class="pe-label-row">
          <span
            class="pe-label"
            style="margin: 0"
          >Remote path</span>
          <button
            type="button"
            :class="['pe-btn-ghost pe-btn-copy', { 'pe-btn-copy--done': copiedKey === 'slsk-path' }]"
            @click="copy('slsk-path', selectedFile.filename)"
          >
            <PeIcon
              :name="copiedKey === 'slsk-path' ? 'check' : 'copy'"
              :size="11"
            />
            <span>{{ copiedKey === "slsk-path" ? "Copied" : "Copy" }}</span>
          </button>
        </div>
        <div class="pe-mono-box">
          {{ selectedFile.filename }}
        </div>
      </div>
    </Teleport>

    <!-- slskd Connection Dialog (keeps setup accessible on every screen size) -->
    <PeDialog v-model:open="connectionDialogOpen">
      <template #title>
        slskd connection
      </template>
      <template #description>
        Configure the external slskd instance used for Soulseek search and transfer reconciliation.
      </template>

      <div
        v-if="health?.detail"
        class="pe-mono-box"
        :style="{ color: healthColor }"
      >
        {{ health.detail }}
      </div>

      <form
        id="slsk-conn-form"
        class="pe-form-stack"
        @submit.prevent="saveSettings"
      >
        <div>
          <label
            class="pe-label"
            for="slsk-base-url"
          >Base URL</label>
          <input
            id="slsk-base-url"
            v-model="formBaseUrl"
            class="pe-input pe-mono"
            type="url"
            placeholder="http://127.0.0.1:5030"
          >
        </div>
        <div>
          <label
            class="pe-label"
            for="slsk-api-key"
          >API key (write-only)</label>
          <input
            id="slsk-api-key"
            v-model="formApiKey"
            class="pe-input pe-mono"
            type="password"
            autocomplete="off"
            :placeholder="settings?.apiKeyConfigured ? 'Stored (type to replace)' : 'Not configured'"
          >
        </div>
        <div>
          <label
            class="pe-label"
            for="slsk-dl-root"
          >slskd downloads root</label>
          <input
            id="slsk-dl-root"
            v-model="formDownloadsRoot"
            class="pe-input pe-mono"
            type="text"
            placeholder="/downloads"
          >
        </div>
        <label class="pe-switch-row">
          <input
            v-model="formEnabled"
            type="checkbox"
            role="switch"
            class="pe-switch"
          >
          <span :class="['pe-switch-label', { 'pe-switch-label--on': formEnabled }]">
            {{ formEnabled ? "Enabled" : "Disabled" }}
          </span>
        </label>
      </form>

      <div
        v-if="health?.warnings?.length"
        class="slsk-warn-block"
      >
        <div class="pe-label">
          Warnings
        </div>
        <div
          v-for="(w, idx) in health.warnings"
          :key="idx"
          class="slsk-warn-line"
        >
          {{ w }}
        </div>
      </div>

      <template #actions>
        <button
          type="button"
          class="pe-btn-secondary pe-btn-sm"
          @click="connectionDialogOpen = false"
        >
          Cancel
        </button>
        <button
          type="submit"
          form="slsk-conn-form"
          class="pe-btn-primary pe-btn-sm"
          :disabled="savingSettings"
        >
          <PeIcon
            name="save"
            :size="13"
          />
          <span>{{ savingSettings ? "Saving..." : "Save connection" }}</span>
        </button>
      </template>
    </PeDialog>
  </div>
</template>

<style scoped>
.slsk-root {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
}

.slsk-health-bar {
  font-size: 13px;
}

.slsk-filter-bar {
  padding: 14px 20px;
  border-bottom: 1px solid var(--hairline);
  background: var(--bg-surface);
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  align-items: center;
  flex-shrink: 0;
}

.slsk-query-input {
  width: 300px;
  max-width: 100%;
}

.slsk-meta-note {
  font-size: 13px;
  color: var(--text-2);
  margin-left: auto;
}

.slsk-strip {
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

.slsk-strip-msg {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

.slsk-strip--err {
  border-left-color: var(--err);
  color: var(--err);
}

.slsk-results-pane {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
}

.slsk-row {
  cursor: pointer;
}

.slsk-cell-file {
  max-width: 380px;
}

.slsk-muted {
  color: var(--text-2);
}

.slsk-dock-empty {
  padding: 18px 20px;
  font-size: 13px;
  color: var(--text-3);
}

.slsk-watch-pad {
  padding: 18px 20px;
}

.slsk-watch-row {
  display: flex;
  align-items: center;
  gap: 16px;
  flex-wrap: wrap;
}

.slsk-watch-interval {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

.slsk-warn-block {
  padding-top: 8px;
  border-top: 1px solid var(--hairline);
}

.slsk-warn-line {
  font-size: 12px;
  color: var(--warn);
  margin-bottom: 4px;
}
</style>
