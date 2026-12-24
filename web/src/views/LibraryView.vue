<script setup lang="ts">
import { computed, onActivated, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { api, eventStream } from "../api/client";
import PeDialog from "../components/PeDialog.vue";
import PeEmpty from "../components/PeEmpty.vue";
import PeIcon from "../components/PeIcon.vue";
import PeSelect from "../components/PeSelect.vue";
import PeState from "../components/PeState.vue";
import { useAppState, useViewInspector } from "../composables/useAppState";
import { useCopy } from "../composables/useCopy";
import {
  apiErrorMessage,
  formatBytes,
  formatDateShort,
  formatTimestamp,
} from "../composables/useFormat";
import type { IconName } from "./views";

interface FileRoot {
  id: string;
  label: string;
  default?: boolean;
}

interface FileEntry {
  id: string;
  name: string;
  isDir: boolean;
  bytes?: number;
  mediaKind?: string;
}

interface FolderCrumb {
  id: string;
  name: string;
}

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

const {
  activeView,
  libraryTab,
  density,
  triggerVaultVerify,
  setLibraryTab,
  setView,
  openEncodeWithSource,
  refreshVaultSummary,
} = useAppState();
const { copiedKey, copy } = useCopy();

const isActive = computed(() => activeView.value === "library");

// --- Files / Downloads tab state (/api/v1/files) ---
const fileRoots = ref<FileRoot[]>([]);
const currentRootId = ref("downloads");
const dlStack = ref<FolderCrumb[]>([]);
const dlEntries = ref<FileEntry[]>([]);
const dlLoading = ref(true);
const dlError = ref("");
const dlSearch = ref("");
const selectedFile = ref<FileEntry | null>(null);
const dlPreviewUrl = ref<string | null>(null);
const dlPreviewKind = ref<"video" | "audio" | "image" | null>(null);
const newFolderOpen = ref(false);
const newFolderName = ref("");
const creatingFolder = ref(false);
const folderError = ref("");
const downloadingFile = ref(false);

const currentRootLabel = computed(
  () => fileRoots.value.find((r) => r.id === currentRootId.value)?.label ?? "Downloads",
);
const currentDlDirId = computed(() => dlStack.value[dlStack.value.length - 1]?.id ?? "");

const filteredDlEntries = computed(() => {
  const q = dlSearch.value.trim().toLowerCase();
  const list = dlEntries.value.filter((e) => !q || e.name.toLowerCase().includes(q));
  return [...list].sort((a, b) => {
    if (a.isDir !== b.isDir) return a.isDir ? -1 : 1;
    return a.name.localeCompare(b.name);
  });
});

function fileIcon(entry: FileEntry): IconName {
  if (entry.isDir) return "folder";
  if (entry.mediaKind === "video") return "video";
  if (entry.mediaKind === "audio") return "audio";
  if (entry.mediaKind === "image") return "image";
  return "file";
}

function resetDlPreview(): void {
  if (dlPreviewUrl.value) URL.revokeObjectURL(dlPreviewUrl.value);
  dlPreviewUrl.value = null;
  dlPreviewKind.value = null;
}

async function loadFileRoots(): Promise<void> {
  const { data, response } = await api.GET("/api/v1/files/roots");
  if (!response.ok || !data) return;
  const roots = (data as unknown as { roots?: FileRoot[] }).roots ?? [];
  if (roots.length === 0) return;
  fileRoots.value = roots;
  if (!roots.some((r) => r.id === currentRootId.value)) {
    const def = roots.find((r) => r.default) ?? roots[0];
    currentRootId.value = def.id;
  }
}

async function loadDownloads(rootId?: string, dirId?: string): Promise<void> {
  dlLoading.value = dlEntries.value.length === 0;
  dlError.value = "";
  const activeRoot = rootId || currentRootId.value;
  const query: { root?: string; dir?: string } = {};
  if (activeRoot && activeRoot !== "downloads") query.root = activeRoot;
  if (dirId) query.dir = dirId;
  const { data, error, response } = await api.GET("/api/v1/files", {
    params: query.root || query.dir ? { query } : undefined,
  });
  dlLoading.value = false;
  if (!response.ok || !data) {
    dlEntries.value = [];
    dlError.value = apiErrorMessage(response.status, error, `Could not list files (${response.status})`);
    return;
  }
  const body = data as unknown as { entries?: FileEntry[] };
  dlEntries.value = body.entries ?? [];
  if (selectedFile.value && !dlEntries.value.some((e) => e.id === selectedFile.value?.id)) {
    selectedFile.value = null;
    resetDlPreview();
  }
}

function selectDlRoot(root: FileRoot): void {
  if (root.id === currentRootId.value && dlStack.value.length === 0) return;
  currentRootId.value = root.id;
  dlStack.value = [];
  dlSearch.value = "";
  selectedFile.value = null;
  resetDlPreview();
  void loadDownloads(root.id);
}

function enterDlFolder(entry: FileEntry): void {
  if (!entry.isDir) return;
  dlStack.value = [...dlStack.value, { id: entry.id, name: entry.name }];
  selectedFile.value = null;
  resetDlPreview();
  void loadDownloads(currentRootId.value, entry.id);
}

function dlGoUp(): void {
  if (dlStack.value.length === 0) return;
  dlStack.value = dlStack.value.slice(0, -1);
  selectedFile.value = null;
  resetDlPreview();
  void loadDownloads(currentRootId.value, currentDlDirId.value || undefined);
}

function dlGoTo(idx: number): void {
  dlStack.value = idx < 0 ? [] : dlStack.value.slice(0, idx + 1);
  selectedFile.value = null;
  resetDlPreview();
  void loadDownloads(currentRootId.value, currentDlDirId.value || undefined);
}

async function selectDlEntry(entry: FileEntry): Promise<void> {
  selectedFile.value = entry;
  resetDlPreview();
  if (entry.isDir) return;
  const kind =
    entry.mediaKind === "video" || entry.mediaKind === "audio" || entry.mediaKind === "image"
      ? entry.mediaKind
      : mediaKindOf(entry.name);
  if (!kind) return;
  const { url, headers } = eventStream(`/api/v1/files/${encodeURIComponent(entry.id)}/raw`);
  try {
    const res = await fetch(url, { headers });
    if (!res.ok) return;
    dlPreviewUrl.value = URL.createObjectURL(await res.blob());
    dlPreviewKind.value = kind;
  } catch {
    /* ignore preview fetch failure */
  }
}

async function downloadRawFile(entry: FileEntry): Promise<void> {
  if (entry.isDir || downloadingFile.value) return;
  downloadingFile.value = true;
  const { url, headers } = eventStream(`/api/v1/files/${encodeURIComponent(entry.id)}/raw`);
  try {
    const res = await fetch(url, { headers });
    if (!res.ok) return;
    const blobUrl = URL.createObjectURL(await res.blob());
    const a = document.createElement("a");
    a.href = blobUrl;
    a.download = entry.name;
    a.click();
    URL.revokeObjectURL(blobUrl);
  } finally {
    downloadingFile.value = false;
  }
}

async function createDlFolder(): Promise<void> {
  const name = newFolderName.value.trim();
  if (!name || creatingFolder.value) return;
  creatingFolder.value = true;
  folderError.value = "";
  const body: { parent?: string; name: string } = { name };
  const parent = currentDlDirId.value || currentRootId.value;
  if (parent && parent !== "downloads") body.parent = parent;
  else if (currentDlDirId.value) body.parent = currentDlDirId.value;
  const { error, response } = await api.POST("/api/v1/files/folders", { body });
  creatingFolder.value = false;
  if (!response.ok) {
    folderError.value = apiErrorMessage(response.status, error, `Could not create folder (${response.status})`);
    return;
  }
  newFolderName.value = "";
  newFolderOpen.value = false;
  await loadDownloads(currentRootId.value, currentDlDirId.value || undefined);
}

// --- Vault & Backups state (/api/v1/vault) ---
const captures = ref<VaultCapture[]>([]);
const totalBytes = ref(0);
const truncated = ref(false);
const vaultLoading = ref(true);
const vaultError = ref("");
const backups = ref<VaultBackup[]>([]);

const siteFilter = ref<string>("all");
const viewMode = ref<"list" | "grid">("list");
const searchInput = ref("");
const activeSearchQuery = ref("");
const searchBackend = ref("");
const searching = ref(false);

const selectedCaptureId = ref<string | null>(null);
const manifest = ref<CaptureManifest | null>(null);
const manifestLoading = ref(false);
const manifestError = ref("");
const activeManifestItemIdx = ref(0);

const vaultPreviewUrl = ref<string | null>(null);
const vaultPreviewKind = ref<"video" | "audio" | "image" | null>(null);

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
});

function toggleSection(key: keyof typeof openSections.value): void {
  openSections.value[key] = !openSections.value[key];
}

const siteFilterOptions = computed<{ value: string; label: string }[]>(() => {
  const counts = new Map<string, number>();
  for (const c of captures.value) {
    const key = c.site || "unknown";
    counts.set(key, (counts.get(key) ?? 0) + 1);
  }
  const facets = Array.from(counts.entries())
    .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
    .map(([site, count]) => ({ value: site, label: `${site} (${count})` }));
  return [{ value: "all", label: `All sites (${captures.value.length})` }, ...facets];
});

const filteredCaptures = computed(() => {
  const q = activeSearchQuery.value ? "" : searchInput.value.trim().toLowerCase();
  return captures.value.filter((c) => {
    if (siteFilter.value !== "all" && (c.site || "unknown") !== siteFilter.value) return false;
    if (q) {
      const hay = `${c.title ?? ""} ${c.url ?? ""} ${c.site ?? ""} ${c.id}`.toLowerCase();
      if (!hay.includes(q)) return false;
    }
    return true;
  });
});

const selectedCapture = computed<VaultCapture | null>(() => {
  if (selectedCaptureId.value) {
    const found = captures.value.find((c) => c.id === selectedCaptureId.value);
    if (found) return found;
  }
  return filteredCaptures.value[0] ?? null;
});

const activeManifestItem = computed<ManifestItem | null>(() => {
  const items = manifest.value?.items ?? [];
  return items[activeManifestItemIdx.value] ?? items[0] ?? null;
});

const showInspectorPortal = computed(() => {
  if (!isActive.value) return false;
  if (libraryTab.value === "downloads") return Boolean(selectedFile.value);
  if (libraryTab.value === "vault") return Boolean(selectedCapture.value);
  return false;
});
useViewInspector(showInspectorPortal);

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

function resetVaultPreview(): void {
  if (vaultPreviewUrl.value) URL.revokeObjectURL(vaultPreviewUrl.value);
  vaultPreviewUrl.value = null;
  vaultPreviewKind.value = null;
}

async function loadVaultPreview(relPath: string): Promise<void> {
  resetVaultPreview();
  const kind = mediaKindOf(relPath);
  if (!kind) return;
  const { url, headers } = eventStream(`/api/v1/files/${fileIdFor(relPath)}/raw`);
  try {
    const res = await fetch(url, { headers });
    if (!res.ok) return;
    vaultPreviewUrl.value = URL.createObjectURL(await res.blob());
    vaultPreviewKind.value = kind;
  } catch {
    /* ignore */
  }
}

async function loadVault(): Promise<void> {
  vaultLoading.value = captures.value.length === 0;
  vaultError.value = "";
  activeSearchQuery.value = "";
  searchBackend.value = "";
  const [vaultRes, bkRes] = await Promise.all([
    api.GET("/api/v1/vault", { params: { query: { limit: 50 } } }),
    api.GET("/api/v1/vault/backups"),
  ]);
  vaultLoading.value = false;

  if (!vaultRes.response.ok || !vaultRes.data) {
    vaultError.value = apiErrorMessage(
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

  if (bkRes.response.ok && bkRes.data) {
    const bBody = bkRes.data as unknown as { backups?: VaultBackup[] };
    backups.value = bBody.backups ?? [];
  }

  if (captures.value.length > 0 && !captures.value.some((c) => c.id === selectedCaptureId.value)) {
    void selectCapture(captures.value[0]);
  } else if (captures.value.length === 0) {
    selectedCaptureId.value = null;
    manifest.value = null;
    resetVaultPreview();
  }
}

async function runServerSearch(): Promise<void> {
  const q = searchInput.value.trim();
  if (!q) {
    await loadVault();
    return;
  }
  searching.value = true;
  vaultError.value = "";
  const { data, error, response } = await api.GET("/api/v1/vault/search", {
    params: { query: { q, limit: 50 } },
  });
  searching.value = false;
  if (!response.ok || !data) {
    vaultError.value = apiErrorMessage(response.status, error, `Search failed (${response.status})`);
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
    selectedCaptureId.value = null;
    manifest.value = null;
    resetVaultPreview();
  }
}

function clearSearch(): void {
  searchInput.value = "";
  activeSearchQuery.value = "";
  void loadVault();
}

async function selectCapture(c: VaultCapture): Promise<void> {
  selectedCaptureId.value = c.id;
  manifest.value = null;
  manifestError.value = "";
  manifestLoading.value = true;
  activeManifestItemIdx.value = 0;
  resetVaultPreview();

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
    await loadVaultPreview(m.items[firstIdx].downloadedPath!);
  }
}

function selectManifestItem(idx: number): void {
  activeManifestItemIdx.value = idx;
  const it = manifest.value?.items[idx];
  if (it?.downloadedPath) {
    void loadVaultPreview(it.downloadedPath);
  } else {
    resetVaultPreview();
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
  void loadFileRoots();
  void loadDownloads();
  void loadVault();
});

onActivated(() => {
  void loadFileRoots();
  void loadDownloads(currentRootId.value, currentDlDirId.value || undefined);
  void loadVault();
});

onBeforeUnmount(() => {
  resetDlPreview();
  resetVaultPreview();
});
</script>

<template>
  <div class="lib-root">
    <!-- Clean Toolbar Tabs: Downloads | Vault | Backups -->
    <Teleport
      v-if="isActive"
      to="#pe-toolbar-controls"
    >
      <div
        class="pe-subtabs"
        role="tablist"
        aria-label="Library sections"
      >
        <button
          type="button"
          role="tab"
          :aria-selected="libraryTab === 'downloads'"
          :class="['pe-tab', { 'pe-tab-active': libraryTab === 'downloads' }]"
          @click="setLibraryTab('downloads')"
        >
          <PeIcon
            name="folder"
            :size="13"
          />
          <span>Downloads</span>
        </button>
        <button
          type="button"
          role="tab"
          :aria-selected="libraryTab === 'vault'"
          :class="['pe-tab', { 'pe-tab-active': libraryTab === 'vault' }]"
          @click="setLibraryTab('vault')"
        >
          <PeIcon
            name="library"
            :size="13"
          />
          <span>Vault</span>
          <span
            v-if="captures.length"
            class="pe-tab-count"
          >{{ captures.length }}</span>
        </button>
        <button
          type="button"
          role="tab"
          :aria-selected="libraryTab === 'backups'"
          :class="['pe-tab', { 'pe-tab-active': libraryTab === 'backups' }]"
          @click="setLibraryTab('backups')"
        >
          <PeIcon
            name="archive"
            :size="13"
          />
          <span>Backups</span>
          <span
            v-if="backups.length"
            class="pe-tab-count"
          >{{ backups.length }}</span>
        </button>
      </div>
    </Teleport>

    <!-- Status / Verify banners -->
    <div
      v-if="notice || noticeError"
      :class="['lib-strip', { 'lib-strip--err': Boolean(noticeError) }]"
      role="status"
    >
      <span>{{ noticeError || notice }}</span>
      <button
        type="button"
        class="pe-btn-ghost pe-btn-xs"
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
        class="pe-btn-ghost pe-btn-xs"
        @click="verifyResult = null"
      >
        Dismiss
      </button>
    </div>

    <!-- TAB 1: Files Browser -->
    <template v-if="libraryTab === 'downloads'">
      <div
        v-if="fileRoots.length > 1"
        class="lib-roots-bar"
        role="group"
        aria-label="File locations"
      >
        <button
          v-for="root in fileRoots"
          :key="root.id"
          type="button"
          :class="['lib-root-tab', { 'lib-root-tab--active': root.id === currentRootId }]"
          @click="selectDlRoot(root)"
        >
          {{ root.label }}
        </button>
      </div>

      <div class="lib-subbar">
        <div class="lib-crumbs">
          <button
            type="button"
            class="lib-crumb"
            @click="dlGoTo(-1)"
          >
            {{ currentRootLabel }}
          </button>
          <template
            v-for="(crumb, idx) in dlStack"
            :key="crumb.id"
          >
            <span class="lib-crumb-sep">/</span>
            <button
              type="button"
              class="lib-crumb"
              @click="dlGoTo(idx)"
            >
              {{ crumb.name }}
            </button>
          </template>
          <span
            v-if="!dlLoading && !dlError"
            class="lib-count pe-tabular"
          >
            {{ filteredDlEntries.length }} {{ filteredDlEntries.length === 1 ? "item" : "items" }}
          </span>
        </div>

        <div class="lib-subbar-right">
          <button
            v-if="dlStack.length > 0"
            type="button"
            class="pe-btn-ghost pe-btn-sm"
            @click="dlGoUp"
          >
            <PeIcon
              name="arrow-up"
              :size="12"
            />
            <span>Up</span>
          </button>
          <div class="pe-search-wrap lib-search-input">
            <PeIcon
              name="search"
              :size="13"
              class="pe-search-icon"
            />
            <input
              v-model="dlSearch"
              class="pe-input pe-input-sm"
              type="text"
              placeholder="Filter folder..."
              aria-label="Filter files"
            >
            <button
              v-if="dlSearch"
              type="button"
              class="pe-search-clear"
              aria-label="Clear filter"
              @click="dlSearch = ''"
            >
              <PeIcon
                name="close"
                :size="12"
              />
            </button>
          </div>
          <button
            type="button"
            class="pe-btn-secondary pe-btn-sm"
            @click="newFolderOpen = true; folderError = ''"
          >
            <PeIcon
              name="plus"
              :size="13"
            />
            <span>New folder</span>
          </button>
          <button
            type="button"
            class="pe-btn-secondary pe-btn-sm"
            @click="loadFileRoots(); loadDownloads(currentRootId, currentDlDirId || undefined)"
          >
            <PeIcon
              name="refresh"
              :size="13"
            />
            <span>Refresh</span>
          </button>
        </div>
      </div>

      <div class="lib-scroll">
        <PeState
          v-if="dlError"
          state="error"
          :message="dlError"
          @retry="loadDownloads(currentRootId, currentDlDirId || undefined)"
        />
        <PeState
          v-else-if="dlLoading"
          state="loading"
          message="Loading downloads..."
        />
        <PeEmpty
          v-else-if="filteredDlEntries.length === 0"
          icon="folder"
          :title="dlSearch ? 'No matching files' : 'This folder is empty'"
          :hint="dlSearch ? 'Try another filter or clear search.' : 'Captured media files saved to the download root appear here.'"
        >
          <template
            v-if="!dlSearch && dlStack.length === 0"
            #actions
          >
            <button
              type="button"
              class="pe-btn-primary pe-btn-sm"
              @click="setView('capture')"
            >
              <PeIcon
                name="capture"
                :size="13"
              />
              <span>Open Capture</span>
            </button>
          </template>
        </PeEmpty>
        <table
          v-else
          class="pe-table"
        >
          <thead>
            <tr>
              <th>Name</th>
              <th style="width: 100px">
                Kind
              </th>
              <th
                class="pe-num-col"
                style="width: 108px"
              >
                Size
              </th>
              <th
                class="pe-num-col"
                style="width: 180px"
              >
                Actions
              </th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="e in filteredDlEntries"
              :key="e.id"
              :class="['lib-row', { 'pe-row-selected': selectedFile?.id === e.id }]"
              tabindex="0"
              @click="selectDlEntry(e)"
              @dblclick="e.isDir ? enterDlFolder(e) : undefined"
              @keydown.enter.self="e.isDir ? enterDlFolder(e) : selectDlEntry(e)"
            >
              <td>
                <div class="lib-file-name">
                  <PeIcon
                    :name="fileIcon(e)"
                    :size="16"
                    :class="['lib-file-icon', { 'lib-file-icon--dir': e.isDir }]"
                  />
                  <span class="pe-mono pe-truncate">{{ e.name }}</span>
                </div>
              </td>
              <td>
                <span :class="['pe-tag', { 'pe-tag--accent': e.isDir }]">
                  {{ e.isDir ? "Folder" : (e.mediaKind || "File") }}
                </span>
              </td>
              <td class="pe-num-col lib-muted">
                {{ e.isDir ? "—" : formatBytes(e.bytes) }}
              </td>
              <td
                class="pe-num-col"
                @click.stop
                @keydown.stop
              >
                <div class="lib-row-actions">
                  <button
                    v-if="e.isDir"
                    type="button"
                    class="pe-btn-secondary pe-btn-xs"
                    @click="enterDlFolder(e)"
                  >
                    <PeIcon
                      name="folder-open"
                      :size="11"
                    />
                    <span>Open</span>
                  </button>
                  <template v-else>
                    <button
                      v-if="e.mediaKind === 'video'"
                      type="button"
                      class="pe-btn-ghost pe-btn-xs"
                      title="Open in AV1 Encode workbench"
                      @click="openEncodeWithSource(e)"
                    >
                      <PeIcon
                        name="encode"
                        :size="11"
                      />
                      <span>Encode</span>
                    </button>
                    <button
                      type="button"
                      class="pe-btn-secondary pe-btn-xs"
                      :disabled="downloadingFile"
                      @click="downloadRawFile(e)"
                    >
                      <PeIcon
                        name="download"
                        :size="11"
                      />
                      <span>Save</span>
                    </button>
                  </template>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
        <div
          v-if="!dlError && !dlLoading && filteredDlEntries.length > 0"
          class="lib-foot-bar pe-tabular"
        >
          <span>{{ filteredDlEntries.filter((e) => e.isDir).length }} folders</span>
          <span class="lib-foot-sep" />
          <span>{{ filteredDlEntries.filter((e) => !e.isDir).length }} files</span>
          <span class="lib-foot-sep" />
          <span class="lib-foot-hint">Double-click a folder to open or click any item to inspect</span>
        </div>
      </div>
    </template>

    <!-- TAB 2: Vault Archive -->
    <template v-else-if="libraryTab === 'vault'">
      <div class="lib-subbar">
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
              placeholder="Search vault..."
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
            <span>{{ searching ? "Searching..." : "Search" }}</span>
          </button>
        </form>

        <div class="lib-site-filter">
          <PeSelect
            v-model="siteFilter"
            :options="siteFilterOptions"
            size="sm"
            aria-label="Filter by site"
          />
        </div>

        <div class="lib-subbar-right">
          <div
            class="pe-seg-group"
            role="group"
            aria-label="Row density"
          >
            <button
              type="button"
              :class="['pe-seg-btn', { 'pe-seg-btn--active': density === 'compact' }]"
              title="Compact rows (34px)"
              @click="density = 'compact'"
            >
              <PeIcon
                name="rows-compact"
                :size="13"
              />
            </button>
            <button
              type="button"
              :class="['pe-seg-btn', { 'pe-seg-btn--active': density === 'comfortable' }]"
              title="Comfortable rows (44px)"
              @click="density = 'comfortable'"
            >
              <PeIcon
                name="rows-comfortable"
                :size="13"
              />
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
        </div>
      </div>

      <div
        v-if="truncated"
        class="lib-strip lib-strip--muted"
      >
        <span>Showing the 50 most recent captures ({{ formatBytes(totalBytes) }} total). Use Search to query older records.</span>
      </div>

      <div class="lib-scroll">
        <PeState
          v-if="vaultError"
          state="error"
          :message="vaultError"
          @retry="loadVault"
        />
        <PeState
          v-else-if="vaultLoading"
          state="loading"
          message="Loading vault..."
        />
        <PeEmpty
          v-else-if="filteredCaptures.length === 0"
          icon="library"
          :title="activeSearchQuery ? 'No matching captures' : 'Vault is empty'"
          :hint="activeSearchQuery ? 'Try a different query or clear the filter.' : 'Switch Capture mode to Vault or sync a Collection to store SHA-256 verified captures here.'"
        >
          <template
            v-if="!activeSearchQuery"
            #actions
          >
            <button
              type="button"
              class="pe-btn-secondary pe-btn-sm"
              @click="setLibraryTab('downloads')"
            >
              <PeIcon
                name="folder"
                :size="13"
              />
              <span>Browse Downloads</span>
            </button>
          </template>
        </PeEmpty>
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
      </div>
    </template>

    <!-- TAB 3: Vault Backups -->
    <template v-else>
      <div class="lib-subbar">
        <span
          class="lib-muted pe-tabular"
          style="font-size: 12px"
        >
          {{ backups.length }} snapshot{{ backups.length === 1 ? "" : "s" }}
        </span>
        <div class="lib-subbar-right">
          <button
            type="button"
            class="pe-btn-primary pe-btn-sm"
            :disabled="backingUp"
            @click="runBackup"
          >
            <PeIcon
              name="archive"
              :size="13"
            />
            <span>{{ backingUp ? "Creating backup..." : "Create backup" }}</span>
          </button>
        </div>
      </div>

      <div class="lib-scroll">
        <PeEmpty
          v-if="backups.length === 0"
          icon="archive"
          title="No vault backups yet"
          hint="Create a verified tar.gz snapshot of your vault archive at any time."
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
        <div
          v-if="!dlError && !dlLoading && filteredDlEntries.length > 0"
          class="lib-foot-bar pe-tabular"
        >
          <span>{{ filteredDlEntries.filter((e) => e.isDir).length }} folders</span>
          <span class="lib-foot-sep" />
          <span>{{ filteredDlEntries.filter((e) => !e.isDir).length }} files</span>
          <span class="lib-foot-sep" />
          <span class="lib-foot-hint">Double-click a folder to open or click any item to inspect</span>
        </div>
      </div>
    </template>

    <!-- Contextual Right Inspector -->
    <Teleport
      v-if="showInspectorPortal"
      to="#pe-inspector-content"
    >
      <div class="pe-insp-body">
        <!-- Downloads File Inspector -->
        <template v-if="libraryTab === 'downloads' && selectedFile">
          <div class="pe-insp-header">
            <span class="pe-insp-header-title">
              <PeIcon
                :name="fileIcon(selectedFile)"
                :size="14"
              />
              <span class="pe-mono">{{ selectedFile.name }}</span>
            </span>
          </div>

          <div
            v-if="dlPreviewUrl && dlPreviewKind"
            class="lib-preview"
          >
            <video
              v-if="dlPreviewKind === 'video'"
              :src="dlPreviewUrl"
              controls
              preload="metadata"
            />
            <audio
              v-else-if="dlPreviewKind === 'audio'"
              :src="dlPreviewUrl"
              controls
            />
            <img
              v-else
              :src="dlPreviewUrl"
              :alt="selectedFile.name"
            >
          </div>

          <div
            class="pe-kv-grid"
            style="margin-bottom: 14px"
          >
            <span class="pe-kv-k">Type</span>
            <span class="pe-kv-v">{{ selectedFile.isDir ? "Folder" : (selectedFile.mediaKind || "File") }}</span>
            <span class="pe-kv-k">Size</span>
            <span class="pe-kv-v pe-tabular">{{ selectedFile.isDir ? "—" : formatBytes(selectedFile.bytes) }}</span>
            <span class="pe-kv-k">Location</span>
            <span class="pe-kv-v pe-mono">
              {{ dlStack.length ? `${currentRootLabel} / ${dlStack.map((c) => c.name).join(" / ")}` : currentRootLabel }}
            </span>
          </div>

          <div class="lib-insp-actions">
            <template v-if="selectedFile.isDir">
              <button
                type="button"
                class="pe-btn-primary pe-btn-sm"
                @click="enterDlFolder(selectedFile)"
              >
                <PeIcon
                  name="folder-open"
                  :size="13"
                />
                <span>Open folder</span>
              </button>
              <button
                type="button"
                class="pe-btn-secondary pe-btn-sm"
                @click="openEncodeWithSource(selectedFile)"
              >
                <PeIcon
                  name="encode"
                  :size="13"
                />
                <span>Encode folder</span>
              </button>
            </template>
            <template v-else>
              <button
                type="button"
                class="pe-btn-primary pe-btn-sm"
                :disabled="downloadingFile"
                @click="downloadRawFile(selectedFile)"
              >
                <PeIcon
                  name="download"
                  :size="13"
                />
                <span>Download file</span>
              </button>
              <button
                v-if="selectedFile.mediaKind === 'video'"
                type="button"
                class="pe-btn-secondary pe-btn-sm"
                @click="openEncodeWithSource(selectedFile)"
              >
                <PeIcon
                  name="encode"
                  :size="13"
                />
                <span>Encode AV1</span>
              </button>
            </template>
          </div>
        </template>

        <!-- Vault Capture Inspector -->
        <template v-else-if="libraryTab === 'vault' && selectedCapture">
          <div class="pe-insp-header">
            {{ selectedCapture.title || selectedCapture.url || selectedCapture.id }}
          </div>

          <div
            v-if="vaultPreviewUrl && vaultPreviewKind"
            class="lib-preview"
          >
            <video
              v-if="vaultPreviewKind === 'video'"
              :src="vaultPreviewUrl"
              controls
              preload="metadata"
            />
            <audio
              v-else-if="vaultPreviewKind === 'audio'"
              :src="vaultPreviewUrl"
              controls
            />
            <img
              v-else
              :src="vaultPreviewUrl"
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
              <span>Provenance &amp; hash</span>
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
      </div>
    </Teleport>

    <!-- New Folder Dialog -->
    <PeDialog v-model:open="newFolderOpen">
      <template #title>
        New folder
      </template>
      <template #description>
        Create a subfolder inside the current downloads directory.
      </template>
      <div>
        <label
          class="pe-label"
          for="lib-new-folder"
        >Folder name</label>
        <input
          id="lib-new-folder"
          v-model="newFolderName"
          class="pe-input"
          type="text"
          autocomplete="off"
          placeholder="e.g. clips"
          @keydown.enter.prevent="createDlFolder"
        >
      </div>
      <p
        v-if="folderError"
        class="lib-insp-err"
        role="alert"
      >
        {{ folderError }}
      </p>
      <template #actions>
        <button
          type="button"
          class="pe-btn-secondary pe-btn-sm"
          @click="newFolderOpen = false"
        >
          Cancel
        </button>
        <button
          type="button"
          class="pe-btn-primary pe-btn-sm"
          :disabled="!newFolderName.trim() || creatingFolder"
          @click="createDlFolder"
        >
          <PeIcon
            name="plus"
            :size="12"
          />
          <span>{{ creatingFolder ? "Creating..." : "Create" }}</span>
        </button>
      </template>
    </PeDialog>
  </div>
</template>

<style scoped>
.lib-root {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
}

.lib-roots-bar {
  display: flex;
  align-items: center;
  gap: 2px;
  padding: 0 12px;
  overflow-x: auto;
  background: var(--bg-chrome);
  border-bottom: 1px solid var(--hairline);
  scrollbar-width: none;
  flex-shrink: 0;
}

.lib-roots-bar::-webkit-scrollbar {
  display: none;
}

.lib-root-tab {
  height: 36px;
  padding: 0 12px;
  border: none;
  border-bottom: 2px solid transparent;
  background: transparent;
  color: var(--text-2);
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
}

.lib-root-tab:hover {
  color: var(--text-1);
}

.lib-root-tab--active {
  color: var(--text-1);
  border-bottom-color: var(--accent);
}

.lib-subbar {
  padding: 12px 20px;
  border-bottom: 1px solid var(--hairline);
  background: var(--bg-surface);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
  flex-shrink: 0;
}

.lib-subbar-right {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  margin-left: auto;
}

.lib-crumbs {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
  overflow-x: auto;
  white-space: nowrap;
}

.lib-crumb {
  padding: 0 2px;
  border: none;
  background: transparent;
  color: var(--text-1);
  font-size: 14px;
  font-weight: 600;
  cursor: pointer;
}

.lib-crumb:hover {
  color: var(--accent-text);
  text-decoration: underline;
}

.lib-crumb-sep {
  color: var(--text-3);
  font-size: 13px;
}

.lib-count {
  margin-left: 6px;
  font-size: 12px;
  font-weight: 600;
  padding: 2px 7px;
  border-radius: 3px;
  background: var(--bg-elevated);
  border: 1px solid var(--hairline);
  color: var(--text-2);
}

.lib-foot-bar {
  margin-top: auto;
  padding: 10px 20px;
  border-top: 1px solid var(--hairline);
  background: var(--bg-surface);
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: 12.5px;
  color: var(--text-2);
  flex-wrap: wrap;
}

.lib-foot-sep {
  width: 1px;
  height: 12px;
  background: var(--hairline);
}

.lib-foot-hint {
  color: var(--text-3);
}

.lib-search-form {
  display: flex;
  align-items: center;
  gap: 8px;
}

.lib-search-input {
  width: 230px;
}

.lib-site-filter {
  width: 176px;
}

.lib-strip {
  padding: 8px 20px;
  border-bottom: 1px solid var(--hairline);
  background: var(--bg-elevated);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  font-size: 13px;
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
  display: flex;
  flex-direction: column;
}

.lib-row {
  cursor: pointer;
}

.lib-file-name {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
  max-width: 100%;
}

.lib-file-icon {
  color: var(--text-3);
  flex-shrink: 0;
}

.lib-file-icon--dir {
  color: var(--accent-text);
}

.lib-row-actions {
  display: inline-flex;
  gap: 6px;
  justify-content: flex-end;
}

.lib-cell-title {
  font-weight: 500;
  max-width: 380px;
}

.lib-muted {
  color: var(--text-2);
}

.lib-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
}

.lib-tile {
  padding: 18px 20px;
  border: none;
  border-right: 1px solid var(--hairline);
  border-bottom: 1px solid var(--hairline);
  border-radius: 0;
  background: var(--bg-canvas);
  cursor: pointer;
  text-align: left;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.lib-tile:hover {
  background: var(--bg-surface);
}

.lib-tile--selected {
  background: var(--bg-selected);
}

.lib-tile-title {
  font-size: 14.5px;
  font-weight: 600;
  color: var(--text-1);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.lib-tile-site {
  font-size: 13px;
  color: var(--text-2);
}

.lib-tile-foot {
  display: flex;
  justify-content: space-between;
  font-size: 12.5px;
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
  max-height: 200px;
  object-fit: contain;
}

.lib-preview audio {
  display: block;
  width: 100%;
}

.lib-insp-actions {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
}

.lib-insp-muted {
  font-size: 12px;
  color: var(--text-3);
  margin-bottom: 10px;
}

.lib-insp-err {
  font-size: 12px;
  color: var(--err);
  margin: 0 0 8px;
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
</style>
