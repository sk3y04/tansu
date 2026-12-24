<script setup lang="ts">
import { computed, onActivated, onMounted, ref } from "vue";
import { api } from "../api/client";
import PeDialog from "../components/PeDialog.vue";
import PeEmpty from "../components/PeEmpty.vue";
import PeIcon from "../components/PeIcon.vue";
import PeState from "../components/PeState.vue";
import { useViewInspector } from "../composables/useAppState";
import { apiErrorMessage, formatTimestamp } from "../composables/useFormat";

const props = withDefaults(defineProps<{ active?: boolean }>(), { active: true });

interface CookieDomain {
  domain: string;
  count: number;
  names?: string[];
  soonestExpiry?: string;
}

interface CookieJarFile {
  name: string;
  site?: string;
  total: number;
  domains: CookieDomain[];
}

interface CookieJar {
  total: number;
  domains: CookieDomain[];
  jars: CookieJarFile[];
}

const jar = ref<CookieJar | null>(null);
const loading = ref(true);
const loadError = ref("");
const notice = ref("");
const actionError = ref("");

const selectedJarName = ref<string | null>(null);
const drawerOpen = ref(false);
const drawerTab = ref<"file" | "paste" | "single">("file");
const clearDialogOpen = ref(false);
const clearing = ref(false);
const jarPendingDelete = ref<string | null>(null);
const deletingJar = ref(false);
const dragOverFile = ref(false);

// Single cookie form
const formDomain = ref("");
const formName = ref("");
const formValue = ref("");
const formPath = ref("/");
const formExpires = ref("");
const formJar = ref("");
const saving = ref(false);

// Cookie file upload form
const fileInput = ref<HTMLInputElement | null>(null);
const selectedFile = ref<File | null>(null);
const fileJarName = ref("");
const fileSite = ref("");
const importingFile = ref(false);

// Netscape cookies.txt paste form
const pasteText = ref("");
const pasteJarName = ref("");
const pasteSite = ref("");
const importing = ref(false);

const jars = computed<CookieJarFile[]>(() => jar.value?.jars ?? []);

const selectedJar = computed<CookieJarFile | null>(() => {
  if (selectedJarName.value) {
    const match = jars.value.find((j) => j.name === selectedJarName.value);
    if (match) return match;
  }
  return jars.value[0] ?? null;
});

const showInspectorPortal = computed(() => Boolean(props.active && selectedJar.value));
useViewInspector(showInspectorPortal);

const defaultJarName = computed(() => jars.value[0]?.name ?? "cookies.txt");
const selectedFileName = computed(() => selectedFile.value?.name ?? "");

function openDrawer(tab: "file" | "paste" | "single"): void {
  drawerTab.value = tab;
  drawerOpen.value = true;
}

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

function soonestExpiry(entry: CookieJarFile): string | undefined {
  let best: string | undefined;
  let bestTs = Number.POSITIVE_INFINITY;
  for (const d of entry.domains ?? []) {
    if (!d.soonestExpiry) continue;
    const ts = Date.parse(d.soonestExpiry);
    if (!Number.isNaN(ts) && ts < bestTs) {
      bestTs = ts;
      best = d.soonestExpiry;
    }
  }
  return best;
}

function domainNames(entry: CookieJarFile): string {
  const names = (entry.domains ?? []).map((d) => d.domain);
  return names.length > 0 ? names.join(", ") : "—";
}

function applyJar(next: CookieJar | null, selectName?: string): void {
  jar.value = next;
  if (selectName) {
    selectedJarName.value = selectName;
  } else if (selectedJarName.value && !(next?.jars ?? []).some((j) => j.name === selectedJarName.value)) {
    selectedJarName.value = next?.jars?.[0]?.name ?? null;
  }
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
  applyJar(data as unknown as CookieJar);
}

onMounted(() => {
  void load();
});

onActivated(() => {
  void load();
});

async function addSingleCookie(): Promise<void> {
  const domain = formDomain.value.trim();
  const name = formName.value.trim();
  if (!domain || !name || saving.value) return;
  saving.value = true;
  actionError.value = "";
  notice.value = "";

  const body: { domain: string; name: string; value: string; path?: string; expires?: string; jar?: string } = {
    domain,
    name,
    value: formValue.value,
  };
  if (formPath.value.trim()) body.path = formPath.value.trim();
  if (formExpires.value.trim()) body.expires = formExpires.value.trim();
  if (formJar.value.trim()) body.jar = formJar.value.trim();

  const { data, error, response } = await api.POST("/api/v1/cookies", { body });
  saving.value = false;
  if (!response.ok || !data) {
    actionError.value = apiErrorMessage(response.status, error, `Store cookie failed (${response.status})`);
    return;
  }
  const next = data as unknown as CookieJar;
  applyJar(next, formJar.value.trim() || undefined);
  notice.value = `Stored ${name} for ${domain} (value is write-only and never returned).`;
  formName.value = "";
  formValue.value = "";
}

function chooseFile(): void {
  fileInput.value?.click();
}

function onFileSelected(event: Event): void {
  const input = event.target as HTMLInputElement;
  const file = input.files?.[0] ?? null;
  selectedFile.value = file;
  if (file) fileJarName.value = file.name;
}

function onDropCookieFile(event: DragEvent): void {
  dragOverFile.value = false;
  const file = event.dataTransfer?.files?.[0] ?? null;
  if (!file) return;
  selectedFile.value = file;
  if (!fileJarName.value.trim()) fileJarName.value = file.name;
}

function expectedJarName(providedName: string, site: string, fallback: string): string {
  let name = providedName.trim();
  if (!name) {
    const scope = site.trim().toLowerCase();
    name = scope && scope !== "all" && scope !== "*" ? `${scope}.txt` : fallback;
  }
  return name.includes(".") ? name : `${name}.txt`;
}

function findImportedJar(next: CookieJar, previous: Set<string>, expected: string): CookieJarFile | undefined {
  return (
    next.jars.find((j) => j.name === expected) ??
    next.jars.find((j) => !previous.has(j.name)) ??
    next.jars[next.jars.length - 1]
  );
}

async function importCookieFile(): Promise<void> {
  const file = selectedFile.value;
  if (!file || importingFile.value) return;
  importingFile.value = true;
  actionError.value = "";
  notice.value = "";
  const previous = new Set(jars.value.map((j) => j.name));

  const form = new FormData();
  form.append("file", file, file.name);
  if (fileJarName.value.trim()) form.append("name", fileJarName.value.trim());
  if (fileSite.value.trim()) form.append("site", fileSite.value.trim());

  type ImportBody = { file?: string; content?: string; name?: string; site?: string };
  const { data, error, response } = await api.POST("/api/v1/cookies/import", {
    body: form as unknown as ImportBody,
  });
  importingFile.value = false;
  if (!response.ok || !data) {
    actionError.value = apiErrorMessage(response.status, error, `Import failed (${response.status})`);
    return;
  }
  const next = data as unknown as CookieJar;
  const expected = expectedJarName(fileJarName.value || file.name, fileSite.value, file.name);
  const imported = findImportedJar(next, previous, expected);
  applyJar(next, imported?.name ?? expected);
  notice.value = `Imported ${imported?.total ?? 0} cookie(s) from ${file.name}${imported?.site ? ` (scoped to ${imported.site})` : ""}.`;
  selectedFile.value = null;
  fileJarName.value = "";
  fileSite.value = "";
  if (fileInput.value) fileInput.value.value = "";
  drawerOpen.value = false;
}

async function importPastedText(): Promise<void> {
  const raw = pasteText.value;
  if (!raw.trim() || importing.value) return;
  importing.value = true;
  actionError.value = "";
  notice.value = "";
  const previous = new Set(jars.value.map((j) => j.name));

  const body: { content: string; name?: string; site?: string } = { content: raw };
  if (pasteJarName.value.trim()) body.name = pasteJarName.value.trim();
  if (pasteSite.value.trim()) body.site = pasteSite.value.trim();

  const { data, error, response } = await api.POST("/api/v1/cookies/import", { body });
  importing.value = false;
  if (!response.ok || !data) {
    actionError.value = apiErrorMessage(response.status, error, `Import failed (${response.status})`);
    return;
  }
  const next = data as unknown as CookieJar;
  const expected = expectedJarName(body.name ?? "", body.site ?? "", "cookies.txt");
  const imported = findImportedJar(next, previous, expected);
  applyJar(next, imported?.name ?? expected);
  notice.value = `Imported ${imported?.total ?? 0} cookie(s)${imported?.site ? ` scoped to ${imported.site}` : ""}.`;
  pasteText.value = "";
  pasteJarName.value = "";
  pasteSite.value = "";
  drawerOpen.value = false;
}

async function confirmRemoveJar(): Promise<void> {
  const name = jarPendingDelete.value;
  if (!name || deletingJar.value) return;
  deletingJar.value = true;
  actionError.value = "";
  const { data, error, response } = await api.DELETE("/api/v1/cookies/jars/{name}", {
    params: { path: { name } },
  });
  deletingJar.value = false;
  jarPendingDelete.value = null;
  if (!response.ok || !data) {
    actionError.value = apiErrorMessage(response.status, error, `Remove failed (${response.status})`);
    return;
  }
  applyJar(data as unknown as CookieJar);
  if (selectedJarName.value === name) selectedJarName.value = null;
}

async function removeDomain(domain: string, jarName: string): Promise<void> {
  actionError.value = "";
  const { data, error, response } = await api.DELETE("/api/v1/cookies", {
    params: { query: { domain, jar: jarName } },
  });
  if (!response.ok || !data) {
    actionError.value = apiErrorMessage(response.status, error, `Remove failed (${response.status})`);
    return;
  }
  applyJar(data as unknown as CookieJar, jarName);
}

async function removeSingleCookie(domain: string, name: string, jarName: string): Promise<void> {
  actionError.value = "";
  const { data, error, response } = await api.DELETE("/api/v1/cookies", {
    params: { query: { domain, name, jar: jarName } },
  });
  if (!response.ok || !data) {
    actionError.value = apiErrorMessage(response.status, error, `Remove failed (${response.status})`);
    return;
  }
  applyJar(data as unknown as CookieJar, jarName);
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
  applyJar(data as unknown as CookieJar);
}
</script>

<template>
  <div class="ck-root">
    <!-- Workspace action bar -->
    <div class="ck-subbar">
      <button
        type="button"
        class="pe-btn-primary pe-btn-sm"
        @click="drawerOpen = !drawerOpen; if (drawerOpen) drawerTab = 'file'"
      >
        <PeIcon
          :name="drawerOpen ? 'close' : 'upload'"
          :size="13"
        />
        <span>{{ drawerOpen ? "Close importer" : "Import / Add cookies" }}</span>
      </button>
      <span class="ck-summary pe-tabular">
        {{ jar ? `${jar.total} entries across ${jars.length} jar${jars.length === 1 ? "" : "s"}` : "" }}
      </span>
      <div class="ck-subbar-right">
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
          :disabled="!jar || jar.total === 0"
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
      v-if="drawerOpen"
      class="ck-drawer"
    >
      <div class="ck-drawer-tabs">
        <button
          type="button"
          :class="['pe-tab', { 'pe-tab-active': drawerTab === 'file' }]"
          @click="drawerTab = 'file'"
        >
          <PeIcon
            name="file"
            :size="12"
          />
          <span>Import file</span>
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
          <span>Paste export</span>
        </button>
        <button
          type="button"
          :class="['pe-tab', { 'pe-tab-active': drawerTab === 'single' }]"
          @click="drawerTab = 'single'"
        >
          <PeIcon
            name="plus"
            :size="12"
          />
          <span>Add single cookie</span>
        </button>
      </div>

      <div
        v-if="drawerTab === 'file'"
        class="ck-import-box"
      >
        <div
          :class="['ck-drop', { 'ck-drop--active': dragOverFile }]"
          @dragover.prevent="dragOverFile = true"
          @dragleave="dragOverFile = false"
          @drop.prevent="onDropCookieFile"
        >
          <input
            id="ck-file"
            ref="fileInput"
            class="pe-sr-only"
            type="file"
            accept=".txt,.cookies,text/plain"
            aria-label="Choose cookie file"
            @change="onFileSelected"
          >
          <span class="pe-mono ck-muted ck-file-name">
            {{ selectedFileName || "Drop a Netscape cookies.txt file here or browse..." }}
          </span>
          <button
            type="button"
            class="pe-btn-secondary pe-btn-sm"
            @click="chooseFile"
          >
            <PeIcon
              name="file"
              :size="13"
            />
            <span>{{ selectedFile ? "Change file" : "Choose cookie file" }}</span>
          </button>
        </div>
        <div class="ck-import-fields">
          <div>
            <label
              class="pe-label"
              for="ck-file-jar"
            >Save as jar filename</label>
            <input
              id="ck-file-jar"
              v-model="fileJarName"
              class="pe-input pe-mono"
              type="text"
              :placeholder="defaultJarName"
            >
          </div>
          <div>
            <label
              class="pe-label"
              for="ck-file-site"
            >Site scope (optional)</label>
            <input
              id="ck-file-site"
              v-model="fileSite"
              class="pe-input pe-mono"
              type="text"
              list="ck-site-options"
              placeholder="auto from filename, reddit, instagram, x.com"
            >
          </div>
        </div>
        <div class="ck-paste-actions">
          <button
            type="button"
            class="pe-btn-primary pe-btn-sm"
            :disabled="!selectedFile || importingFile"
            @click="importCookieFile"
          >
            <PeIcon
              name="upload"
              :size="13"
            />
            <span>{{ importingFile ? "Importing..." : "Import file" }}</span>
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

      <div
        v-else-if="drawerTab === 'paste'"
        class="ck-import-box"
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
        <div class="ck-import-fields">
          <div>
            <label
              class="pe-label"
              for="ck-paste-jar"
            >Save as jar filename</label>
            <input
              id="ck-paste-jar"
              v-model="pasteJarName"
              class="pe-input pe-mono"
              type="text"
              :placeholder="defaultJarName"
            >
          </div>
          <div>
            <label
              class="pe-label"
              for="ck-paste-site"
            >Site scope (optional)</label>
            <input
              id="ck-paste-site"
              v-model="pasteSite"
              class="pe-input pe-mono"
              type="text"
              list="ck-site-options"
              placeholder="auto from filename, reddit, instagram, x.com"
            >
          </div>
        </div>
        <div class="ck-paste-actions">
          <button
            type="button"
            class="pe-btn-primary pe-btn-sm"
            :disabled="!pasteText.trim() || importing"
            @click="importPastedText"
          >
            <PeIcon
              name="upload"
              :size="13"
            />
            <span>{{ importing ? "Importing..." : "Import text" }}</span>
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

      <form
        v-else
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
        <div>
          <label
            class="pe-label"
            for="ck-jar"
          >Jar filename (optional)</label>
          <input
            id="ck-jar"
            v-model="formJar"
            class="pe-input pe-mono"
            type="text"
            :placeholder="defaultJarName"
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

      <datalist id="ck-site-options">
        <option value="reddit" />
        <option value="instagram" />
        <option value="twitter" />
        <option value="youtube" />
        <option value="tiktok" />
        <option value="facebook" />
        <option value="patreon" />
        <option value="x.com" />
        <option value="all" />
      </datalist>

      <div
        v-if="drawerTab !== 'single'"
        class="ck-hint"
      >
        A filename like reddit.txt or instagram-cookies.txt scopes that jar to the site; cookies are always restricted to their own domains.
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
        v-else-if="jars.length === 0"
        icon="cookies"
        title="Cookie jar is empty"
        hint="Import a Netscape cookies.txt file from your browser for authenticated extractors like X / Twitter, Instagram, or Reddit."
      >
        <template #actions>
          <button
            type="button"
            class="pe-btn-primary pe-btn-sm"
            @click="openDrawer('file')"
          >
            <PeIcon
              name="file"
              :size="13"
            />
            <span>Import cookie file</span>
          </button>
          <button
            type="button"
            class="pe-btn-secondary pe-btn-sm"
            @click="openDrawer('paste')"
          >
            <PeIcon
              name="upload"
              :size="13"
            />
            <span>Paste export</span>
          </button>
        </template>
      </PeEmpty>
      <table
        v-else
        class="pe-table"
      >
        <thead>
          <tr>
            <th style="width: 220px">
              Jar file
            </th>
            <th style="width: 120px">
              Scope
            </th>
            <th>Domains</th>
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
            v-for="entry in jars"
            :key="entry.name"
            :class="['ck-row', { 'pe-row-selected': selectedJar?.name === entry.name }]"
            tabindex="0"
            @click="selectedJarName = entry.name"
            @keydown.enter.self="selectedJarName = entry.name"
            @keydown.space.prevent.self="selectedJarName = entry.name"
          >
            <td
              class="pe-mono"
              style="font-weight: 500"
            >
              {{ entry.name }}
            </td>
            <td>
              {{ entry.site || "All sites" }}
            </td>
            <td
              class="pe-mono ck-muted pe-truncate"
              style="max-width: 280px"
            >
              {{ domainNames(entry) }}
            </td>
            <td class="pe-num-col">
              {{ entry.total }}
            </td>
            <td
              class="pe-tabular"
              :style="{ color: isExpired(soonestExpiry(entry)) ? 'var(--err)' : soonestExpiry(entry) ? 'var(--ok)' : 'var(--text-2)' }"
            >
              {{ expiryLabel(soonestExpiry(entry)) }}
            </td>
            <td
              class="pe-num-col"
              @click.stop
              @keydown.stop
            >
              <button
                type="button"
                class="pe-btn-destructive pe-btn-xs"
                @click="jarPendingDelete = entry.name"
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

    <Teleport
      v-if="showInspectorPortal && selectedJar"
      to="#pe-inspector-content"
    >
      <div class="pe-insp-body">
        <div class="pe-insp-header">
          <span class="pe-insp-header-title">
            <PeIcon
              name="cookies"
              :size="14"
            />
            <span class="pe-mono">{{ selectedJar.name }}</span>
          </span>
        </div>
        <div class="pe-kv-grid ck-insp-kv">
          <span class="pe-kv-k">Scope</span>
          <span class="pe-kv-v">{{ selectedJar.site || "All sites" }}</span>
          <span class="pe-kv-k">Entries</span>
          <span class="pe-kv-v pe-tabular">{{ selectedJar.total }}</span>
          <span class="pe-kv-k">Expiry</span>
          <span
            class="pe-kv-v pe-tabular"
            :style="{ color: isExpired(soonestExpiry(selectedJar)) ? 'var(--err)' : 'var(--ok)' }"
          >{{ expiryLabel(soonestExpiry(selectedJar)) }}</span>
          <span class="pe-kv-k">Values</span>
          <span class="pe-kv-v">Write-only (redacted)</span>
        </div>

        <div class="pe-insp-section-title">
          <span>Domains</span>
          <span class="pe-tabular ck-muted">{{ selectedJar.domains.length }}</span>
        </div>
        <div class="ck-domain-list">
          <div
            v-for="domain in selectedJar.domains"
            :key="domain.domain"
            class="ck-domain-block"
          >
            <div class="ck-domain-head">
              <span class="pe-mono pe-truncate">{{ domain.domain }}</span>
              <span class="pe-tabular ck-muted">{{ domain.count }}</span>
              <button
                type="button"
                class="pe-btn-ghost pe-btn-xs"
                @click="removeDomain(domain.domain, selectedJar.name)"
              >
                <PeIcon
                  name="trash"
                  :size="11"
                />
                <span>Remove</span>
              </button>
            </div>
            <div class="ck-name-list">
              <div
                v-for="(cname, idx) in domain.names ?? []"
                :key="`${domain.domain}-${cname}-${idx}`"
                class="ck-name-row"
              >
                <span class="pe-mono pe-truncate">{{ cname }}</span>
                <button
                  type="button"
                  class="pe-btn-ghost pe-btn-xs"
                  @click="removeSingleCookie(domain.domain, cname, selectedJar.name)"
                >
                  <PeIcon
                    name="trash"
                    :size="11"
                  />
                  <span>Remove</span>
                </button>
              </div>
            </div>
          </div>
        </div>
      </div>
    </Teleport>

    <!-- Delete single jar confirmation -->
    <PeDialog
      :open="jarPendingDelete !== null"
      @update:open="jarPendingDelete = null"
    >
      <template #title>
        Remove cookie jar
      </template>
      <template #description>
        Confirm deletion of a stored cookie jar file.
      </template>
      <p style="margin: 0">
        Remove cookie jar <strong class="pe-mono">{{ jarPendingDelete }}</strong> and all cookies stored in it?
      </p>
      <template #actions>
        <button
          type="button"
          class="pe-btn-secondary pe-btn-sm"
          @click="jarPendingDelete = null"
        >
          Cancel
        </button>
        <button
          type="button"
          class="pe-btn-destructive pe-btn-sm"
          :disabled="deletingJar"
          @click="confirmRemoveJar"
        >
          <PeIcon
            name="trash"
            :size="13"
          />
          <span>{{ deletingJar ? "Removing..." : "Remove jar" }}</span>
        </button>
      </template>
    </PeDialog>

    <!-- Clear all cookies confirmation -->
    <PeDialog
      :open="clearDialogOpen"
      @update:open="clearDialogOpen = $event"
    >
      <template #title>
        Clear cookie jar
      </template>
      <template #description>
        Remove every cookie from all configured jars.
      </template>
      <p style="margin: 0">
        Remove all {{ jar?.total ?? 0 }} cookies from every jar? Jar files stay in place for later imports.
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
          <span>{{ clearing ? "Clearing..." : "Clear cookies" }}</span>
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

.ck-subbar {
  padding: 12px 20px;
  border-bottom: 1px solid var(--hairline);
  background: var(--bg-surface);
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
  flex-shrink: 0;
}

.ck-summary {
  font-size: 13px;
  color: var(--text-2);
}

.ck-subbar-right {
  margin-left: auto;
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

.ck-drawer {
  border-bottom: 1px solid var(--hairline);
  background: var(--bg-elevated);
  padding: 0 20px 18px;
  flex-shrink: 0;
}

.ck-drawer-tabs {
  height: 38px;
  display: flex;
  gap: 18px;
  border-bottom: 1px solid var(--hairline);
  margin-bottom: 14px;
}

.ck-drop {
  padding: 12px;
  border: 1px dashed var(--btn-border);
  border-radius: 4px;
  background: var(--bg-chrome);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}

.ck-drop--active {
  border-color: var(--accent);
  background: var(--bg-selected);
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

.ck-import-box {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.ck-file-name {
  font-size: 12px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ck-import-fields {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
  gap: 10px;
  align-items: end;
}

.ck-paste-actions {
  display: flex;
  gap: 8px;
}

.ck-hint {
  margin-top: 8px;
  color: var(--text-2);
  font-size: 12px;
  line-height: 1.45;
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
  display: flex;
  flex-direction: column;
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

.ck-domain-list {
  display: flex;
  flex-direction: column;
  border-top: 1px solid var(--hairline);
}

.ck-domain-block {
  border-bottom: 1px solid var(--hairline);
  padding: 6px 0 4px;
}

.ck-domain-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 2px 0;
}

.ck-name-list {
  display: flex;
  flex-direction: column;
  border-top: 1px solid var(--hairline);
  margin-top: 4px;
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
