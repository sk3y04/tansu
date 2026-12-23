<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { api, eventStream } from "../api/client";
import PeEmpty from "../components/PeEmpty.vue";
import PeIcon from "../components/PeIcon.vue";
import PeState from "../components/PeState.vue";
import { useAppState, useViewInspector } from "../composables/useAppState";
import { useCopy } from "../composables/useCopy";
import {
  apiErrorMessage,
  formatBytes,
  formatDateShort,
  formatTimestamp,
} from "../composables/useFormat";

useViewInspector();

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
  reference: string;
  markdown?: string;
}

interface CaptureManifest {
  id: string;
  url?: string;
  site?: string;
  capturedAt?: string;
  items: ManifestItem[];
  checksums?: Record<string, string>;
  citations?: Citation[];
}

interface VaultCollection {
  name: string;
  revisions?: number;
  captures?: number;
}

interface VaultBackup {
  name: string;
  sha256: string;
  bytes: number;
  createdAt: string;
}

interface VerifyResult {
  verified: number;
  failed: { id: string; reason: string }[];
  missing: string[];
}

const { density, triggerVaultVerify, refreshVaultSummary } = useAppState();
const { copiedKey, copy } = useCopy();

const captures = ref<VaultCapture[]>([]);
const totalBytes = ref(0);
const truncated = ref(false);
const loading = ref(true);
const loadError = ref("");

const vaultCollections = ref<VaultCollection[]>([]);
const vaultRevisions = ref<string[]>([]);
const backups = ref<VaultBackup[]>([]);

const treeFilter = ref<string>("all"); // "all" | "site:<name>" | "backups"
const viewMode = ref<"list" | "grid">("list");
const searchInput = ref("");
const activeSearchQuery = ref("");
const searchBackend = ref("");
const searching = ref(false);

const selectedId = ref<string | null>(null);
const manifest = ref<CaptureManifest | null>(null);
const manifestLoading = ref(false);
const manifestError = ref("");
const activeManifestItemIdx = ref(0);

const previewUrl = ref<string | null>(null);
const previewKind = ref<"video" | "audio" | "image" | null>(null);

const verifying = ref(false);
const verifyResult = ref<VerifyResult | null>(null);
const backingUp = ref(false);
const notice = ref("");
const noticeError = ref("");

const openSections = ref({
  info: true,
  provenance: true,
  items: true,
  citations: true,
  backups: false,
});

function toggleSection(key: keyof typeof openSections.value): void {
  openSections.value[key] = !openSections.value[key];
}

const siteFacets = computed(() => {
  const counts = new Map<string, number>();
  for (const c of captures.value) {
    const key = c.site || "unknown";
    counts.set(key, (counts.get(key) ?? 0) + 1);
  }
  return Array.from(counts.entries())
    .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
    .map(([site, count]) => ({ site, count }));
});

const filteredCaptures = computed(() => {
  const q = activeSearchQuery.value ? "" : searchInput.value.trim().toLowerCase();
  return captures.value.filter((c) => {
    if (treeFilter.value.startsWith("site:")) {
      const want = treeFilter.value.slice(5);
      if ((c.site || "unknown") !== want) return false;
    }
    if (q) {
      const hay = `${c.title ?? ""} ${c.url ?? ""} ${c.site ?? ""} ${c.id}`.toLowerCase();
      if (!hay.includes(q)) return false;
    }
    return true;
  });
});

const selectedCapture = computed<VaultCapture | null>(() => {
  if (selectedId.value) {
    const found = captures.value.find((c) => c.id === selectedId.value);
    if (found) return found;
  }
  return filteredCaptures.value[0] ?? null;
});

const activeManifestItem = computed<ManifestItem | null>(() => {
  const items = manifest.value?.items ?? [];
  return items[activeManifestItemIdx.value] ?? items[0] ?? null;
});

async function loadVault(): Promise<void> {
  loading.value = captures.value.length === 0;
  loadError.value = "";
  activeSearchQuery.value = "";
  searchBackend.value = "";
  const [vaultRes, colRes, bkRes] = await Promise.all([
    api.GET("/api/v1/vault", { params: { query: { limit: 50 } } }),
    api.GET("/api/v1/vault/collections"),
    api.GET("/api/v1/vault/backups"),
  ]);
  loading.value = false;

  if (!vaultRes.response.ok || !vaultRes.data) {
    loadError.value = apiErrorMessage(
      vaultRes.response.status,
      vaultRes.error,
      `Could not load vault (${vaultRes.response.status})`,
    );
    return;
  }
  const vBody = vaultRes.data as unknown as {
    captures?: VaultCapture[];
    totalBytes?: number;
    truncated?: boolean;
  };
  captures.value = vBody.captures ?? [];
  totalBytes.value = vBody.totalBytes ?? 0;
  truncated.value = Boolean(vBody.truncated);

  if (colRes.response.ok && colRes.data) {
    const cBody = colRes.data as unknown as {
      collections?: VaultCollection[];
      revisions?: string[];
    };
    vaultCollections.value = cBody.collections ?? [];
    vaultRevisions.value = cBody.revisions ?? [];
  }
  if (bkRes.response.ok && bkRes.data) {
    const bBody = bkRes.data as unknown as { backups?: VaultBackup[] };
    backups.value = bBody.backups ?? [];
  }

  if (captures.value.length > 0 && !captures.value.some((c) => c.id === selectedId.value)) {
    void selectCapture(captures.value[0]);
  } else if (captures.value.length === 0) {
    selectedId.value = null;
    manifest.value = null;
    resetPreview();
  }
}

async function runServerSearch(): Promise<void> {
  const q = searchInput.value.trim();
  if (!q) {
    await loadVault();
    return;
  }
  searching.value = true;
  loadError.value = "";
  const { data, error, response } = await api.GET("/api/v1/vault/search", {
    params: { query: { q, limit: 50 } },
  });
  searching.value = false;
  if (!response.ok || !data) {
    loadError.value = apiErrorMessage(response.status, error, `Search failed (${response.status})`);
    return;
  }
  const body = data as unknown as { results?: VaultCapture[]; searchBackend?: string };
  captures.value = body.results ?? [];
  searchBackend.value = body.searchBackend ?? "";
  activeSearchQuery.value = q;
  truncated.value = false;
  if (captures.value.length > 0) {
    void selectCapture(captures.value[0]);
  } else {
    selectedId.value = null;
    manifest.value = null;
    resetPreview();
  }
}

function clearSearch(): void {
  searchInput.value = "";
  activeSearchQuery.value = "";
  void loadVault();
}

function resetPreview(): void {
  if (previewUrl.value) URL.revokeObjectURL(previewUrl.value);
  previewUrl.value = null;
  previewKind.value = null;
}

function fileIdFor(relPath: string): string {
  const bytes = new TextEncoder().encode("downloads:" + relPath);
  let bin = "";
  bytes.forEach((b) => (bin += String.fromCharCode(b)));
  return btoa(bin).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

function mediaKindOf(path: string): "video" | "audio" | "image" | null {
  const ext = (path.split(".").pop() || "").toLowerCase();
  if (["mp4", "webm", "mkv", "mov", "avi", "m4v"].includes(ext)) return "video";
  if (["mp3", "m4a", "flac", "ogg", "wav", "opus", "aac"].includes(ext)) return "audio";
  if (["png", "jpg", "jpeg", "gif", "webp", "svg", "avif"].includes(ext)) return "image";
  return null;
}

async function loadPreview(relPath: string): Promise<void> {
  resetPreview();
  const kind = mediaKindOf(relPath);
  if (!kind) return;
  const { url, headers } = eventStream(`/api/v1/files/${fileIdFor(relPath)}/raw`);
  try {
    const res = await fetch(url, { headers });
    if (!res.ok) return;
    previewUrl.value = URL.createObjectURL(await res.blob());
    previewKind.value = kind;
  } catch {
    /* ignore preview fetch failure */
  }
}

async function selectCapture(c: VaultCapture): Promise<void> {
  selectedId.value = c.id;
  manifest.value = null;
  manifestError.value = "";
  manifestLoading.value = true;
  activeManifestItemIdx.value = 0;
  resetPreview();

  const { data, error, response } = await api.GET("/api/v1/vault/captures/{id}/manifest", {
    params: { path: { id: c.id } },
  });
  manifestLoading.value = false;
  if (!response.ok || !data) {
    manifestError.value = apiErrorMessage(
      response.status,
      error,
      `Manifest unavailable (${response.status})`,
    );
    return;
  }
  const m = data as unknown as CaptureManifest;
  manifest.value = m;
  const firstIdx = m.items.findIndex((i) => i.downloadedPath && mediaKindOf(i.downloadedPath));
  if (firstIdx >= 0) {
    activeManifestItemIdx.value = firstIdx;
    await loadPreview(m.items[firstIdx].downloadedPath!);
  }
}

function selectManifestItem(idx: number): void {
  activeManifestItemIdx.value = idx;
  const it = manifest.value?.items[idx];
  if (it?.downloadedPath) {
    void loadPreview(it.downloadedPath);
  } else {
    resetPreview();
  }
}

async function runVerify(): Promise<void> {
  verifying.value = true;
  notice.value = "";
  noticeError.value = "";
  const { data, error, response } = await api.POST("/api/v1/vault/verify");
  verifying.value = false;
  if (!response.ok || !data) {
    noticeError.value = apiErrorMessage(response.status, error, `Verify failed (${response.status})`);
    return;
  }
  verifyResult.value = data as unknown as VerifyResult;
}

async function runBackup(): Promise<void> {
  backingUp.value = true;
  notice.value = "";
  noticeError.value = "";
  const { data, error, response } = await api.POST("/api/v1/vault/backup");
  backingUp.value = false;
  if (!response.ok || !data) {
    noticeError.value = apiErrorMessage(response.status, error, `Backup failed (${response.status})`);
    return;
  }
  const b = data as unknown as VaultBackup;
  notice.value = `Created backup ${b.name} (${formatBytes(b.bytes)})`;
  await loadVault();
  await refreshVaultSummary();
}

watch(triggerVaultVerify, () => {
  void runVerify();
});

onMounted(() => {
  void loadVault();
});

onBeforeUnmount(() => {
  resetPreview();
});
</script>

<template>
  <div class="lib-root">
    <!-- Toolbar controls -->
    <Teleport to="#pe-toolbar-controls">
      <form
        class="lib-search-form"
        @submit.prevent="runServerSearch"
      >
        <div class="pe-search-wrap lib-search-input">
          <PeIcon
            name="search"
            :size="13"
            class="pe-search-icon"
          />
          <input
            v-model="searchInput"
            class="pe-input pe-input-sm"
            type="text"
            placeholder="Search library..."
            aria-label="Search library"
          >
          <button
            v-if="searchInput || activeSearchQuery"
            type="button"
            class="pe-search-clear"
            aria-label="Clear search"
            @click="clearSearch"
          >
            <PeIcon
              name="close"
              :size="12"
            />
          </button>
        </div>
        <button
          type="submit"
          class="pe-btn-secondary pe-btn-sm"
          :disabled="searching"
        >
          <PeIcon
            name="search"
            :size="13"
          />
          <span>{{ searching ? "Searching..." : "Search" }}</span>
        </button>
      </form>
      <span class="pe-toolbar-sep" />
      <div
        class="pe-seg-group"
        role="group"
        aria-label="Row density"
      >
        <button
          type="button"
          :class="['pe-seg-btn', { 'pe-seg-btn--active': density === 'compact' }]"
          title="Compact rows (28px)"
          @click="density = 'compact'"
        >
          <PeIcon
            name="rows-compact"
            :size="12"
          />
          <span>Compact</span>
        </button>
        <button
          type="button"
          :class="['pe-seg-btn', { 'pe-seg-btn--active': density === 'comfortable' }]"
          title="Comfortable rows (38px)"
          @click="density = 'comfortable'"
        >
          <PeIcon
            name="rows-comfortable"
            :size="12"
          />
          <span>Comfortable</span>
        </button>
      </div>
      <div
        class="pe-seg-group"
        role="group"
        aria-label="Layout mode"
      >
        <button
          type="button"
          :class="['pe-seg-btn', { 'pe-seg-btn--active': viewMode === 'list' }]"
          @click="viewMode = 'list'"
        >
          <PeIcon
            name="list"
            :size="12"
          />
          <span>List</span>
        </button>
        <button
          type="button"
          :class="['pe-seg-btn', { 'pe-seg-btn--active': viewMode === 'grid' }]"
          @click="viewMode = 'grid'"
        >
          <PeIcon
            name="grid"
            :size="12"
          />
          <span>Grid</span>
        </button>
      </div>
      <span class="pe-toolbar-sep" />
      <button
        type="button"
        class="pe-btn-secondary pe-btn-sm"
        title="Verify vault checksums and integrity"
        :disabled="verifying"
        @click="runVerify"
      >
        <PeIcon
          name="shield"
          :size="13"
        />
        <span>{{ verifying ? "Verifying..." : "Verify" }}</span>
      </button>
      <button
        type="button"
        class="pe-btn-ghost pe-btn-sm"
        :disabled="backingUp"
        @click="runBackup"
      >
        <PeIcon
          name="archive"
          :size="13"
        />
        <span>{{ backingUp ? "Backing up..." : "Backup" }}</span>
      </button>
    </Teleport>

    <!-- Slim 184px Zotero-style left tree -->
    <aside
      class="lib-tree"
      aria-label="Library filters"
    >
      <div class="pe-nav-group-label">
        Vault
      </div>
      <button
        type="button"
        :class="['pe-nav-item', { 'pe-nav-active': treeFilter === 'all' }]"
        @click="treeFilter = 'all'"
      >
        <span class="lib-tree-main">
          <PeIcon
            name="library"
            :size="13"
          />
          <span>All captures</span>
        </span>
        <span class="pe-tabular lib-tree-count">{{ captures.length }}</span>
      </button>
      <button
        type="button"
        :class="['pe-nav-item', { 'pe-nav-active': treeFilter === 'backups' }]"
        @click="treeFilter = 'backups'"
      >
        <span class="lib-tree-main">
          <PeIcon
            name="archive"
            :size="13"
          />
          <span>Backups</span>
        </span>
        <span class="pe-tabular lib-tree-count">{{ backups.length }}</span>
      </button>

      <template v-if="siteFacets.length">
        <div
          class="pe-nav-group-label"
          style="margin-top: 12px"
        >
          By site
        </div>
        <button
          v-for="sf in siteFacets"
          :key="sf.site"
          type="button"
          :class="['pe-nav-item', { 'pe-nav-active': treeFilter === `site:${sf.site}` }]"
          @click="treeFilter = `site:${sf.site}`"
        >
          <span class="pe-truncate">{{ sf.site }}</span>
          <span class="pe-tabular lib-tree-count">{{ sf.count }}</span>
        </button>
      </template>

      <template v-if="vaultCollections.length">
        <div
          class="pe-nav-group-label"
          style="margin-top: 12px"
        >
          Archive collections
        </div>
        <div
          v-for="vc in vaultCollections"
          :key="vc.name"
          class="lib-tree-static"
        >
          <span class="pe-truncate">{{ vc.name }}</span>
          <span class="pe-tabular lib-tree-count">{{ vaultRevisions.length }}</span>
        </div>
      </template>

      <div class="lib-tree-footer pe-tabular">
        <div>Total {{ formatBytes(totalBytes) }}</div>
        <div v-if="searchBackend">
          Engine: {{ searchBackend }}
        </div>
      </div>
    </aside>

    <!-- Center Ledger / Grid / Backups -->
    <div class="lib-main">
      <div
        v-if="notice || noticeError"
        :class="['lib-strip', { 'lib-strip--err': Boolean(noticeError) }]"
        role="status"
      >
        <span>{{ noticeError || notice }}</span>
        <button
          type="button"
          class="pe-btn-ghost pe-btn-sm"
          @click="notice = ''; noticeError = ''"
        >
          Dismiss
        </button>
      </div>

      <div
        v-if="verifyResult"
        class="lib-strip"
        role="status"
      >
        <div class="lib-verify-counts pe-tabular">
          <span style="color: var(--ok)">{{ verifyResult.verified }} verified</span>
          <span
            v-if="verifyResult.failed.length"
            style="color: var(--err)"
          >{{ verifyResult.failed.length }} failed</span>
          <span
            v-if="verifyResult.missing.length"
            style="color: var(--warn)"
          >{{ verifyResult.missing.length }} missing</span>
        </div>
        <button
          type="button"
          class="pe-btn-ghost pe-btn-sm"
          @click="verifyResult = null"
        >
          Dismiss
        </button>
      </div>

      <div
        v-if="truncated && treeFilter !== 'backups'"
        class="lib-strip lib-strip--muted"
      >
        <span>Showing the 50 most recent captures. Use Search to query older records.</span>
      </div>

      <div class="lib-scroll">
        <!-- Backups view -->
        <template v-if="treeFilter === 'backups'">
          <PeEmpty
            v-if="backups.length === 0"
            icon="archive"
            title="No vault backups yet"
            hint="Use Backup in the toolbar to create a verified tar.gz snapshot of the vault."
          />
          <table
            v-else
            class="pe-table"
          >
            <thead>
              <tr>
                <th>Archive name</th>
                <th
                  class="pe-num-col"
                  style="width: 100px"
                >
                  Size
                </th>
                <th
                  class="pe-num-col"
                  style="width: 160px"
                >
                  Created
                </th>
                <th>SHA-256</th>
                <th
                  class="pe-num-col"
                  style="width: 80px"
                >
                  Action
                </th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="b in backups"
                :key="b.name"
              >
                <td class="pe-mono">
                  {{ b.name }}
                </td>
                <td class="pe-num-col">
                  {{ formatBytes(b.bytes) }}
                </td>
                <td class="pe-num-col lib-muted">
                  {{ formatTimestamp(b.createdAt) }}
                </td>
                <td
                  class="pe-mono lib-muted pe-truncate"
                  style="max-width: 280px"
                  :title="b.sha256"
                >
                  {{ b.sha256 }}
                </td>
                <td class="pe-num-col">
                  <button
                    type="button"
                    :class="['pe-btn-ghost pe-btn-copy', { 'pe-btn-copy--done': copiedKey === `bk-${b.name}` }]"
                    @click="copy(`bk-${b.name}`, b.sha256)"
                  >
                    <PeIcon
                      :name="copiedKey === `bk-${b.name}` ? 'check' : 'copy'"
                      :size="11"
                    />
                    <span>{{ copiedKey === `bk-${b.name}` ? "Copied" : "Copy" }}</span>
                  </button>
                </td>
              </tr>
            </tbody>
          </table>
        </template>

        <!-- Captures ledger or grid -->
        <template v-else>
          <PeState
            v-if="loadError"
            state="error"
            :message="loadError"
            @retry="loadVault"
          />
          <PeState
            v-else-if="loading"
            state="loading"
            message="Loading vault..."
          />
          <PeEmpty
            v-else-if="filteredCaptures.length === 0"
            icon="library"
            :title="activeSearchQuery ? 'No matching captures' : 'Vault is empty'"
            :hint="activeSearchQuery ? 'Try a different query or clear the filter.' : 'Archive a URL in Capture or sync a collection to populate the vault.'"
          />
          <table
            v-else-if="viewMode === 'list'"
            class="pe-table"
          >
            <thead>
              <tr>
                <th>Title</th>
                <th style="width: 110px">
                  Site
                </th>
                <th
                  class="pe-num-col"
                  style="width: 72px"
                >
                  Items
                </th>
                <th
                  class="pe-num-col"
                  style="width: 96px"
                >
                  Size
                </th>
                <th
                  class="pe-num-col"
                  style="width: 108px"
                >
                  Captured
                </th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="c in filteredCaptures"
                :key="c.id"
                :class="['lib-row', { 'pe-row-selected': selectedCapture?.id === c.id }]"
                tabindex="0"
                @click="selectCapture(c)"
                @keydown.enter.self="selectCapture(c)"
                @keydown.space.prevent.self="selectCapture(c)"
              >
                <td class="lib-cell-title pe-truncate">
                  {{ c.title || c.url || c.id }}
                </td>
                <td class="lib-muted">
                  {{ c.site || "—" }}
                </td>
                <td class="pe-num-col lib-muted">
                  {{ c.itemCount ?? 0 }}
                </td>
                <td class="pe-num-col">
                  {{ formatBytes(c.bytes) }}
                </td>
                <td class="pe-num-col lib-muted">
                  {{ formatDateShort(c.capturedAt) }}
                </td>
              </tr>
            </tbody>
          </table>

          <div
            v-else
            class="lib-grid"
          >
            <button
              v-for="c in filteredCaptures"
              :key="c.id"
              type="button"
              :class="['lib-tile', { 'lib-tile--selected': selectedCapture?.id === c.id }]"
              @click="selectCapture(c)"
            >
              <div class="lib-tile-title">
                {{ c.title || c.url || c.id }}
              </div>
              <div class="lib-tile-site">
                {{ c.site || "capture" }}
              </div>
              <div class="lib-tile-foot pe-tabular">
                <span>{{ formatBytes(c.bytes) }}</span>
                <span>{{ c.itemCount ?? 0 }} items</span>
              </div>
            </button>
          </div>
        </template>
      </div>
    </div>

    <!-- Contextual Right Inspector with collapsible accordions -->
    <Teleport to="#pe-inspector-content">
      <div class="pe-insp-body">
        <template v-if="selectedCapture">
          <div class="pe-insp-header">
            {{ selectedCapture.title || selectedCapture.url || selectedCapture.id }}
          </div>

          <div
            v-if="previewUrl && previewKind"
            class="lib-preview"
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
              :alt="selectedCapture.title || 'Capture preview'"
            >
          </div>

          <div
            v-if="manifestLoading"
            class="lib-insp-muted"
          >
            Loading manifest...
          </div>
          <div
            v-else-if="manifestError"
            class="lib-insp-err"
          >
            {{ manifestError }}
          </div>

          <!-- Capture Info accordion -->
          <div class="pe-accordion">
            <button
              type="button"
              class="pe-accordion-btn"
              @click="toggleSection('info')"
            >
              <PeIcon
                :name="openSections.info ? 'chevron-down' : 'chevron-right'"
                :size="13"
              />
              <span>Capture info</span>
            </button>
            <div
              v-if="openSections.info"
              class="pe-accordion-body"
            >
              <div class="pe-kv-grid">
                <span class="pe-kv-k">Capture ID</span>
                <span class="pe-kv-v pe-mono pe-truncate">{{ selectedCapture.id }}</span>
                <span class="pe-kv-k">Site</span>
                <span class="pe-kv-v">{{ selectedCapture.site || "—" }}</span>
                <span class="pe-kv-k">Items</span>
                <span class="pe-kv-v pe-tabular">{{ manifest?.items.length ?? selectedCapture.itemCount ?? 0 }}</span>
                <span class="pe-kv-k">Size</span>
                <span class="pe-kv-v pe-tabular">{{ formatBytes(selectedCapture.bytes) }}</span>
                <span class="pe-kv-k">Captured</span>
                <span class="pe-kv-v pe-tabular">{{ formatTimestamp(selectedCapture.capturedAt) }}</span>
              </div>
            </div>
          </div>

          <!-- Provenance & Hash accordion -->
          <div class="pe-accordion">
            <button
              type="button"
              class="pe-accordion-btn"
              @click="toggleSection('provenance')"
            >
              <PeIcon
                :name="openSections.provenance ? 'chevron-down' : 'chevron-right'"
                :size="13"
              />
              <span>Provenance and hash</span>
            </button>
            <div
              v-if="openSections.provenance"
              class="pe-accordion-body pe-form-stack"
            >
              <div v-if="activeManifestItem?.downloadedPath">
                <div class="pe-label-row">
                  <span
                    class="pe-label"
                    style="margin: 0"
                  >Relative path</span>
                  <button
                    type="button"
                    :class="['pe-btn-ghost pe-btn-copy', { 'pe-btn-copy--done': copiedKey === 'lib-path' }]"
                    @click="copy('lib-path', activeManifestItem.downloadedPath)"
                  >
                    <PeIcon
                      :name="copiedKey === 'lib-path' ? 'check' : 'copy'"
                      :size="11"
                    />
                    <span>{{ copiedKey === "lib-path" ? "Copied" : "Copy" }}</span>
                  </button>
                </div>
                <div class="pe-mono-box">
                  {{ activeManifestItem.downloadedPath }}
                </div>
              </div>

              <div v-if="activeManifestItem?.sha256">
                <div class="pe-label-row">
                  <span
                    class="pe-label"
                    style="margin: 0"
                  >SHA-256</span>
                  <button
                    type="button"
                    :class="['pe-btn-ghost pe-btn-copy', { 'pe-btn-copy--done': copiedKey === 'lib-sha' }]"
                    @click="copy('lib-sha', activeManifestItem.sha256)"
                  >
                    <PeIcon
                      :name="copiedKey === 'lib-sha' ? 'check' : 'copy'"
                      :size="11"
                    />
                    <span>{{ copiedKey === "lib-sha" ? "Copied" : "Copy" }}</span>
                  </button>
                </div>
                <div
                  class="pe-mono-box"
                  style="color: var(--ok)"
                >
                  {{ activeManifestItem.sha256 }}
                </div>
              </div>

              <div>
                <div class="pe-label-row">
                  <span
                    class="pe-label"
                    style="margin: 0"
                  >Source URI</span>
                  <button
                    type="button"
                    :class="['pe-btn-ghost pe-btn-copy', { 'pe-btn-copy--done': copiedKey === 'lib-url' }]"
                    @click="copy('lib-url', manifest?.url || selectedCapture.url || '')"
                  >
                    <PeIcon
                      :name="copiedKey === 'lib-url' ? 'check' : 'copy'"
                      :size="11"
                    />
                    <span>{{ copiedKey === "lib-url" ? "Copied" : "Copy" }}</span>
                  </button>
                </div>
                <div class="pe-mono-box">
                  {{ manifest?.url || selectedCapture.url || "—" }}
                </div>
              </div>
            </div>
          </div>

          <!-- Manifest items accordion -->
          <div
            v-if="manifest"
            class="pe-accordion"
          >
            <button
              type="button"
              class="pe-accordion-btn"
              @click="toggleSection('items')"
            >
              <PeIcon
                :name="openSections.items ? 'chevron-down' : 'chevron-right'"
                :size="13"
              />
              <span>Items ({{ manifest.items.length }})</span>
            </button>
            <div
              v-if="openSections.items"
              class="pe-accordion-body"
            >
              <div
                v-if="manifest.items.length === 0"
                class="lib-insp-muted"
              >
                No recorded items in manifest.
              </div>
              <div
                v-else
                class="lib-item-list"
              >
                <button
                  v-for="(it, idx) in manifest.items"
                  :key="idx"
                  type="button"
                  :class="['lib-item-row', { 'lib-item-row--active': idx === activeManifestItemIdx }]"
                  @click="selectManifestItem(idx)"
                >
                  <span class="pe-mono pe-truncate">{{ it.downloadedPath || it.title || it.url || `item-${idx}` }}</span>
                  <span class="pe-tabular lib-item-size">{{ formatBytes(it.bytes) }}</span>
                </button>
              </div>
            </div>
          </div>

          <!-- Citations accordion -->
          <div
            v-if="manifest?.citations?.length"
            class="pe-accordion"
          >
            <button
              type="button"
              class="pe-accordion-btn"
              @click="toggleSection('citations')"
            >
              <PeIcon
                :name="openSections.citations ? 'chevron-down' : 'chevron-right'"
                :size="13"
              />
              <span>Citations ({{ manifest.citations.length }})</span>
            </button>
            <div
              v-if="openSections.citations"
              class="pe-accordion-body pe-form-stack"
            >
              <div
                v-for="(cit, idx) in manifest.citations"
                :key="idx"
              >
                <div class="pe-label-row">
                  <span
                    class="pe-label"
                    style="margin: 0"
                  >{{ cit.collection || "Vault" }}</span>
                  <button
                    type="button"
                    :class="['pe-btn-ghost pe-btn-copy', { 'pe-btn-copy--done': copiedKey === `cit-${idx}` }]"
                    @click="copy(`cit-${idx}`, cit.markdown || cit.reference)"
                  >
                    <PeIcon
                      :name="copiedKey === `cit-${idx}` ? 'check' : 'copy'"
                      :size="11"
                    />
                    <span>{{ copiedKey === `cit-${idx}` ? "Copied" : "Copy" }}</span>
                  </button>
                </div>
                <div class="pe-mono-box">
                  {{ cit.reference }}
                </div>
              </div>
            </div>
          </div>
        </template>

        <div
          v-else
          class="lib-insp-muted"
        >
          Select a capture from the vault to inspect provenance, checksums, and media preview.
        </div>
      </div>
    </Teleport>
  </div>
</template>

<style scoped>
.lib-root {
  display: flex;
  height: 100%;
  min-height: 0;
}

.lib-search-form {
  display: flex;
  align-items: center;
  gap: 6px;
}

.lib-search-input {
  width: 164px;
}

.lib-tree {
  width: 184px;
  flex-shrink: 0;
  border-right: 1px solid var(--hairline);
  background: var(--bg-chrome);
  padding: 10px 0;
  display: flex;
  flex-direction: column;
  overflow-y: auto;
}

.lib-tree-count {
  font-size: 11.5px;
  color: var(--text-3);
  flex-shrink: 0;
}

.lib-tree-main {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.lib-tree-static {
  height: 28px;
  padding: 0 14px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  color: var(--text-2);
  font-size: 13px;
}

.lib-tree-footer {
  margin-top: auto;
  padding: 12px 14px 4px;
  border-top: 1px solid var(--hairline);
  font-size: 12px;
  color: var(--text-3);
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.lib-main {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  min-height: 0;
}

.lib-strip {
  padding: 6px 14px;
  border-bottom: 1px solid var(--hairline);
  background: var(--bg-elevated);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  font-size: 12px;
  flex-shrink: 0;
}

.lib-strip--err {
  color: var(--err);
}

.lib-strip--muted {
  color: var(--text-3);
}

.lib-verify-counts {
  display: flex;
  gap: 14px;
}

.lib-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
}

.lib-row {
  cursor: pointer;
}

.lib-cell-title {
  font-weight: 500;
  max-width: 340px;
}

.lib-muted {
  color: var(--text-2);
}

.lib-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(240px, 1fr));
}

.lib-tile {
  padding: 14px;
  border: none;
  border-right: 1px solid var(--hairline);
  border-bottom: 1px solid var(--hairline);
  border-radius: 0;
  background: var(--bg-canvas);
  cursor: pointer;
  text-align: left;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.lib-tile:hover {
  background: var(--bg-elevated);
}

.lib-tile--selected {
  background: var(--bg-selected);
}

.lib-tile-title {
  font-weight: 500;
  color: var(--text-1);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.lib-tile-site {
  font-size: 12px;
  color: var(--text-2);
}

.lib-tile-foot {
  display: flex;
  justify-content: space-between;
  font-size: 12px;
  color: var(--text-3);
  margin-top: 4px;
}

.lib-preview {
  margin-bottom: 12px;
  background: #000;
  border: 1px solid var(--hairline);
}

.lib-preview video,
.lib-preview img {
  display: block;
  width: 100%;
  max-height: 180px;
  object-fit: contain;
}

.lib-preview audio {
  display: block;
  width: 100%;
}

.lib-insp-muted {
  font-size: 12px;
  color: var(--text-3);
  margin-bottom: 10px;
}

.lib-insp-err {
  font-size: 12px;
  color: var(--err);
  margin-bottom: 10px;
}

.lib-item-list {
  display: flex;
  flex-direction: column;
  border-top: 1px solid var(--hairline);
}

.lib-item-row {
  width: 100%;
  padding: 6px 4px;
  border: none;
  border-bottom: 1px solid var(--hairline);
  border-radius: 0;
  background: transparent;
  cursor: pointer;
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
  text-align: left;
  color: var(--text-2);
}

.lib-item-row:hover {
  background: var(--bg-elevated);
  color: var(--text-1);
}

.lib-item-row--active {
  background: var(--bg-selected);
  color: var(--text-1);
}

.lib-item-size {
  font-size: 11px;
  color: var(--text-3);
  flex-shrink: 0;
}

@media (max-width: 720px) {
  .lib-tree {
    display: none;
  }
}
</style>
