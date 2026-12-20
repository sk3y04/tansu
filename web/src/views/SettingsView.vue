<script setup lang="ts">
// SettingsView (M5): read and patch the typed settings surface. The API never
// round-trips unknown config-file keys, so this form only exposes the fields the
// contract defines. Secret-shaped values (cookies path, database URL) are shown
// as opaque handles / booleans, never raw.
import { onMounted, ref } from "vue";
import { api } from "../api/client";
import PvButton from "../components/PvButton.vue";
import PvPanel from "../components/PvPanel.vue";
import PvState from "../components/PvState.vue";

interface Settings {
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

const loading = ref(true);
const loadError = ref("");
const saving = ref(false);
const message = ref("");
const errorDetail = ref("");

const quality = ref<Settings["quality"]>("best");
const concurrency = ref("");
const maxItems = ref("");
const proxyUrl = ref("");
const writeSubs = ref(false);
const subLangs = ref("");
const retryAttempts = ref("");
const timeoutSeconds = ref("");
const speedLimit = ref("");
const audioOnly = ref(false);
const outputLayout = ref<NonNullable<Settings["outputLayout"]>>("");
const autoInstall = ref(false);

const cookiesFile = ref("");
const databaseUrlConfigured = ref(false);

function num(v: string): number | undefined {
  if (v.trim() === "") return undefined;
  const n = Number(v);
  return Number.isFinite(n) ? n : undefined;
}

function apply(s: Settings) {
  quality.value = s.quality;
  concurrency.value = String(s.concurrency ?? "");
  maxItems.value = s.maxItems === undefined ? "" : String(s.maxItems);
  proxyUrl.value = s.proxyUrl ?? "";
  writeSubs.value = Boolean(s.writeSubs);
  subLangs.value = s.subLangs ?? "";
  retryAttempts.value = s.retryAttempts === undefined ? "" : String(s.retryAttempts);
  timeoutSeconds.value = s.timeoutSeconds === undefined ? "" : String(s.timeoutSeconds);
  speedLimit.value = s.speedLimitBytesPerSec === undefined ? "" : String(s.speedLimitBytesPerSec);
  audioOnly.value = Boolean(s.audioOnly);
  outputLayout.value = s.outputLayout ?? "";
  autoInstall.value = Boolean(s.autoInstall);
  cookiesFile.value = s.cookiesFile ?? "";
  databaseUrlConfigured.value = Boolean(s.databaseUrlConfigured);
}

async function load() {
  loading.value = true;
  loadError.value = "";
  const { response, error } = await api.GET("/v1/settings");
  loading.value = false;
  if (error || !response.ok) {
    loadError.value = `Could not load settings (${response.status}).`;
    return;
  }
  apply((await response.json()) as Settings);
}

onMounted(load);

async function save() {
  saving.value = true;
  message.value = "";
  errorDetail.value = "";
  const body: Record<string, unknown> = {
    quality: quality.value,
    writeSubs: writeSubs.value,
    audioOnly: audioOnly.value,
    outputLayout: outputLayout.value,
    autoInstall: autoInstall.value,
  };
  const c = num(concurrency.value);
  if (c !== undefined) body.concurrency = c;
  const mi = num(maxItems.value);
  if (mi !== undefined) body.maxItems = mi;
  if (proxyUrl.value.trim()) body.proxyUrl = proxyUrl.value.trim();
  if (subLangs.value.trim()) body.subLangs = subLangs.value.trim();
  const ra = num(retryAttempts.value);
  if (ra !== undefined) body.retryAttempts = ra;
  const ts = num(timeoutSeconds.value);
  if (ts !== undefined) body.timeoutSeconds = ts;
  const sl = num(speedLimit.value);
  if (sl !== undefined) body.speedLimitBytesPerSec = sl;

  const { response, error } = await api.PATCH("/v1/settings", { body });
  saving.value = false;
  if (error || !response.ok) {
    const e = (error as { error?: { code?: string; message?: string } } | undefined)?.error;
    errorDetail.value = e ? `${e.code ?? "error"}: ${e.message ?? "patch rejected"}` : `Patch failed (${response.status}).`;
    return;
  }
  apply((await response.json()) as Settings);
  message.value = "Settings saved.";
}
</script>

<template>
  <div class="settings">
    <h2 class="settings__title">
      Settings
    </h2>

    <PvState
      v-if="loadError"
      state="error"
      :message="loadError"
      @retry="load"
    />
    <PvState
      v-else-if="loading"
      state="loading"
    />
    <PvPanel
      v-else
      title="Capture defaults"
    >
      <div class="settings__form">
        <div class="settings__grid">
          <label class="settings__field">
            <span class="settings__label">Quality</span>
            <select
              v-model="quality"
              class="settings__input"
            >
              <option value="best">
                best
              </option>
              <option value="1080">
                1080
              </option>
              <option value="720">
                720
              </option>
              <option value="480">
                480
              </option>
            </select>
          </label>

          <label class="settings__field">
            <span class="settings__label">Concurrency</span>
            <input
              v-model="concurrency"
              class="settings__input"
              type="number"
              min="1"
            >
          </label>

          <label class="settings__field">
            <span class="settings__label">Max items</span>
            <input
              v-model="maxItems"
              class="settings__input"
              type="number"
              min="0"
              placeholder="unlimited"
            >
          </label>

          <label class="settings__field">
            <span class="settings__label">Retry attempts</span>
            <input
              v-model="retryAttempts"
              class="settings__input"
              type="number"
              min="0"
            >
          </label>

          <label class="settings__field">
            <span class="settings__label">Timeout (seconds)</span>
            <input
              v-model="timeoutSeconds"
              class="settings__input"
              type="number"
              min="0"
            >
          </label>

          <label class="settings__field">
            <span class="settings__label">Speed limit (bytes/sec)</span>
            <input
              v-model="speedLimit"
              class="settings__input"
              type="number"
              min="0"
              placeholder="unlimited"
            >
          </label>

          <label class="settings__field settings__field--wide">
            <span class="settings__label">Proxy URL</span>
            <input
              v-model="proxyUrl"
              class="settings__input"
              type="text"
              placeholder="none"
            >
          </label>

          <label class="settings__field settings__field--wide">
            <span class="settings__label">Subtitle languages</span>
            <input
              v-model="subLangs"
              class="settings__input"
              type="text"
              placeholder="e.g. en,de"
            >
          </label>

          <label class="settings__field">
            <span class="settings__label">Output layout</span>
            <select
              v-model="outputLayout"
              class="settings__input"
            >
              <option value="">
                (default)
              </option>
              <option value="flat">
                flat
              </option>
              <option value="site">
                site
              </option>
              <option value="creator">
                creator
              </option>
              <option value="date">
                date
              </option>
            </select>
          </label>
        </div>

        <div class="settings__checks">
          <label class="settings__check">
            <input
              v-model="writeSubs"
              type="checkbox"
            > Write subtitles
          </label>
          <label class="settings__check">
            <input
              v-model="audioOnly"
              type="checkbox"
            > Audio only
          </label>
          <label class="settings__check">
            <input
              v-model="autoInstall"
              type="checkbox"
            > Auto-install tools
          </label>
        </div>

        <dl class="settings__readonly">
          <div>
            <dt>Cookie file</dt>
            <dd class="pv-mono">
              {{ cookiesFile || "(none)" }}
            </dd>
          </div>
          <div>
            <dt>Database configured</dt>
            <dd>{{ databaseUrlConfigured ? "yes" : "no" }}</dd>
          </div>
        </dl>

        <div class="settings__actions">
          <PvButton
            variant="primary"
            :loading="saving"
            @click="save"
          >
            Save
          </PvButton>
          <span
            v-if="message"
            class="settings__ok"
            role="status"
          >{{ message }}</span>
          <span
            v-if="errorDetail"
            class="settings__err"
            role="alert"
          >{{ errorDetail }}</span>
        </div>
      </div>
    </PvPanel>
  </div>
</template>

<style scoped>
.settings {
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-4);
  max-width: 64rem;
}
.settings__title {
  margin: 0;
  font-family: var(--pv-font-display);
  font-size: 1.5rem;
}
.settings__form {
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-4);
}
.settings__grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(14rem, 1fr));
  gap: var(--pv-space-3);
}
.settings__field {
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-1);
}
.settings__field--wide {
  grid-column: 1 / -1;
}
.settings__label {
  font-size: 0.8125rem;
  color: var(--pv-text-muted);
}
.settings__input {
  background: var(--pv-surface-1);
  border: 1px solid var(--pv-border-strong);
  border-radius: var(--pv-radius-sm);
  color: var(--pv-text);
  font-size: 0.875rem;
  padding: var(--pv-space-2) var(--pv-space-3);
}
.settings__input:focus-visible {
  outline: 2px solid var(--pv-accent);
  outline-offset: 2px;
}
.settings__checks {
  display: flex;
  gap: var(--pv-space-4);
  flex-wrap: wrap;
}
.settings__check {
  display: flex;
  align-items: center;
  gap: var(--pv-space-2);
  font-size: 0.875rem;
}
.settings__readonly {
  margin: 0;
  display: flex;
  gap: var(--pv-space-5);
  flex-wrap: wrap;
  font-size: 0.8125rem;
}
.settings__readonly div {
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.settings__readonly dt {
  color: var(--pv-text-faint);
}
.settings__readonly dd {
  margin: 0;
  color: var(--pv-text-muted);
}
.settings__actions {
  display: flex;
  align-items: center;
  gap: var(--pv-space-3);
}
.settings__ok {
  color: var(--pv-success);
  font-size: 0.875rem;
}
.settings__err {
  color: var(--pv-danger);
  font-size: 0.875rem;
}
</style>