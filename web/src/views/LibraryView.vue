<script setup lang="ts">
// LibraryView (M3): the vault contact sheet. Browse captures, full-text search,
// open a capture drawer (manifest + hashes + citation + inline media preview),
// and run vault-wide verify / backup.
import { onBeforeUnmount, onMounted, ref } from "vue";
import { api, eventStream } from "../api/client";
import PvBadge from "../components/PvBadge.vue";
import PvButton from "../components/PvButton.vue";
import PvDialog from "../components/PvDialog.vue";
import PvEmpty from "../components/PvEmpty.vue";
import PvState from "../components/PvState.vue";

interface VaultCapture {
  id: string;
  url?: string;
  site?: string;
  capturedAt?: string;
  title?: string;
  bytes?: number;
  itemCount?: number;
}
interface ManifestItem {
  url?: string;
  title?: string;
  kind?: string;
  downloadedPath?: string;
  bytes?: number;
  sha256?: string;
  externalId?: string;
  status?: string;
}
interface Citation {
  collection?: string;
  revisionId?: string;
  entityId?: string;
  title?: string;
  url?: string;
  reference?: string;
  markdown?: string;
}
interface CaptureManifest {
  id: string;
  url?: string;
  site?: string;
  capturedAt?: string;
  items?: ManifestItem[];
  checksums?: Record<string, string>;
  citations?: Citation[];
}
interface VerifyResult {
  verified?: number;
  failed?: { id: string; reason: string }[];
  missing?: string[];
}

const captures = ref<VaultCapture[]>([]);
const loading = ref(true);
const loadError = ref("");
const message = ref("");
const truncated = ref(false);

const searchQ = ref("");
const searchBackend = ref("");
const searching = ref(false);
const isSearch = ref(false);

const verifyResult = ref<VerifyResult | null>(null);
const verifying = ref(false);
const backingUp = ref(false);

const drawerOpen = ref(false);
const selected = ref<VaultCapture | null>(null);
const manifest = ref<CaptureManifest | null>(null);
const manifestLoading = ref(false);

const previewUrl = ref<string | null>(null);
const previewKind = ref<"video" | "audio" | "image" | null>(null);

async function load() {
  loading.value = true;
  loadError.value = "";
  isSearch.value = false;
  const { response } = await api.GET("/v1/vault", { params: { query: { limit: 50 } } });
  loading.value = false;
  if (response.ok) {
    const body = (await response.json()) as {
      captures?: VaultCapture[];
      truncated?: boolean;
    };
    captures.value = body.captures ?? [];
    truncated.value = !!body.truncated;
    searchBackend.value = "";
  } else {
    loadError.value = `Could not load the vault (${response.status}).`;
  }
}

onMounted(load);
onBeforeUnmount(() => {
  if (previewUrl.value) URL.revokeObjectURL(previewUrl.value);
});

async function search() {
  const q = searchQ.value.trim();
  if (!q) {
    await load();
    return;
  }
  searching.value = true;
  const { response } = await api.GET("/v1/vault/search", {
    params: { query: { q, limit: 50 } },
  });
  searching.value = false;
  if (response.ok) {
    const body = (await response.json()) as {
      results?: VaultCapture[];
      searchBackend?: string;
    };
    captures.value = body.results ?? [];
    searchBackend.value = body.searchBackend ?? "";
    isSearch.value = true;
    truncated.value = false;
  } else {
    loadError.value = `Search failed (${response.status}).`;
  }
}

function clearSearch() {
  searchQ.value = "";
  void load();
}

async function openCapture(c: VaultCapture) {
  selected.value = c;
  drawerOpen.value = true;
  manifest.value = null;
  manifestLoading.value = true;
  resetPreview();
  const { response } = await api.GET("/v1/vault/captures/{id}/manifest", {
    params: { path: { id: c.id } },
  });
  manifestLoading.value = false;
  if (response.ok) {
    manifest.value = (await response.json()) as CaptureManifest;
    const first = manifest.value.items?.find((i) => i.downloadedPath);
    if (first?.downloadedPath) await loadPreview(first.downloadedPath);
  }
}

async function verify() {
  verifying.value = true;
  message.value = "";
  const { response } = await api.POST("/v1/vault/verify", {});
  verifying.value = false;
  if (response.ok) {
    verifyResult.value = (await response.json()) as VerifyResult;
  } else {
    message.value = `Verify failed (${response.status}).`;
  }
}

async function backup() {
  backingUp.value = true;
  message.value = "";
  const { response } = await api.POST("/v1/vault/backup", {});
  backingUp.value = false;
  if (response.ok) {
    const b = (await response.json()) as { name?: string; bytes?: number };
    message.value = `Backup ${b.name ?? "created"} (${formatBytes(b.bytes ?? 0)}).`;
  } else {
    message.value = `Backup failed (${response.status}).`;
  }
}

function resetPreview() {
  if (previewUrl.value) URL.revokeObjectURL(previewUrl.value);
  previewUrl.value = null;
  previewKind.value = null;
}

// fileIdFor mirrors the backend's opaque file id: base64url of "downloads:<rel>".
function fileIdFor(relPath: string): string {
  const bytes = new TextEncoder().encode("downloads:" + relPath);
  let bin = "";
  bytes.forEach((b) => (bin += String.fromCharCode(b)));
  return btoa(bin).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

function kindOf(path: string): "video" | "audio" | "image" | null {
  const ext = (path.split(".").pop() || "").toLowerCase();
  if (["mp4", "webm", "mkv", "mov", "avi", "m4v"].includes(ext)) return "video";
  if (["mp3", "m4a", "flac", "ogg", "wav", "opus", "aac"].includes(ext)) return "audio";
  if (["png", "jpg", "jpeg", "gif", "webp", "svg", "avif"].includes(ext)) return "image";
  return null;
}

async function loadPreview(relPath: string) {
  resetPreview();
  const kind = kindOf(relPath);
  if (!kind) return;
  const { url, headers } = eventStream(`/v1/files/${fileIdFor(relPath)}/raw`);
  try {
    const res = await fetch(url, { headers });
    if (!res.ok) return;
    previewUrl.value = URL.createObjectURL(await res.blob());
    previewKind.value = kind;
  } catch {
    /* network/abort: leave no preview */
  }
}

function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KiB`;
  return `${(n / (1024 * 1024)).toFixed(1)} MiB`;
}
</script>

<template>
  <div class="library">
    <h2 class="library__title">
      Library
    </h2>

    <div class="library__toolbar">
      <form
        class="library__search"
        role="search"
        @submit.prevent="search"
      >
        <label
          class="library__sr"
          for="lib-q"
        >Search the vault</label>
        <input
          id="lib-q"
          v-model="searchQ"
          class="library__search-input"
          type="search"
          placeholder="Search captures…"
          autocomplete="off"
        >
        <PvButton
          type="submit"
          :loading="searching"
        >
          Search
        </PvButton>
        <PvButton
          v-if="isSearch"
          variant="ghost"
          @click="clearSearch"
        >
          Clear
        </PvButton>
      </form>
      <div class="library__actions">
        <PvBadge
          v-if="searchBackend"
          tone="accent"
        >
          {{ searchBackend }}
        </PvBadge>
        <PvButton
          size="sm"
          :loading="verifying"
          @click="verify"
        >
          Verify vault
        </PvButton>
        <PvButton
          size="sm"
          variant="secondary"
          :loading="backingUp"
          @click="backup"
        >
          Backup
        </PvButton>
      </div>
    </div>

    <p
      v-if="message"
      class="library__message"
      role="status"
    >
      {{ message }}
    </p>
    <p
      v-if="verifyResult"
      class="library__verify"
      role="status"
    >
      Vault healthy: {{ verifyResult.verified ?? 0 }} verified
      <template v-if="(verifyResult.failed ?? []).length">
        · {{ verifyResult.failed!.length }} failed
      </template>
      <template v-if="(verifyResult.missing ?? []).length">
        · {{ verifyResult.missing!.length }} missing
      </template>
      <button
        class="library__verify-clear"
        @click="verifyResult = null"
      >
        dismiss
      </button>
    </p>
    <p
      v-if="truncated"
      class="library__truncated"
    >
      Showing the 50 most recent captures.
    </p>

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
    <PvEmpty
      v-else-if="captures.length === 0"
      :title="isSearch ? 'No matches' : 'Vault is empty'"
      :hint="isSearch ? 'Try a different query.' : 'Archive a URL or sync a collection to fill the vault.'"
    />
    <ul
      v-else
      class="library__grid"
    >
      <li
        v-for="c in captures"
        :key="c.id"
      >
        <button
          class="library__card"
          @click="openCapture(c)"
        >
          <span class="library__card-title">
            {{ c.title || c.url || c.id }}
          </span>
          <span class="library__card-meta">
            <PvBadge
              v-if="c.site"
              tone="neutral"
            >
              {{ c.site }}
            </PvBadge>
            <span class="pv-numeric">{{ formatBytes(c.bytes ?? 0) }}</span>
            <span
              v-if="c.itemCount"
              class="pv-numeric library__card-count"
            >{{ c.itemCount }} item{{ c.itemCount === 1 ? "" : "s" }}</span>
          </span>
        </button>
      </li>
    </ul>

    <PvDialog
      v-model:open="drawerOpen"
      :aria-label="selected?.title || 'Capture'"
    >
      <template #title>
        {{ selected?.title || selected?.url || "Capture" }}
      </template>
      <PvState
        v-if="manifestLoading"
        state="loading"
      />
      <div
        v-else-if="manifest"
        class="library__detail"
      >
        <div
          v-if="previewUrl && previewKind"
          class="library__preview"
        >
          <video
            v-if="previewKind === 'video'"
            :src="previewUrl"
            controls
            preload="metadata"
          />
          <audio
            v-else-if="previewKind === 'audio'"
            :src="previewUrl"
            controls
          />
          <img
            v-else
            :src="previewUrl"
            :alt="selected?.title || 'capture preview'"
          >
        </div>
        <dl class="library__facts">
          <dt>Source</dt>
          <dd class="pv-mono">
            {{ manifest.url }}
          </dd>
          <dt>Site</dt>
          <dd>{{ manifest.site || "—" }}</dd>
          <dt>Captured</dt>
          <dd>{{ manifest.capturedAt || "—" }}</dd>
        </dl>
        <h3 class="library__section">
          Items
        </h3>
        <ul class="library__items">
          <li
            v-for="(item, i) in manifest.items ?? []"
            :key="i"
          >
            <button
              v-if="item.downloadedPath && kindOf(item.downloadedPath)"
              class="library__item-preview"
              @click="loadPreview(item.downloadedPath!)"
            >
              {{ item.title || item.downloadedPath }}
            </button>
            <span v-else>{{ item.title || item.downloadedPath || item.url }}</span>
            <span
              v-if="item.sha256"
              class="pv-mono library__hash"
              :title="item.sha256"
            >{{ item.sha256.slice(0, 12) }}…</span>
          </li>
        </ul>
        <template v-if="manifest.citations?.length">
          <h3 class="library__section">
            Citations
          </h3>
          <ul class="library__citations">
            <li
              v-for="(cit, i) in manifest.citations"
              :key="i"
            >
              <code class="pv-mono library__citation">{{ cit.reference }}</code>
            </li>
          </ul>
        </template>
      </div>
      <template #actions>
        <PvButton @click="drawerOpen = false">
          Close
        </PvButton>
      </template>
    </PvDialog>
  </div>
</template>

<style scoped>
.library {
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-4);
  max-width: 72rem;
}
.library__title {
  margin: 0;
  font-family: var(--pv-font-display);
  font-size: 1.5rem;
}
.library__toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--pv-space-3);
  flex-wrap: wrap;
}
.library__search {
  display: flex;
  align-items: center;
  gap: var(--pv-space-2);
  flex: 1;
  min-width: 16rem;
}
.library__sr {
  position: absolute;
  width: 1px;
  height: 1px;
  overflow: hidden;
  clip: rect(0 0 0 0);
  white-space: nowrap;
}
.library__search-input {
  flex: 1;
  background: var(--pv-surface-1);
  border: 1px solid var(--pv-border-strong);
  border-radius: var(--pv-radius-sm);
  color: var(--pv-text);
  font-size: 0.875rem;
  padding: var(--pv-space-2) var(--pv-space-3);
}
.library__search-input:focus-visible {
  outline: 2px solid var(--pv-accent);
  outline-offset: 2px;
}
.library__actions {
  display: flex;
  align-items: center;
  gap: var(--pv-space-2);
}
.library__message,
.library__verify,
.library__truncated {
  margin: 0;
  font-size: 0.875rem;
  color: var(--pv-text-muted);
}
.library__verify-clear {
  background: none;
  border: none;
  color: var(--pv-accent);
  cursor: pointer;
  font-size: 0.8125rem;
  margin-left: var(--pv-space-2);
  text-decoration: underline;
}
.library__grid {
  list-style: none;
  margin: 0;
  padding: 0;
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(15rem, 1fr));
  gap: var(--pv-space-3);
}
.library__card {
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-2);
  width: 100%;
  text-align: left;
  background: var(--pv-bg-elevated);
  border: 1px solid var(--pv-border-subtle);
  border-radius: var(--pv-radius-lg);
  color: var(--pv-text);
  cursor: pointer;
  padding: var(--pv-space-4);
}
.library__card:hover {
  border-color: var(--pv-border-strong);
  background: var(--pv-surface-1);
}
.library__card:focus-visible {
  outline: 2px solid var(--pv-accent);
  outline-offset: 2px;
}
.library__card-title {
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.library__card-meta {
  display: flex;
  align-items: center;
  gap: var(--pv-space-2);
  flex-wrap: wrap;
  font-size: 0.75rem;
  color: var(--pv-text-faint);
}
.library__detail {
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-3);
}
.library__preview video,
.library__preview img {
  width: 100%;
  border-radius: var(--pv-radius-sm);
  background: #000;
}
.library__facts {
  display: grid;
  grid-template-columns: auto 1fr;
  gap: var(--pv-space-1) var(--pv-space-3);
  margin: 0;
  font-size: 0.875rem;
}
.library__facts dt {
  color: var(--pv-text-faint);
}
.library__facts dd {
  margin: 0;
  color: var(--pv-text-muted);
  overflow-wrap: anywhere;
}
.library__section {
  margin: var(--pv-space-2) 0 0;
  font-size: 0.8125rem;
  text-transform: uppercase;
  letter-spacing: 0.04em;
  color: var(--pv-text-faint);
}
.library__items,
.library__citations {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-2);
  font-size: 0.875rem;
}
.library__items li {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--pv-space-2);
}
.library__item-preview {
  background: none;
  border: none;
  color: var(--pv-accent);
  cursor: pointer;
  text-align: left;
  text-decoration: underline;
  font-size: 0.875rem;
  padding: 0;
}
.library__hash {
  color: var(--pv-text-faint);
  font-size: 0.75rem;
}
.library__citation {
  color: var(--pv-text-muted);
  font-size: 0.8125rem;
  overflow-wrap: anywhere;
}
</style>