<script setup lang="ts">
import { computed, onActivated, onMounted, ref } from "vue";
import { api } from "../api/client";
import PeIcon from "../components/PeIcon.vue";
import PeSelect from "../components/PeSelect.vue";
import PeState from "../components/PeState.vue";
import { useAppState } from "../composables/useAppState";
import { apiErrorMessage, statusColorVar, statusLabel } from "../composables/useFormat";
import CookiesView from "./CookiesView.vue";
import SystemView from "./SystemView.vue";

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

interface SoulseekSettings {
  baseUrl: string;
  apiKeyConfigured: boolean;
  downloadsRoot?: string;
  enabled: boolean;
}

interface SoulseekHealth {
  state: string;
  warnings?: string[];
  detail?: string;
}

const { activeView, settingsTab, theme, density, setSettingsTab } = useAppState();
const isActive = computed(() => activeView.value === "settings");

// General settings state
const loading = ref(true);
const loadError = ref("");
const saving = ref(false);
const notice = ref("");
const errorDetail = ref("");

const quality = ref<SettingsDTO["quality"]>("best");
const outputLayout = ref<NonNullable<SettingsDTO["outputLayout"]>>("");
const maxItems = ref("");
const audioOnly = ref(false);
const writeSubs = ref(false);
const subLangs = ref("");
const concurrency = ref("1");
const speedLimitValue = ref("");
const speedLimitUnit = ref<"mb" | "kb">("mb");
const retryAttempts = ref("");
const timeoutSeconds = ref("");
const proxyUrl = ref("");

const cookiesFileHandle = ref("");
const databaseUrlConfigured = ref(false);
const lastLoadedDto = ref<SettingsDTO | null>(null);
const savedSnapshot = ref("");

// Integrations (slskd) state
const slskSettings = ref<SoulseekSettings | null>(null);
const slskHealth = ref<SoulseekHealth | null>(null);
const slskBaseUrl = ref("");
const slskApiKey = ref("");
const slskDownloadsRoot = ref("");
const slskEnabled = ref(false);
const savingSlsk = ref(false);
const slskNotice = ref("");
const slskError = ref("");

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

const speedUnitOptions: { value: "mb" | "kb"; label: string }[] = [
  { value: "mb", label: "MB/s" },
  { value: "kb", label: "KB/s" },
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
    speedLimitValue.value,
    speedLimitUnit.value,
    retryAttempts.value,
    timeoutSeconds.value,
    proxyUrl.value,
  ]);
}

const isDirty = computed(
  () => savedSnapshot.value !== "" && currentSnapshot() !== savedSnapshot.value,
);

function applyDto(s: SettingsDTO): void {
  lastLoadedDto.value = s;
  quality.value = s.quality || "best";
  outputLayout.value = s.outputLayout ?? "";
  maxItems.value = s.maxItems !== undefined && s.maxItems > 0 ? String(s.maxItems) : "";
  audioOnly.value = Boolean(s.audioOnly);
  writeSubs.value = Boolean(s.writeSubs);
  subLangs.value = s.subLangs ?? "";
  concurrency.value = String(s.concurrency ?? 1);

  const bps = s.speedLimitBytesPerSec ?? 0;
  if (bps <= 0) {
    speedLimitValue.value = "";
    speedLimitUnit.value = "mb";
  } else if (bps >= 1024 * 1024 && bps % (1024 * 1024) === 0) {
    speedLimitValue.value = String(bps / (1024 * 1024));
    speedLimitUnit.value = "mb";
  } else if (bps >= 1024 * 1024) {
    speedLimitValue.value = String(Number((bps / (1024 * 1024)).toFixed(2)));
    speedLimitUnit.value = "mb";
  } else {
    speedLimitValue.value = String(Math.max(1, Math.round(bps / 1024)));
    speedLimitUnit.value = "kb";
  }

  retryAttempts.value = s.retryAttempts !== undefined ? String(s.retryAttempts) : "";
  timeoutSeconds.value = s.timeoutSeconds !== undefined ? String(s.timeoutSeconds) : "";
  proxyUrl.value = s.proxyUrl ?? "";
  cookiesFileHandle.value = s.cookiesFile ?? "";
  databaseUrlConfigured.value = Boolean(s.databaseUrlConfigured);
  savedSnapshot.value = currentSnapshot();
}

function discardChanges(): void {
  if (lastLoadedDto.value) {
    applyDto(lastLoadedDto.value);
    notice.value = "";
    errorDetail.value = "";
  }
}

async function load(): Promise<void> {
  loading.value = lastLoadedDto.value === null;
  loadError.value = "";
  const [setRes, slskRes, slskHealthRes] = await Promise.all([
    api.GET("/api/v1/settings"),
    api.GET("/api/v1/soulseek/settings"),
    api.GET("/api/v1/soulseek/health"),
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
    const sl = slskRes.data as unknown as SoulseekSettings;
    slskSettings.value = sl;
    slskBaseUrl.value = sl.baseUrl ?? "";
    slskDownloadsRoot.value = sl.downloadsRoot ?? "";
    slskEnabled.value = Boolean(sl.enabled);
  }
  if (slskHealthRes.response.ok && slskHealthRes.data) {
    slskHealth.value = slskHealthRes.data as unknown as SoulseekHealth;
  }
}

onMounted(() => {
  void load();
});

onActivated(() => {
  if (!isDirty.value) {
    void load();
  }
});

function parseOptionalInt(raw: string): number | undefined {
  const t = raw.trim();
  if (t === "") return undefined;
  const n = Number(t);
  return Number.isFinite(n) ? Math.floor(n) : undefined;
}

function speedLimitBytes(): number {
  const raw = speedLimitValue.value.trim();
  if (!raw) return 0;
  const n = Number(raw);
  if (!Number.isFinite(n) || n <= 0) return 0;
  const factor = speedLimitUnit.value === "mb" ? 1024 * 1024 : 1024;
  return Math.round(n * factor);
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
    speedLimitBytesPerSec: speedLimitBytes(),
  };

  const c = parseOptionalInt(concurrency.value);
  if (c !== undefined) body.concurrency = c;
  const mi = parseOptionalInt(maxItems.value);
  if (mi !== undefined) body.maxItems = mi;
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

async function saveSoulseek(): Promise<void> {
  savingSlsk.value = true;
  slskNotice.value = "";
  slskError.value = "";
  const body: { baseUrl?: string; apiKey?: string; downloadsRoot?: string; enabled?: boolean } = {
    baseUrl: slskBaseUrl.value.trim(),
    downloadsRoot: slskDownloadsRoot.value.trim(),
    enabled: slskEnabled.value,
  };
  if (slskApiKey.value.trim() !== "") {
    body.apiKey = slskApiKey.value;
  }
  const { error, response } = await api.PUT("/api/v1/soulseek/settings", { body });
  savingSlsk.value = false;
  if (!response.ok) {
    slskError.value = apiErrorMessage(response.status, error, `Save failed (${response.status})`);
    return;
  }
  slskApiKey.value = "";
  slskNotice.value = "Saved slskd connection settings.";
  await load();
}
</script>

<template>
  <div class="set-root">
    <!-- Unified Settings Top Tabs -->
    <Teleport
      v-if="isActive"
      to="#pe-toolbar-controls"
    >
      <div
        class="pe-subtabs"
        role="tablist"
        aria-label="Settings sections"
      >
        <button
          type="button"
          role="tab"
          :aria-selected="settingsTab === 'general'"
          :class="['pe-tab', { 'pe-tab-active': settingsTab === 'general' }]"
          @click="setSettingsTab('general')"
        >
          <PeIcon
            name="sliders"
            :size="13"
          />
          <span>General</span>
        </button>
        <button
          type="button"
          role="tab"
          :aria-selected="settingsTab === 'cookies'"
          :class="['pe-tab', { 'pe-tab-active': settingsTab === 'cookies' }]"
          @click="setSettingsTab('cookies')"
        >
          <PeIcon
            name="cookies"
            :size="13"
          />
          <span>Cookies</span>
        </button>
        <button
          type="button"
          role="tab"
          :aria-selected="settingsTab === 'integrations'"
          :class="['pe-tab', { 'pe-tab-active': settingsTab === 'integrations' }]"
          @click="setSettingsTab('integrations')"
        >
          <PeIcon
            name="soulseek"
            :size="13"
          />
          <span>Integrations</span>
        </button>
        <button
          type="button"
          role="tab"
          :aria-selected="settingsTab === 'system'"
          :class="['pe-tab', { 'pe-tab-active': settingsTab === 'system' }]"
          @click="setSettingsTab('system')"
        >
          <PeIcon
            name="system"
            :size="13"
          />
          <span>System</span>
        </button>
      </div>
    </Teleport>

    <!-- TAB 1: General & Network -->
    <template v-if="settingsTab === 'general'">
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
          <div
            v-if="notice || errorDetail"
            :class="['pe-banner', errorDetail ? 'pe-banner--err' : 'pe-banner--ok', 'set-banner']"
            role="status"
          >
            <span class="set-banner-msg">
              <PeIcon
                :name="errorDetail ? 'alert' : 'check'"
                :size="13"
              />
              <span>{{ errorDetail || notice }}</span>
            </span>
            <button
              type="button"
              class="pe-btn-ghost pe-btn-xs"
              @click="notice = ''; errorDetail = ''"
            >
              <PeIcon
                name="close"
                :size="12"
              />
            </button>
          </div>

          <div class="set-columns">
            <section class="set-group">
              <div class="set-group-title">
                <PeIcon
                  name="capture"
                  :size="15"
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
                    Item ceiling for playlist or profile captures (blank for unlimited)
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

              <div :class="['set-row', { 'set-row--disabled': !writeSubs }]">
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
                  :disabled="!writeSubs"
                  placeholder="en,de"
                  aria-label="Subtitle languages"
                >
              </div>
            </section>

            <div class="set-col-stack">
              <section class="set-group">
                <div class="set-group-title">
                  <PeIcon
                    name="globe"
                    :size="15"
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
                      Speed limit
                    </div>
                    <div class="set-row-desc">
                      Per-worker bandwidth ceiling (leave blank for unlimited)
                    </div>
                  </div>
                  <div class="set-speed-ctrl">
                    <input
                      v-model="speedLimitValue"
                      class="pe-input pe-tabular set-ctrl-sm"
                      type="number"
                      min="0"
                      step="any"
                      placeholder="Unlimited"
                      aria-label="Speed limit"
                    >
                    <div class="set-unit-select">
                      <PeSelect
                        v-model="speedLimitUnit"
                        :options="speedUnitOptions"
                        aria-label="Speed limit unit"
                      />
                    </div>
                  </div>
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

              <section class="set-group">
                <div class="set-group-title">
                  <PeIcon
                    name="sliders"
                    :size="14"
                    class="set-group-icon"
                  />
                  <span>Appearance</span>
                  <span class="set-group-badge">Applies immediately</span>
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
                      Table row density
                    </div>
                    <div class="set-row-desc">
                      Compact (34px rows) or Comfortable (44px rows)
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
                        :size="13"
                      />
                      <span>Compact (34px)</span>
                    </button>
                    <button
                      type="button"
                      :class="['pe-seg-btn', { 'pe-seg-btn--active': density === 'comfortable' }]"
                      @click="density = 'comfortable'"
                    >
                      <PeIcon
                        name="rows-comfortable"
                        :size="13"
                      />
                      <span>Comfortable (44px)</span>
                    </button>
                  </div>
                </div>
              </section>
            </div>
          </div>
        </div>
      </div>

      <!-- Sticky Bottom Save Bar when server settings are dirty -->
      <div
        v-if="isDirty"
        class="set-savebar"
      >
        <span class="pe-status-inline set-dirty-note">
          <span
            class="pe-status-sq"
            style="background: var(--warn)"
          />
          <span>You have unsaved server settings</span>
        </span>
        <div class="set-savebar-actions">
          <button
            type="button"
            class="pe-btn-secondary pe-btn-sm"
            :disabled="saving"
            @click="discardChanges"
          >
            Discard
          </button>
          <button
            type="button"
            class="pe-btn-primary pe-btn-sm"
            :disabled="saving"
            @click="save"
          >
            <PeIcon
              name="save"
              :size="13"
            />
            <span>{{ saving ? "Saving..." : "Save settings" }}</span>
          </button>
        </div>
      </div>
    </template>

    <!-- TAB 2: Cookies -->
    <KeepAlive v-else-if="settingsTab === 'cookies'">
      <CookiesView :active="isActive && settingsTab === 'cookies'" />
    </KeepAlive>

    <!-- TAB 3: Integrations (slskd + Server Bindings) -->
    <div
      v-else-if="settingsTab === 'integrations'"
      class="set-scroll"
    >
      <div class="set-container">
        <div
          v-if="slskNotice || slskError"
          :class="['pe-banner', slskError ? 'pe-banner--err' : 'pe-banner--ok', 'set-banner']"
          role="status"
        >
          <span class="set-banner-msg">
            <PeIcon
              :name="slskError ? 'alert' : 'check'"
              :size="13"
            />
            <span>{{ slskError || slskNotice }}</span>
          </span>
          <button
            type="button"
            class="pe-btn-ghost pe-btn-xs"
            @click="slskNotice = ''; slskError = ''"
          >
            <PeIcon
              name="close"
              :size="12"
            />
          </button>
        </div>

        <div class="set-columns">
          <section class="set-group">
            <div class="set-group-title">
              <PeIcon
                name="soulseek"
                :size="15"
                class="set-group-icon"
              />
              <span>Soulseek bridge (slskd)</span>
              <span
                v-if="slskHealth"
                class="pe-status-inline set-group-status"
                :style="{ color: slskSettings?.enabled ? statusColorVar(slskHealth.state) : 'var(--text-3)' }"
              >
                <span
                  class="pe-status-sq"
                  :style="{ background: slskSettings?.enabled ? statusColorVar(slskHealth.state) : 'var(--text-3)' }"
                />
                <span>{{ slskSettings?.enabled ? statusLabel(slskHealth.state) : "Disabled" }}</span>
              </span>
            </div>

            <form @submit.prevent="saveSoulseek">
              <div class="set-row">
                <div>
                  <div class="set-row-label">
                    Enable slskd integration
                  </div>
                  <div class="set-row-desc">
                    Connect to an external slskd instance for Soulseek search and transfer reconciliation
                  </div>
                </div>
                <label class="pe-switch-row">
                  <input
                    v-model="slskEnabled"
                    type="checkbox"
                    role="switch"
                    class="pe-switch"
                  >
                  <span :class="['pe-switch-label', { 'pe-switch-label--on': slskEnabled }]">
                    {{ slskEnabled ? "Enabled" : "Disabled" }}
                  </span>
                </label>
              </div>

              <div class="set-row">
                <div>
                  <div class="set-row-label">
                    Base URL
                  </div>
                  <div class="set-row-desc">
                    HTTP endpoint of your running slskd daemon
                  </div>
                </div>
                <input
                  v-model="slskBaseUrl"
                  class="pe-input pe-mono set-ctrl-lg"
                  type="url"
                  placeholder="http://127.0.0.1:5030"
                  aria-label="slskd Base URL"
                >
              </div>

              <div class="set-row">
                <div>
                  <div class="set-row-label">
                    API key (write-only)
                  </div>
                  <div class="set-row-desc">
                    Stored securely on the server and never returned in responses
                  </div>
                </div>
                <input
                  v-model="slskApiKey"
                  class="pe-input pe-mono set-ctrl-lg"
                  type="password"
                  autocomplete="off"
                  :placeholder="slskSettings?.apiKeyConfigured ? 'Stored (type to replace)' : 'Not configured'"
                  aria-label="slskd API key"
                >
              </div>

              <div class="set-row">
                <div>
                  <div class="set-row-label">
                    slskd downloads root
                  </div>
                  <div class="set-row-desc">
                    Remote path root reported by slskd for mapping completed downloads
                  </div>
                </div>
                <input
                  v-model="slskDownloadsRoot"
                  class="pe-input pe-mono set-ctrl-lg"
                  type="text"
                  placeholder="/downloads"
                  aria-label="slskd downloads root"
                >
              </div>

              <div
                v-if="slskHealth?.warnings?.length"
                class="set-warn-list"
              >
                <div
                  v-for="(w, idx) in slskHealth.warnings"
                  :key="idx"
                  class="set-warn-item"
                >
                  {{ w }}
                </div>
              </div>

              <div class="set-inline-save">
                <button
                  type="submit"
                  class="pe-btn-primary pe-btn-sm"
                  :disabled="savingSlsk"
                >
                  <PeIcon
                    name="save"
                    :size="13"
                  />
                  <span>{{ savingSlsk ? "Saving..." : "Save slskd settings" }}</span>
                </button>
              </div>
            </form>
          </section>

          <section class="set-group">
            <div class="set-group-title">
              <PeIcon
                name="database"
                :size="14"
                class="set-group-icon"
              />
              <span>Server bindings (configured at startup)</span>
            </div>

            <div class="set-row">
              <div>
                <div class="set-row-label">
                  Cookie jar store
                </div>
                <div class="set-row-desc">
                  Opaque handle for the --cookies file or directory (host paths stay redacted)
                </div>
              </div>
              <div class="set-readonly-ctrl">
                <span class="pe-mono set-muted">{{ cookiesFileHandle || "Default store" }}</span>
                <button
                  type="button"
                  class="pe-btn-secondary pe-btn-sm"
                  @click="setSettingsTab('cookies')"
                >
                  <PeIcon
                    name="cookies"
                    :size="13"
                  />
                  <span>Manage jars</span>
                </button>
              </div>
            </div>

            <div class="set-row">
              <div>
                <div class="set-row-label">
                  PostgreSQL full-text catalog
                </div>
                <div class="set-row-desc">
                  Optional TANSU_DATABASE_URL for faster vault FTS (manifest scan is used otherwise)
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
                <span>{{ databaseUrlConfigured ? "Connected" : "Optional (manifest scan)" }}</span>
              </span>
            </div>
          </section>
        </div>
      </div>
    </div>

    <!-- TAB 4: System & Diagnostics -->
    <KeepAlive v-else>
      <SystemView :active="isActive && settingsTab === 'system'" />
    </KeepAlive>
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
  padding: 24px 28px 32px;
}

.set-container {
  max-width: 1320px;
  width: 100%;
}

.set-columns {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 28px 44px;
  align-items: start;
}

.set-col-stack {
  display: flex;
  flex-direction: column;
  gap: 28px;
  min-width: 0;
}

.set-banner {
  margin-bottom: 18px;
}

.set-banner-msg {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

.set-group {
  margin-bottom: 0;
  min-width: 0;
}

.set-group-title {
  display: flex;
  align-items: center;
  gap: 9px;
  font-size: 15px;
  font-weight: 600;
  color: var(--text-1);
  padding-bottom: 12px;
  border-bottom: 1px solid var(--hairline);
}

.set-group-icon {
  color: var(--accent-text);
}

.set-group-badge {
  margin-left: auto;
  font-size: 12.5px;
  font-weight: 400;
  color: var(--text-3);
}

.set-group-status {
  margin-left: auto;
  font-size: 13px;
}

.set-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 15px 12px;
  margin: 0 -12px;
  border-bottom: 1px solid var(--hairline);
  border-radius: 4px;
  gap: 18px;
  transition: background-color 90ms ease;
}

.set-row:hover {
  background: var(--bg-surface);
}

.set-row--disabled {
  opacity: 0.55;
}

.set-row-label {
  font-size: 14px;
  font-weight: 500;
  color: var(--text-1);
}

.set-row-desc {
  font-size: 13px;
  color: var(--text-2);
  margin-top: 3px;
  line-height: 1.45;
}

.set-ctrl-sm {
  width: 112px;
  flex-shrink: 0;
}

.set-ctrl-md {
  width: 192px;
  flex-shrink: 0;
}

.set-ctrl-lg {
  width: 248px;
  flex-shrink: 0;
}

.set-speed-ctrl {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}

.set-unit-select {
  width: 90px;
}

.set-seg {
  height: 36px;
}

.set-seg .pe-seg-btn {
  height: 30px;
  padding: 0 11px;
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

.set-warn-list {
  margin-top: 12px;
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.set-warn-item {
  font-size: 13px;
  color: var(--warn);
}

.set-inline-save {
  margin-top: 16px;
}

.set-savebar {
  flex-shrink: 0;
  padding: 12px 28px;
  border-top: 1px solid var(--hairline);
  background: var(--bg-elevated);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.set-dirty-note {
  font-size: 13.5px;
  color: var(--warn);
}

.set-savebar-actions {
  display: inline-flex;
  align-items: center;
  gap: 10px;
}

@media (max-width: 1180px) {
  .set-columns {
    grid-template-columns: 1fr;
    gap: 28px;
    max-width: 820px;
  }

  .set-ctrl-lg {
    width: 280px;
  }
}

@media (max-width: 720px) {
  .set-scroll {
    padding: 16px;
  }

  .set-row {
    flex-direction: column;
    align-items: flex-start;
  }

  .set-ctrl-sm,
  .set-ctrl-md,
  .set-ctrl-lg {
    width: 100%;
  }

  .set-savebar {
    padding: 12px 16px;
    flex-wrap: wrap;
  }
}
</style>
