<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { api } from "../api/client";
import PeIcon from "../components/PeIcon.vue";
import PeSelect from "../components/PeSelect.vue";
import PeState from "../components/PeState.vue";
import { useAppState, useViewInspector } from "../composables/useAppState";
import { apiErrorMessage } from "../composables/useFormat";

useViewInspector();

interface SettingsDTO {
  quality: "best" | "1080" | "720" | "480";
  concurrency: number;
  maxItems?: number;
  proxyUrl?: string;
  writeSubs?: boolean;
  subLangs?: string;
  retryAttempts?: number;
  timeoutSeconds?: number;
  speedLimitBytesPerSec?: number;
  audioOnly?: boolean;
  outputLayout?: "" | "flat" | "site" | "creator" | "date";
  autoInstall?: boolean;
  cookiesFile?: string;
  databaseUrlConfigured?: boolean;
}

const { theme, density, setView } = useAppState();

const loading = ref(true);
const loadError = ref("");
const saving = ref(false);
const notice = ref("");
const errorDetail = ref("");

// Typed editable fields backed by GET/PATCH /api/v1/settings
const quality = ref<SettingsDTO["quality"]>("best");
const outputLayout = ref<NonNullable<SettingsDTO["outputLayout"]>>("");
const maxItems = ref("");
const audioOnly = ref(false);
const writeSubs = ref(false);
const subLangs = ref("");
const concurrency = ref("1");
const speedLimit = ref("");
const retryAttempts = ref("");
const timeoutSeconds = ref("");
const proxyUrl = ref("");

// Read-only server facts
const cookiesFileHandle = ref("");
const databaseUrlConfigured = ref(false);
const slskdBaseUrl = ref("");
const slskdEnabled = ref(false);
const savedSnapshot = ref("");

const qualityOptions: { value: SettingsDTO["quality"]; label: string }[] = [
  { value: "best", label: "Best available" },
  { value: "1080", label: "1080p" },
  { value: "720", label: "720p" },
  { value: "480", label: "480p" },
];

const layoutOptions: { value: NonNullable<SettingsDTO["outputLayout"]>; label: string }[] = [
  { value: "", label: "Default" },
  { value: "flat", label: "Flat" },
  { value: "site", label: "By site" },
  { value: "creator", label: "By creator" },
  { value: "date", label: "By date" },
];

function currentSnapshot(): string {
  return JSON.stringify([
    quality.value,
    outputLayout.value,
    maxItems.value,
    audioOnly.value,
    writeSubs.value,
    subLangs.value,
    concurrency.value,
    speedLimit.value,
    retryAttempts.value,
    timeoutSeconds.value,
    proxyUrl.value,
  ]);
}

const isDirty = computed(() => savedSnapshot.value !== "" && currentSnapshot() !== savedSnapshot.value);

function applyDto(s: SettingsDTO): void {
  quality.value = s.quality || "best";
  outputLayout.value = s.outputLayout ?? "";
  maxItems.value = s.maxItems !== undefined && s.maxItems > 0 ? String(s.maxItems) : "";
  audioOnly.value = Boolean(s.audioOnly);
  writeSubs.value = Boolean(s.writeSubs);
  subLangs.value = s.subLangs ?? "";
  concurrency.value = String(s.concurrency ?? 1);
  speedLimit.value =
    s.speedLimitBytesPerSec !== undefined && s.speedLimitBytesPerSec > 0
      ? String(s.speedLimitBytesPerSec)
      : "";
  retryAttempts.value = s.retryAttempts !== undefined ? String(s.retryAttempts) : "";
  timeoutSeconds.value = s.timeoutSeconds !== undefined ? String(s.timeoutSeconds) : "";
  proxyUrl.value = s.proxyUrl ?? "";
  cookiesFileHandle.value = s.cookiesFile ?? "";
  databaseUrlConfigured.value = Boolean(s.databaseUrlConfigured);
  savedSnapshot.value = currentSnapshot();
}

async function load(): Promise<void> {
  loading.value = true;
  loadError.value = "";
  const [setRes, slskRes] = await Promise.all([
    api.GET("/api/v1/settings"),
    api.GET("/api/v1/soulseek/settings"),
  ]);
  loading.value = false;
  if (!setRes.response.ok || !setRes.data) {
    loadError.value = apiErrorMessage(
      setRes.response.status,
      setRes.error,
      `Could not load settings (${setRes.response.status})`,
    );
    return;
  }
  applyDto(setRes.data as unknown as SettingsDTO);
  if (slskRes.response.ok && slskRes.data) {
    const sl = slskRes.data as unknown as { baseUrl?: string; enabled?: boolean };
    slskdBaseUrl.value = sl.baseUrl ?? "";
    slskdEnabled.value = Boolean(sl.enabled);
  }
}

onMounted(() => {
  void load();
});

function parseOptionalInt(raw: string): number | undefined {
  const t = raw.trim();
  if (t === "") return undefined;
  const n = Number(t);
  return Number.isFinite(n) ? Math.floor(n) : undefined;
}

async function save(): Promise<void> {
  saving.value = true;
  notice.value = "";
  errorDetail.value = "";

  const body: Record<string, unknown> = {
    quality: quality.value,
    outputLayout: outputLayout.value,
    audioOnly: audioOnly.value,
    writeSubs: writeSubs.value,
    proxyUrl: proxyUrl.value.trim(),
    subLangs: subLangs.value.trim(),
  };

  const c = parseOptionalInt(concurrency.value);
  if (c !== undefined) body.concurrency = c;
  const mi = parseOptionalInt(maxItems.value);
  if (mi !== undefined) body.maxItems = mi;
  const sl = parseOptionalInt(speedLimit.value);
  body.speedLimitBytesPerSec = sl ?? 0;
  const ra = parseOptionalInt(retryAttempts.value);
  if (ra !== undefined) body.retryAttempts = ra;
  const ts = parseOptionalInt(timeoutSeconds.value);
  if (ts !== undefined) body.timeoutSeconds = ts;

  const { data, error, response } = await api.PATCH("/api/v1/settings", { body });
  saving.value = false;
  if (!response.ok || !data) {
    errorDetail.value = apiErrorMessage(
      response.status,
      error,
      `Save failed (${response.status})`,
    );
    return;
  }
  applyDto(data as unknown as SettingsDTO);
  notice.value = "Settings updated.";
}
</script>

<template>
  <div class="set-root">
    <Teleport to="#pe-toolbar-controls">
      <button
        type="button"
        class="pe-btn-primary pe-btn-sm"
        :disabled="loading || saving"
        @click="save"
      >
        <PeIcon
          name="save"
          :size="13"
        />
        <span>{{ saving ? "Saving..." : "Save settings" }}</span>
      </button>
      <button
        type="button"
        class="pe-btn-secondary pe-btn-sm"
        :disabled="loading || saving"
        @click="load"
      >
        <PeIcon
          name="refresh"
          :size="13"
        />
        <span>Reload</span>
      </button>
      <span
        v-if="isDirty && !notice && !errorDetail"
        class="pe-status-inline set-dirty-note"
      >
        <span
          class="pe-status-sq"
          style="background: var(--warn)"
        />
        <span>Unsaved changes</span>
      </span>
      <span
        v-if="notice"
        class="pe-status-inline"
        style="color: var(--ok); font-size: 12px"
        role="status"
      >
        <PeIcon
          name="check"
          :size="13"
        />
        <span>{{ notice }}</span>
      </span>
      <span
        v-if="errorDetail"
        class="pe-status-inline"
        style="color: var(--err); font-size: 12px"
        role="alert"
      >
        <PeIcon
          name="alert"
          :size="13"
        />
        <span>{{ errorDetail }}</span>
      </span>
    </Teleport>

    <div class="set-scroll">
      <PeState
        v-if="loadError"
        state="error"
        :message="loadError"
        @retry="load"
      />
      <PeState
        v-else-if="loading"
        state="loading"
        message="Loading settings..."
      />

      <div
        v-else
        class="set-container"
      >
        <!-- Group 1: Capture and output -->
        <section class="set-group">
          <div class="set-group-title">
            <PeIcon
              name="capture"
              :size="14"
              class="set-group-icon"
            />
            <span>Capture and output</span>
          </div>

          <div class="set-row">
            <div>
              <div class="set-row-label">
                Default quality
              </div>
              <div class="set-row-desc">
                Target video quality preset when not overridden per capture
              </div>
            </div>
            <div class="set-ctrl-md">
              <PeSelect
                v-model="quality"
                :options="qualityOptions"
                aria-label="Default quality"
              />
            </div>
          </div>

          <div class="set-row">
            <div>
              <div class="set-row-label">
                Output layout
              </div>
              <div class="set-row-desc">
                Subdirectory organization inside the configured download root
              </div>
            </div>
            <div class="set-ctrl-md">
              <PeSelect
                v-model="outputLayout"
                :options="layoutOptions"
                aria-label="Output layout"
              />
            </div>
          </div>

          <div class="set-row">
            <div>
              <div class="set-row-label">
                Max items per source
              </div>
              <div class="set-row-desc">
                Item ceiling for playlist or profile captures (blank for default)
              </div>
            </div>
            <input
              v-model="maxItems"
              class="pe-input pe-tabular set-ctrl-sm"
              type="number"
              min="1"
              placeholder="default"
              aria-label="Max items"
            >
          </div>

          <div class="set-row">
            <div>
              <div class="set-row-label">
                Audio only
              </div>
              <div class="set-row-desc">
                Extract audio stream only by default
              </div>
            </div>
            <label class="pe-switch-row">
              <input
                v-model="audioOnly"
                type="checkbox"
                role="switch"
                class="pe-switch"
              >
              <span :class="['pe-switch-label', { 'pe-switch-label--on': audioOnly }]">
                {{ audioOnly ? "Enabled" : "Disabled" }}
              </span>
            </label>
          </div>

          <div class="set-row">
            <div>
              <div class="set-row-label">
                Write subtitles
              </div>
              <div class="set-row-desc">
                Download available subtitle tracks alongside media
              </div>
            </div>
            <label class="pe-switch-row">
              <input
                v-model="writeSubs"
                type="checkbox"
                role="switch"
                class="pe-switch"
              >
              <span :class="['pe-switch-label', { 'pe-switch-label--on': writeSubs }]">
                {{ writeSubs ? "Enabled" : "Disabled" }}
              </span>
            </label>
          </div>

          <div class="set-row">
            <div>
              <div class="set-row-label">
                Subtitle languages
              </div>
              <div class="set-row-desc">
                Comma-separated ISO language codes (e.g. en,de)
              </div>
            </div>
            <input
              v-model="subLangs"
              class="pe-input pe-mono set-ctrl-lg"
              type="text"
              placeholder="en,de"
              aria-label="Subtitle languages"
            >
          </div>
        </section>

        <!-- Group 2: Network and rate limits -->
        <section class="set-group">
          <div class="set-group-title">
            <PeIcon
              name="globe"
              :size="14"
              class="set-group-icon"
            />
            <span>Network and rate limits</span>
          </div>

          <div class="set-row">
            <div>
              <div class="set-row-label">
                Max concurrency
              </div>
              <div class="set-row-desc">
                Parallel download workers (minimum 1)
              </div>
            </div>
            <input
              v-model="concurrency"
              class="pe-input pe-tabular set-ctrl-sm"
              type="number"
              min="1"
              aria-label="Concurrency"
            >
          </div>

          <div class="set-row">
            <div>
              <div class="set-row-label">
                Speed limit (bytes/sec)
              </div>
              <div class="set-row-desc">
                Per-worker throughput ceiling in bytes per second (0 for unlimited)
              </div>
            </div>
            <input
              v-model="speedLimit"
              class="pe-input pe-tabular set-ctrl-md"
              type="number"
              min="0"
              placeholder="0 (unlimited)"
              aria-label="Speed limit"
            >
          </div>

          <div class="set-row">
            <div>
              <div class="set-row-label">
                Retry attempts
              </div>
              <div class="set-row-desc">
                Retries on transient extractor or network failures
              </div>
            </div>
            <input
              v-model="retryAttempts"
              class="pe-input pe-tabular set-ctrl-sm"
              type="number"
              min="0"
              aria-label="Retry attempts"
            >
          </div>

          <div class="set-row">
            <div>
              <div class="set-row-label">
                Timeout (seconds)
              </div>
              <div class="set-row-desc">
                Request timeout budget in seconds (0 for default)
              </div>
            </div>
            <input
              v-model="timeoutSeconds"
              class="pe-input pe-tabular set-ctrl-sm"
              type="number"
              min="0"
              aria-label="Timeout seconds"
            >
          </div>

          <div class="set-row">
            <div>
              <div class="set-row-label">
                Proxy URL
              </div>
              <div class="set-row-desc">
                Optional HTTP/SOCKS proxy passed to extractors
              </div>
            </div>
            <input
              v-model="proxyUrl"
              class="pe-input pe-mono set-ctrl-lg"
              type="text"
              placeholder="none"
              aria-label="Proxy URL"
            >
          </div>
        </section>

        <!-- Group 3: Integrations and server bindings (read-only) -->
        <section class="set-group">
          <div class="set-group-title">
            <PeIcon
              name="database"
              :size="14"
              class="set-group-icon"
            />
            <span>Integrations and server state</span>
          </div>

          <div class="set-row">
            <div>
              <div class="set-row-label">
                slskd bridge URL
              </div>
              <div class="set-row-desc">
                Configured Soulseek daemon endpoint (managed in Soulseek view)
              </div>
            </div>
            <div class="set-readonly-ctrl">
              <span class="pe-mono set-muted">{{ slskdBaseUrl || "Not configured" }}</span>
              <button
                type="button"
                class="pe-btn-secondary pe-btn-sm"
                @click="setView('soulseek')"
              >
                <PeIcon
                  name="external"
                  :size="13"
                />
                <span>Configure</span>
              </button>
            </div>
          </div>

          <div class="set-row">
            <div>
              <div class="set-row-label">
                Cookie jar
              </div>
              <div class="set-row-desc">
                Opaque handle for the server --cookies file or directory (raw host path redacted)
              </div>
            </div>
            <div class="set-readonly-ctrl">
              <span class="pe-mono set-muted">{{ cookiesFileHandle || "Not configured" }}</span>
              <button
                type="button"
                class="pe-btn-secondary pe-btn-sm"
                @click="setView('cookies')"
              >
                <PeIcon
                  name="external"
                  :size="13"
                />
                <span>Manage</span>
              </button>
            </div>
          </div>

          <div class="set-row">
            <div>
              <div class="set-row-label">
                PostgreSQL catalog
              </div>
              <div class="set-row-desc">
                TANSU_DATABASE_URL enables full-text vault search
              </div>
            </div>
            <span
              class="pe-status-inline"
              :style="{ color: databaseUrlConfigured ? 'var(--ok)' : 'var(--text-2)' }"
            >
              <span
                class="pe-status-sq"
                :style="{ background: databaseUrlConfigured ? 'var(--ok)' : 'var(--text-3)' }"
              />
              <span>{{ databaseUrlConfigured ? "Configured" : "Not configured (manifest scan fallback)" }}</span>
            </span>
          </div>
        </section>

        <!-- Group 4: Appearance (client-local) -->
        <section class="set-group">
          <div class="set-group-title">
            <PeIcon
              name="sliders"
              :size="14"
              class="set-group-icon"
            />
            <span>Appearance</span>
          </div>

          <div class="set-row">
            <div>
              <div class="set-row-label">
                Color theme
              </div>
              <div class="set-row-desc">
                Matte Graphite dark workstation or Light Desktop
              </div>
            </div>
            <div
              class="pe-seg-group set-seg"
              role="group"
              aria-label="Color theme"
            >
              <button
                type="button"
                :class="['pe-seg-btn', { 'pe-seg-btn--active': theme === 'graphite' }]"
                @click="theme = 'graphite'"
              >
                <PeIcon
                  name="moon"
                  :size="12"
                />
                <span>Matte Graphite</span>
              </button>
              <button
                type="button"
                :class="['pe-seg-btn', { 'pe-seg-btn--active': theme === 'light' }]"
                @click="theme = 'light'"
              >
                <PeIcon
                  name="sun"
                  :size="12"
                />
                <span>Light Desktop</span>
              </button>
            </div>
          </div>

          <div class="set-row">
            <div>
              <div class="set-row-label">
                Default table density
              </div>
              <div class="set-row-desc">
                Compact (28px rows) or Comfortable (38px rows)
              </div>
            </div>
            <div
              class="pe-seg-group set-seg"
              role="group"
              aria-label="Default table density"
            >
              <button
                type="button"
                :class="['pe-seg-btn', { 'pe-seg-btn--active': density === 'compact' }]"
                @click="density = 'compact'"
              >
                <PeIcon
                  name="rows-compact"
                  :size="12"
                />
                <span>Compact (28px)</span>
              </button>
              <button
                type="button"
                :class="['pe-seg-btn', { 'pe-seg-btn--active': density === 'comfortable' }]"
                @click="density = 'comfortable'"
              >
                <PeIcon
                  name="rows-comfortable"
                  :size="12"
                />
                <span>Comfortable (38px)</span>
              </button>
            </div>
          </div>
        </section>
      </div>
    </div>

    <Teleport to="#pe-inspector-content">
      <div class="pe-insp-body">
        <div class="pe-insp-header">
          <span class="pe-insp-header-title">
            <PeIcon
              name="settings"
              :size="14"
            />
            <span>Configuration scope</span>
          </span>
        </div>
        <div
          class="pe-kv-grid"
          style="margin-bottom: 14px"
        >
          <span class="pe-kv-k">API route</span>
          <span class="pe-kv-v pe-mono">PATCH /api/v1/settings</span>
          <span class="pe-kv-k">Persistence</span>
          <span class="pe-kv-v">In-memory runtime</span>
          <span class="pe-kv-k">slskd</span>
          <span
            class="pe-kv-v"
            :style="{ color: slskdEnabled ? 'var(--ok)' : 'var(--text-3)' }"
          >{{ slskdEnabled ? "Enabled" : "Disabled" }}</span>
          <span class="pe-kv-k">UI theme</span>
          <span class="pe-kv-v">{{ theme === "graphite" ? "Matte Graphite" : "Light Desktop" }}</span>
          <span class="pe-kv-k">Row density</span>
          <span class="pe-kv-v">{{ density === "compact" ? "Compact (28px)" : "Comfortable (38px)" }}</span>
        </div>
        <p class="set-insp-note">
          Server paths (--output, --vault, --cookies file/directory) are fixed at startup by tansu serve flags and redacted from HTTP responses.
        </p>
      </div>
    </Teleport>
  </div>
</template>

<style scoped>
.set-root {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
}

.set-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 16px 24px;
}

.set-container {
  max-width: 820px;
}

.set-group {
  margin-bottom: 24px;
}

.set-group-title {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13.5px;
  font-weight: 600;
  color: var(--text-1);
  padding-bottom: 9px;
  border-bottom: 1px solid var(--hairline);
}

.set-group-icon {
  color: var(--text-3);
}

.set-dirty-note {
  font-size: 12px;
  color: var(--warn);
}

.set-seg {
  height: 32px;
}

.set-seg .pe-seg-btn {
  height: 26px;
  padding: 0 10px;
}

.set-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 12px 0;
  border-bottom: 1px solid var(--hairline);
  gap: 16px;
}

.set-row-label {
  font-weight: 500;
  color: var(--text-1);
}

.set-row-desc {
  font-size: 12px;
  color: var(--text-2);
  margin-top: 2px;
}

.set-ctrl-sm {
  width: 96px;
  flex-shrink: 0;
}

.set-ctrl-md {
  width: 180px;
  flex-shrink: 0;
}

.set-ctrl-lg {
  width: 280px;
  flex-shrink: 0;
}

.set-readonly-ctrl {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-shrink: 0;
}

.set-muted {
  color: var(--text-2);
}

.set-insp-note {
  margin: 0;
  font-size: 12px;
  color: var(--text-3);
  line-height: 1.5;
}

@media (max-width: 720px) {
  .set-row {
    flex-direction: column;
    align-items: flex-start;
  }

  .set-ctrl-sm,
  .set-ctrl-md,
  .set-ctrl-lg {
    width: 100%;
  }
}
</style>
