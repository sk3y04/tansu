<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { api } from "../api/client";
import PeDialog from "../components/PeDialog.vue";
import PeEmpty from "../components/PeEmpty.vue";
import PeIcon from "../components/PeIcon.vue";
import PeState from "../components/PeState.vue";
import { useViewInspector } from "../composables/useAppState";
import { apiErrorMessage, formatTimestamp } from "../composables/useFormat";

useViewInspector();

interface CookieDomain {
  domain: string;
  count: number;
  names?: string[];
  soonestExpiry?: string;
}

interface CookieJar {
  total: number;
  domains: CookieDomain[];
}

const jar = ref<CookieJar | null>(null);
const loading = ref(true);
const loadError = ref("");
const notice = ref("");
const actionError = ref("");

const selectedDomainName = ref<string | null>(null);
const drawerOpen = ref(false);
const drawerTab = ref<"single" | "paste">("single");
const clearDialogOpen = ref(false);
const clearing = ref(false);

// Single cookie form
const formDomain = ref("");
const formName = ref("");
const formValue = ref("");
const formPath = ref("/");
const formExpires = ref("");
const saving = ref(false);

// Netscape cookies.txt paste form
const pasteText = ref("");
const importing = ref(false);

const selectedDomain = computed<CookieDomain | null>(() => {
  const list = jar.value?.domains ?? [];
  if (selectedDomainName.value) {
    const match = list.find((d) => d.domain === selectedDomainName.value);
    if (match) return match;
  }
  return list[0] ?? null;
});

function isExpired(iso?: string): boolean {
  if (!iso) return false;
  const ts = Date.parse(iso);
  return !Number.isNaN(ts) && ts < Date.now();
}

function expiryLabel(iso?: string): string {
  if (!iso) return "Session";
  if (isExpired(iso)) return `Expired (${formatTimestamp(iso)})`;
  return formatTimestamp(iso);
}

async function load(): Promise<void> {
  loading.value = jar.value === null;
  loadError.value = "";
  const { data, error, response } = await api.GET("/api/v1/cookies");
  loading.value = false;
  if (!response.ok || !data) {
    loadError.value = apiErrorMessage(response.status, error, `Could not load cookies (${response.status})`);
    return;
  }
  jar.value = data as unknown as CookieJar;
  if (!selectedDomainName.value && jar.value.domains.length > 0) {
    selectedDomainName.value = jar.value.domains[0].domain;
  }
}

onMounted(() => {
  void load();
});

async function addSingleCookie(): Promise<void> {
  const domain = formDomain.value.trim();
  const name = formName.value.trim();
  if (!domain || !name || saving.value) return;
  saving.value = true;
  actionError.value = "";
  notice.value = "";

  const body: { domain: string; name: string; value: string; path?: string; expires?: string } = {
    domain,
    name,
    value: formValue.value,
  };
  if (formPath.value.trim()) body.path = formPath.value.trim();
  if (formExpires.value.trim()) body.expires = formExpires.value.trim();

  const { data, error, response } = await api.POST("/api/v1/cookies", { body });
  saving.value = false;
  if (!response.ok || !data) {
    actionError.value = apiErrorMessage(response.status, error, `Store cookie failed (${response.status})`);
    return;
  }
  jar.value = data as unknown as CookieJar;
  selectedDomainName.value = domain;
  notice.value = `Stored ${name} for ${domain} (value is write-only and never returned).`;
  formName.value = "";
  formValue.value = "";
}

async function importNetscapeText(): Promise<void> {
  const raw = pasteText.value;
  if (!raw.trim() || importing.value) return;

  const parsed: { domain: string; path: string; expires?: string; name: string; value: string }[] = [];
  for (const rawLine of raw.split(/\r?\n/)) {
    let line = rawLine.trim();
    if (!line) continue;
    if (line.startsWith("#HttpOnly_")) {
      line = line.slice("#HttpOnly_".length);
    } else if (line.startsWith("#")) {
      continue;
    }
    const parts = line.split("\t");
    if (parts.length < 7) continue;
    const domain = parts[0].trim();
    const path = parts[2].trim() || "/";
    const expSec = Number(parts[4].trim());
    const name = parts[5].trim();
    const value = parts[6];
    if (!domain || !name) continue;
    const expires =
      Number.isFinite(expSec) && expSec > 0 ? new Date(expSec * 1000).toISOString() : undefined;
    parsed.push({ domain, path, expires, name, value });
  }

  if (parsed.length === 0) {
    actionError.value = "No valid 7-column Netscape cookie lines found.";
    return;
  }

  importing.value = true;
  actionError.value = "";
  notice.value = "";
  let stored = 0;
  let lastErr = "";

  for (const c of parsed) {
    const { data, error, response } = await api.POST("/api/v1/cookies", { body: c });
    if (response.ok && data) {
      jar.value = data as unknown as CookieJar;
      stored++;
    } else {
      lastErr = apiErrorMessage(response.status, error, `Import failed (${response.status})`);
      // Stop early if server has no cookie file configured
      if (response.status === 400 && lastErr.includes("no cookie file")) break;
    }
  }

  importing.value = false;
  if (stored > 0) {
    notice.value = `Imported ${stored} of ${parsed.length} cookies.`;
    pasteText.value = "";
    drawerOpen.value = false;
  }
  if (lastErr) {
    actionError.value = lastErr;
  }
}

async function removeDomain(domain: string): Promise<void> {
  actionError.value = "";
  const { data, error, response } = await api.DELETE("/api/v1/cookies", {
    params: { query: { domain } },
  });
  if (!response.ok || !data) {
    actionError.value = apiErrorMessage(response.status, error, `Remove failed (${response.status})`);
    return;
  }
  jar.value = data as unknown as CookieJar;
  if (selectedDomainName.value === domain) selectedDomainName.value = null;
}

async function removeSingleCookie(domain: string, name: string): Promise<void> {
  actionError.value = "";
  const { data, error, response } = await api.DELETE("/api/v1/cookies", {
    params: { query: { domain, name } },
  });
  if (!response.ok || !data) {
    actionError.value = apiErrorMessage(response.status, error, `Remove failed (${response.status})`);
    return;
  }
  jar.value = data as unknown as CookieJar;
}

async function clearJar(): Promise<void> {
  clearing.value = true;
  actionError.value = "";
  const { data, error, response } = await api.DELETE("/api/v1/cookies");
  clearing.value = false;
  clearDialogOpen.value = false;
  if (!response.ok || !data) {
    actionError.value = apiErrorMessage(response.status, error, `Clear failed (${response.status})`);
    return;
  }
  jar.value = data as unknown as CookieJar;
  selectedDomainName.value = null;
}
</script>

<template>
  <div class="ck-root">
    <Teleport to="#pe-toolbar-controls">
      <button
        type="button"
        class="pe-btn-secondary pe-btn-sm"
        @click="drawerOpen = !drawerOpen; drawerTab = 'single'"
      >
        <PeIcon
          :name="drawerOpen ? 'close' : 'plus'"
          :size="13"
        />
        <span>{{ drawerOpen ? "Close editor" : "Add / Import" }}</span>
      </button>
      <button
        type="button"
        class="pe-btn-destructive pe-btn-sm"
        :disabled="!jar || jar.total === 0"
        @click="clearDialogOpen = true"
      >
        <PeIcon
          name="trash"
          :size="13"
        />
        <span>Clear jar</span>
      </button>
    </Teleport>

    <!-- Collapsible Add / Netscape Import Drawer -->
    <div
      v-if="drawerOpen"
      class="ck-drawer"
    >
      <div class="ck-drawer-tabs">
        <button
          type="button"
          :class="['pe-tab', { 'pe-tab-active': drawerTab === 'single' }]"
          @click="drawerTab = 'single'"
        >
          <PeIcon
            name="plus"
            :size="12"
          />
          <span>Add cookie</span>
        </button>
        <button
          type="button"
          :class="['pe-tab', { 'pe-tab-active': drawerTab === 'paste' }]"
          @click="drawerTab = 'paste'"
        >
          <PeIcon
            name="upload"
            :size="12"
          />
          <span>Import cookies.txt</span>
        </button>
      </div>

      <form
        v-if="drawerTab === 'single'"
        class="ck-form"
        @submit.prevent="addSingleCookie"
      >
        <div>
          <label
            class="pe-label"
            for="ck-domain"
          >Domain</label>
          <input
            id="ck-domain"
            v-model="formDomain"
            class="pe-input pe-mono"
            type="text"
            placeholder=".youtube.com"
          >
        </div>
        <div>
          <label
            class="pe-label"
            for="ck-name"
          >Name</label>
          <input
            id="ck-name"
            v-model="formName"
            class="pe-input pe-mono"
            type="text"
            placeholder="session_id"
          >
        </div>
        <div>
          <label
            class="pe-label"
            for="ck-value"
          >Value (write-only)</label>
          <input
            id="ck-value"
            v-model="formValue"
            class="pe-input pe-mono"
            type="password"
            autocomplete="off"
            placeholder="never returned by GET"
          >
        </div>
        <div>
          <label
            class="pe-label"
            for="ck-path"
          >Path</label>
          <input
            id="ck-path"
            v-model="formPath"
            class="pe-input pe-mono"
            type="text"
          >
        </div>
        <div>
          <label
            class="pe-label"
            for="ck-expires"
          >Expires (RFC3339)</label>
          <input
            id="ck-expires"
            v-model="formExpires"
            class="pe-input pe-mono"
            type="text"
            placeholder="optional (session)"
          >
        </div>
        <div class="ck-form-btn">
          <button
            type="submit"
            class="pe-btn-primary"
            :disabled="!formDomain.trim() || !formName.trim() || saving"
          >
            <PeIcon
              name="save"
              :size="14"
            />
            <span>{{ saving ? "Storing..." : "Store cookie" }}</span>
          </button>
        </div>
      </form>

      <div
        v-else
        class="ck-paste-box"
      >
        <label
          class="pe-label"
          for="ck-paste"
        >Paste Netscape cookies.txt (7 tab-separated columns)</label>
        <textarea
          id="ck-paste"
          v-model="pasteText"
          class="pe-input pe-mono"
          rows="4"
          placeholder="# Netscape HTTP Cookie File..."
        />
        <div class="ck-paste-actions">
          <button
            type="button"
            class="pe-btn-primary pe-btn-sm"
            :disabled="!pasteText.trim() || importing"
            @click="importNetscapeText"
          >
            <PeIcon
              name="upload"
              :size="13"
            />
            <span>{{ importing ? "Importing..." : "Import lines" }}</span>
          </button>
          <button
            type="button"
            class="pe-btn-ghost pe-btn-sm"
            @click="drawerOpen = false"
          >
            Cancel
          </button>
        </div>
      </div>
    </div>

    <div
      v-if="actionError || notice"
      :class="['ck-strip', { 'ck-strip--err': Boolean(actionError) }]"
      role="status"
    >
      <span class="ck-strip-msg">
        <PeIcon
          :name="actionError ? 'alert' : 'check'"
          :size="13"
        />
        <span>{{ actionError || notice }}</span>
      </span>
      <button
        type="button"
        class="pe-btn-ghost pe-btn-xs"
        @click="actionError = ''; notice = ''"
      >
        <PeIcon
          name="close"
          :size="12"
        />
        <span>Dismiss</span>
      </button>
    </div>

    <div class="ck-scroll">
      <PeState
        v-if="loadError"
        state="error"
        :message="loadError"
        @retry="load"
      />
      <PeState
        v-else-if="loading"
        state="loading"
        message="Loading cookie jar..."
      />
      <PeEmpty
        v-else-if="!jar || jar.domains.length === 0"
        icon="cookies"
        title="Cookie jar is empty"
        hint="Use Add / Import in the toolbar to store write-only cookies for authenticated extractors (requires --cookies on provenance serve)."
      />
      <table
        v-else
        class="pe-table"
      >
        <thead>
          <tr>
            <th style="width: 220px">
              Domain
            </th>
            <th>Cookie names</th>
            <th
              class="pe-num-col"
              style="width: 78px"
            >
              Entries
            </th>
            <th style="width: 170px">
              Soonest expiry
            </th>
            <th
              class="pe-num-col"
              style="width: 100px"
            >
              Actions
            </th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="d in jar.domains"
            :key="d.domain"
            :class="['ck-row', { 'pe-row-selected': selectedDomain?.domain === d.domain }]"
            tabindex="0"
            @click="selectedDomainName = d.domain"
            @keydown.enter.self="selectedDomainName = d.domain"
            @keydown.space.prevent.self="selectedDomainName = d.domain"
          >
            <td
              class="pe-mono"
              style="font-weight: 500"
            >
              {{ d.domain }}
            </td>
            <td
              class="pe-mono ck-muted pe-truncate"
              style="max-width: 340px"
            >
              {{ d.names?.join(", ") || "—" }}
            </td>
            <td class="pe-num-col">
              {{ d.count }}
            </td>
            <td
              class="pe-tabular"
              :style="{ color: isExpired(d.soonestExpiry) ? 'var(--err)' : d.soonestExpiry ? 'var(--ok)' : 'var(--text-2)' }"
            >
              {{ expiryLabel(d.soonestExpiry) }}
            </td>
            <td
              class="pe-num-col"
              @click.stop
              @keydown.stop
            >
              <button
                type="button"
                class="pe-btn-destructive pe-btn-xs"
                @click="removeDomain(d.domain)"
              >
                <PeIcon
                  name="trash"
                  :size="11"
                />
                <span>Remove</span>
              </button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <Teleport to="#pe-inspector-content">
      <div class="pe-insp-body">
        <template v-if="selectedDomain">
          <div class="pe-insp-header">
            <span class="pe-insp-header-title">
              <PeIcon
                name="cookies"
                :size="14"
              />
              <span class="pe-mono">{{ selectedDomain.domain }}</span>
            </span>
          </div>
          <div class="pe-kv-grid ck-insp-kv">
            <span class="pe-kv-k">Entries</span>
            <span class="pe-kv-v pe-tabular">{{ selectedDomain.count }}</span>
            <span class="pe-kv-k">Expiry</span>
            <span
              class="pe-kv-v pe-tabular"
              :style="{ color: isExpired(selectedDomain.soonestExpiry) ? 'var(--err)' : 'var(--ok)' }"
            >{{ expiryLabel(selectedDomain.soonestExpiry) }}</span>
            <span class="pe-kv-k">Values</span>
            <span class="pe-kv-v">Write-only (redacted)</span>
          </div>

          <div class="pe-insp-section-title">
            <span>Stored cookie names</span>
            <span class="pe-tabular ck-muted">{{ selectedDomain.names?.length ?? 0 }}</span>
          </div>
          <div class="ck-name-list">
            <div
              v-for="cname in selectedDomain.names ?? []"
              :key="cname"
              class="ck-name-row"
            >
              <span class="pe-mono pe-truncate">{{ cname }}</span>
              <button
                type="button"
                class="pe-btn-ghost pe-btn-xs"
                @click="removeSingleCookie(selectedDomain.domain, cname)"
              >
                <PeIcon
                  name="trash"
                  :size="11"
                />
                <span>Remove</span>
              </button>
            </div>
          </div>
        </template>
        <template v-else>
          <div class="pe-insp-header">
            <span class="pe-insp-header-title">
              <PeIcon
                name="cookies"
                :size="14"
              />
              <span>Cookie jar</span>
            </span>
          </div>
          <div class="pe-kv-grid ck-insp-kv">
            <span class="pe-kv-k">Stored</span>
            <span class="pe-kv-v pe-tabular">{{ jar?.total ?? 0 }}</span>
            <span class="pe-kv-k">Domains</span>
            <span class="pe-kv-v pe-tabular">{{ jar?.domains.length ?? 0 }}</span>
            <span class="pe-kv-k">Values</span>
            <span class="pe-kv-v">Write-only (redacted)</span>
          </div>
          <div
            class="ck-muted"
            style="font-size: 12px; line-height: 1.5"
          >
            Cookie values are stored in the server Netscape jar and never echoed back by the API.
          </div>
        </template>
      </div>
    </Teleport>

    <PeDialog
      :open="clearDialogOpen"
      @update:open="clearDialogOpen = $event"
    >
      <template #title>
        Clear cookie jar
      </template>
      <template #description>
        Remove every cookie in the configured Netscape jar.
      </template>
      <p style="margin: 0">
        Remove all {{ jar?.total ?? 0 }} cookies from the configured Netscape cookie jar?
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
          @click="clearJar"
        >
          <PeIcon
            name="trash"
            :size="13"
          />
          <span>{{ clearing ? "Clearing..." : "Clear jar" }}</span>
        </button>
      </template>
    </PeDialog>
  </div>
</template>

<style scoped>
.ck-root {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
}

.ck-drawer {
  border-bottom: 1px solid var(--hairline);
  background: var(--bg-elevated);
  padding: 0 16px 14px;
  flex-shrink: 0;
}

.ck-drawer-tabs {
  height: 32px;
  display: flex;
  gap: 16px;
  border-bottom: 1px solid var(--hairline);
  margin-bottom: 12px;
}

.ck-form {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(170px, 1fr));
  gap: 10px;
  align-items: end;
}

.ck-form-btn {
  display: flex;
  align-items: center;
}

.ck-paste-box {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.ck-paste-actions {
  display: flex;
  gap: 8px;
}

.ck-strip {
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

.ck-strip-msg {
  display: inline-flex;
  align-items: center;
  gap: 7px;
}

.ck-strip--err {
  border-left-color: var(--err);
  color: var(--err);
}

.ck-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
}

.ck-row {
  cursor: pointer;
}

.ck-muted {
  color: var(--text-2);
}

.ck-insp-kv {
  margin-bottom: 14px;
}

.ck-name-list {
  display: flex;
  flex-direction: column;
  border-top: 1px solid var(--hairline);
}

.ck-name-row {
  padding: 5px 0;
  border-bottom: 1px solid var(--hairline);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
</style>
