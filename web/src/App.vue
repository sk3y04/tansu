<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, type Component } from "vue";
import { hasToken } from "./api/client";
import PeCommandPalette from "./components/PeCommandPalette.vue";
import PeIcon from "./components/PeIcon.vue";
import PeState from "./components/PeState.vue";
import PeUnlockScreen from "./components/PeUnlockScreen.vue";
import { useAppState } from "./composables/useAppState";
import { formatBytes, formatTimestamp, formatUptime, statusColorVar, statusLabel } from "./composables/useFormat";
import CaptureView from "./views/CaptureView.vue";
import CollectionsView from "./views/CollectionsView.vue";
import CookiesView from "./views/CookiesView.vue";
import EncodeView from "./views/EncodeView.vue";
import HistoryView from "./views/HistoryView.vue";
import JobsView from "./views/JobsView.vue";
import LibraryView from "./views/LibraryView.vue";
import SessionsView from "./views/SessionsView.vue";
import SettingsView from "./views/SettingsView.vue";
import SoulseekView from "./views/SoulseekView.vue";
import SystemView from "./views/SystemView.vue";
import TorrentView from "./views/TorrentView.vue";
import WatchesView from "./views/WatchesView.vue";
import { NAV_GROUPS, viewMeta, type ViewId } from "./views/views";

const VIEW_COMPONENTS: Record<ViewId, Component> = {
  capture: CaptureView,
  jobs: JobsView,
  watches: WatchesView,
  library: LibraryView,
  collections: CollectionsView,
  history: HistoryView,
  sessions: SessionsView,
  torrent: TorrentView,
  soulseek: SoulseekView,
  encode: EncodeView,
  cookies: CookiesView,
  settings: SettingsView,
  system: SystemView,
};

const {
  activeView,
  theme,
  inspectorOpen,
  inspectorPortalCount,
  sidebarOpen,
  cmdOpen,
  health,
  serverConnected,
  tools,
  subsystems,
  degradedSubsystems,
  jobs,
  activeJobsCount,
  selectedJobId,
  vaultSummary,
  setView,
  toggleTheme,
  toggleInspector,
  openJobInJobsView,
  refreshHealth,
  refreshShellData,
  startBackgroundSync,
  stopBackgroundSync,
} = useAppState();

const authChecked = ref(false);
const unlocked = ref(hasToken());
const bootState = ref<"loading" | "error" | "ready">("ready");
const bootMessage = ref("");

const currentNav = computed(() => viewMeta(activeView.value));
const shortVersion = computed(() => {
  const v = health.value?.version ?? "";
  if (!v) return "";
  return v.split("-")[0];
});
const selectedJob = computed(
  () => jobs.value.find((j) => j.jobId === selectedJobId.value) ?? jobs.value[0] ?? null,
);

async function bootShell(): Promise<void> {
  bootState.value = "loading";
  bootMessage.value = "";
  await refreshShellData();
  if (!serverConnected.value) {
    bootState.value = "error";
    bootMessage.value = "Cannot reach the tansu server.";
    return;
  }
  bootState.value = "ready";
  startBackgroundSync();
}

function handleUnlocked(): void {
  unlocked.value = true;
  void bootShell();
}

function onGlobalKeyDown(e: KeyboardEvent): void {
  if (!unlocked.value) return;
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
    e.preventDefault();
    cmdOpen.value = !cmdOpen.value;
  } else if (e.key === "Escape") {
    cmdOpen.value = false;
    sidebarOpen.value = false;
  }
}

onMounted(async () => {
  window.addEventListener("keydown", onGlobalKeyDown);
  if (hasToken()) {
    unlocked.value = true;
    authChecked.value = true;
    void bootShell();
    return;
  }
  await refreshHealth();
  if (health.value?.authRequired === false) {
    unlocked.value = true;
  }
  authChecked.value = true;
  if (unlocked.value) {
    void bootShell();
  }
});

onBeforeUnmount(() => {
  window.removeEventListener("keydown", onGlobalKeyDown);
  stopBackgroundSync();
});
</script>

<template>
  <div
    v-if="!authChecked"
    class="pe-auth-checking"
    role="status"
  >
    <span class="pe-status-sq" />
    <span>Connecting...</span>
  </div>

  <PeUnlockScreen
    v-else-if="!unlocked"
    @unlocked="handleUnlocked"
  />

  <div
    v-else
    class="pe-shell"
  >
    <!-- Main middle area: Fixed Sidebar + Center Workspace + Collapsible Inspector -->
    <div class="pe-middle">
      <div
        v-if="sidebarOpen"
        class="pe-sidebar-scrim"
        @click="sidebarOpen = false"
        @keydown.esc="sidebarOpen = false"
      />

      <!-- Fixed 208px Left Sidebar -->
      <aside :class="['pe-sidebar', { 'pe-sidebar--open': sidebarOpen }]">
        <div class="pe-sidebar-head">
          <span class="pe-brand-wrap">
            <span
              class="pe-brand-mark"
              aria-hidden="true"
            />
            <span class="pe-brand">Tansu</span>
          </span>
          <span
            class="pe-tabular pe-brand-ver"
            :title="health?.version || ''"
          >{{ shortVersion }}</span>
        </div>

        <nav
          class="pe-nav"
          aria-label="Views"
        >
          <div
            v-for="grp in NAV_GROUPS"
            :key="grp.label"
            class="pe-nav-group"
          >
            <div class="pe-nav-group-label">
              {{ grp.label }}
            </div>
            <button
              v-for="item in grp.items"
              :key="item.id"
              type="button"
              :class="['pe-nav-item', { 'pe-nav-active': activeView === item.id }]"
              :aria-current="activeView === item.id ? 'page' : undefined"
              @click="setView(item.id)"
            >
              <span class="pe-nav-item-main">
                <PeIcon
                  :name="item.icon"
                  :size="14"
                />
                <span>{{ item.label }}</span>
              </span>
              <span
                v-if="item.id === 'jobs' && activeJobsCount > 0"
                class="pe-tabular pe-nav-badge"
                aria-hidden="true"
              >
                {{ activeJobsCount }}
              </span>
            </button>
          </div>
        </nav>
      </aside>

      <!-- Center Column: 42px Top Toolbar + Active View + Collapsible 320px Inspector -->
      <div class="pe-center-col">
        <header class="pe-toolbar">
          <div class="pe-toolbar-left">
            <button
              type="button"
              class="pe-btn-ghost pe-btn-sm pe-menu-btn"
              aria-label="Toggle navigation"
              :aria-expanded="sidebarOpen"
              @click="sidebarOpen = !sidebarOpen"
            >
              <PeIcon
                name="menu"
                :size="14"
              />
            </button>
            <div class="pe-toolbar-heading">
              <PeIcon
                :name="currentNav.icon"
                :size="15"
                class="pe-toolbar-icon"
              />
              <h1 class="pe-toolbar-title">
                {{ currentNav.label }}
              </h1>
            </div>
            <div
              id="pe-toolbar-controls"
              class="pe-toolbar-controls"
            />
          </div>

          <div class="pe-toolbar-right">
            <button
              type="button"
              class="pe-cmd-trigger"
              aria-label="Command Palette (Ctrl+K)"
              @click="cmdOpen = true"
            >
              <PeIcon
                name="search"
                :size="13"
              />
              <span>Command</span>
              <kbd class="pe-kbd">Ctrl K</kbd>
            </button>
            <span class="pe-toolbar-sep" />
            <button
              type="button"
              :class="['pe-btn-ghost pe-btn-sm pe-insp-toggle', { 'pe-insp-toggle--active': inspectorOpen }]"
              :aria-pressed="inspectorOpen"
              @click="toggleInspector"
            >
              <PeIcon
                name="inspector"
                :size="14"
              />
              <span>Inspector</span>
            </button>
          </div>
        </header>

        <div class="pe-workspace">
          <main class="pe-main">
            <PeState
              :state="bootState"
              :message="bootMessage"
              @retry="bootShell"
            >
              <component :is="VIEW_COMPONENTS[activeView]" />
            </PeState>
          </main>

          <!-- Collapsible 320px Right Inspector (teleport target stays mounted) -->
          <aside
            v-show="inspectorOpen"
            class="pe-inspector"
            aria-label="Inspector"
          >
            <div
              id="pe-inspector-content"
              class="pe-inspector-slot"
            />

            <!-- Default real-data inspector shown when active view does not mount its own -->
            <div
              v-if="inspectorPortalCount === 0"
              class="pe-insp-body"
            >
              <template v-if="selectedJob">
                <div class="pe-insp-header">
                  <span class="pe-insp-header-title">
                    <PeIcon
                      name="jobs"
                      :size="14"
                    />
                    <span>Selected operation</span>
                  </span>
                </div>
                <div class="pe-insp-op-name">
                  {{ selectedJob.urls[0] ?? selectedJob.jobId }}
                </div>
                <div class="pe-kv-grid pe-insp-kv">
                  <span class="pe-kv-k">Job ID</span>
                  <span class="pe-kv-v pe-mono">{{ selectedJob.jobId }}</span>
                  <span class="pe-kv-k">Status</span>
                  <span class="pe-kv-v">
                    <span
                      class="pe-status-inline"
                      :style="{ color: statusColorVar(selectedJob.status) }"
                    >
                      <span
                        class="pe-status-sq"
                        :style="{ background: statusColorVar(selectedJob.status) }"
                      />
                      <span>{{ statusLabel(selectedJob.status) }}</span>
                    </span>
                  </span>
                  <span class="pe-kv-k">Stage</span>
                  <span class="pe-kv-v">{{ statusLabel(selectedJob.stage) }}</span>
                  <span class="pe-kv-k">Written</span>
                  <span class="pe-kv-v pe-tabular">{{ formatBytes(selectedJob.bytesWritten) }}</span>
                  <span class="pe-kv-k">Created</span>
                  <span class="pe-kv-v pe-tabular">{{ formatTimestamp(selectedJob.createdAt) }}</span>
                </div>
                <div class="pe-insp-actions">
                  <button
                    type="button"
                    class="pe-btn-secondary pe-btn-sm"
                    @click="openJobInJobsView(selectedJob.jobId)"
                  >
                    <PeIcon
                      name="external"
                      :size="13"
                    />
                    <span>Inspect in Jobs</span>
                  </button>
                </div>
              </template>

              <template v-else>
                <div class="pe-insp-header">
                  <span class="pe-insp-header-title">
                    <PeIcon
                      name="system"
                      :size="14"
                    />
                    <span>Engine status</span>
                  </span>
                </div>
                <div class="pe-kv-grid pe-insp-kv">
                  <span class="pe-kv-k">Endpoint</span>
                  <span class="pe-kv-v pe-mono">{{ health?.listenAddr || "localhost:8791" }}</span>
                  <span class="pe-kv-k">Version</span>
                  <span class="pe-kv-v pe-tabular">{{ health?.version || "—" }}</span>
                  <span class="pe-kv-k">Uptime</span>
                  <span class="pe-kv-v pe-tabular">{{ formatUptime(health?.uptimeSeconds) }}</span>
                </div>

                <div
                  v-if="subsystems.length"
                  class="pe-insp-section"
                >
                  <div class="pe-insp-section-title">
                    Subsystems
                  </div>
                  <div class="pe-kv-grid">
                    <template
                      v-for="sub in subsystems"
                      :key="sub.subsystem"
                    >
                      <span class="pe-kv-k">{{ sub.subsystem }}</span>
                      <span class="pe-kv-v">
                        <span
                          class="pe-status-inline"
                          :style="{ color: statusColorVar(sub.state) }"
                        >
                          <span
                            class="pe-status-sq"
                            :style="{ background: statusColorVar(sub.state) }"
                          />
                          <span>{{ statusLabel(sub.state) }}</span>
                        </span>
                      </span>
                    </template>
                  </div>
                </div>

                <div
                  v-if="tools.length"
                  class="pe-insp-section"
                >
                  <div class="pe-insp-section-title">
                    Tools
                  </div>
                  <div class="pe-kv-grid">
                    <template
                      v-for="tool in tools"
                      :key="tool.name"
                    >
                      <span class="pe-kv-k">{{ tool.name }}</span>
                      <span
                        class="pe-kv-v"
                        :style="{ color: tool.available ? 'var(--ok)' : tool.required ? 'var(--err)' : 'var(--text-3)' }"
                      >{{ tool.available ? "Available" : "Missing" }}</span>
                    </template>
                  </div>
                </div>
              </template>
            </div>
          </aside>
        </div>
      </div>
    </div>

    <!-- Persistent 26px Bottom Status Bar -->
    <footer class="pe-statusbar pe-tabular">
      <div class="pe-statusbar-group">
        <span class="pe-conn-readout">
          <span
            class="pe-status-sq"
            :style="{ background: serverConnected ? 'var(--ok)' : 'var(--err)' }"
          />
          <span>{{ health?.listenAddr || "localhost:8791" }}</span>
          <span :style="{ color: serverConnected ? 'var(--text-2)' : 'var(--err)' }">
            {{ serverConnected ? "Connected" : "Disconnected" }}
          </span>
        </span>
        <span class="pe-status-sep" />
        <span>Active jobs: <strong class="pe-status-strong">{{ activeJobsCount }}</strong></span>
        <template v-if="degradedSubsystems.length > 0">
          <span class="pe-status-sep" />
          <button
            type="button"
            class="pe-btn-ghost pe-status-btn pe-status-warn"
            @click="setView('system')"
          >
            <PeIcon
              name="alert"
              :size="12"
            />
            <span>{{ degradedSubsystems.length }} subsystem degraded</span>
          </button>
        </template>
      </div>

      <div class="pe-statusbar-group">
        <span
          v-if="vaultSummary !== null"
          class="pe-status-meta"
        >
          <PeIcon
            name="hard-drive"
            :size="11"
          />
          <span>Vault {{ formatBytes(vaultSummary.totalBytes) }}</span>
        </span>
        <span
          v-if="vaultSummary !== null && health"
          class="pe-status-sep pe-status-meta"
        />
        <span
          v-if="health"
          class="pe-status-meta"
        >
          Uptime {{ formatUptime(health.uptimeSeconds) }}
        </span>
        <span class="pe-status-sep pe-status-meta" />
        <button
          type="button"
          class="pe-btn-ghost pe-status-btn"
          @click="toggleTheme"
        >
          <PeIcon
            :name="theme === 'graphite' ? 'moon' : 'sun'"
            :size="12"
          />
          <span>{{ theme === "graphite" ? "Graphite" : "Light" }}</span>
        </button>
      </div>
    </footer>

    <PeCommandPalette />
  </div>
</template>

<style scoped>
.pe-auth-checking {
  height: 100vh;
  width: 100vw;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  background: var(--bg-canvas);
  color: var(--text-2);
  font-size: 13px;
}

.pe-shell {
  height: 100vh;
  width: 100vw;
  overflow: hidden;
  display: flex;
  flex-direction: column;
  background: var(--bg-canvas);
  color: var(--text-1);
}

.pe-middle {
  flex: 1;
  display: flex;
  min-height: 0;
  overflow: hidden;
  position: relative;
}

/* Left Sidebar (208px fixed) */
.pe-sidebar {
  width: var(--pe-sidebar-w);
  flex-shrink: 0;
  background: var(--bg-chrome);
  border-right: 1px solid var(--hairline);
  display: flex;
  flex-direction: column;
  min-height: 0;
}

.pe-sidebar-head {
  height: var(--pe-toolbar-h);
  padding: 0 14px;
  border-bottom: 1px solid var(--hairline);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-shrink: 0;
}

.pe-brand-wrap {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.pe-brand-mark {
  width: 8px;
  height: 8px;
  background: var(--accent);
  flex-shrink: 0;
}

.pe-brand {
  font-weight: 600;
  font-size: 13px;
  color: var(--text-1);
  white-space: nowrap;
  letter-spacing: -0.01em;
}

.pe-brand-ver {
  font-size: 11px;
  color: var(--text-3);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.pe-nav {
  flex: 1;
  overflow-y: auto;
  padding: 6px 0 10px;
}

.pe-nav-group {
  margin-bottom: 6px;
}

.pe-nav-item-main {
  display: inline-flex;
  align-items: center;
  gap: 9px;
  min-width: 0;
}

.pe-nav-badge {
  font-size: 11.5px;
  font-weight: 600;
  color: var(--accent);
}

.pe-sidebar-scrim {
  display: none;
}

/* Center Column */
.pe-center-col {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

/* Top Toolbar (42px) */
.pe-toolbar {
  height: var(--pe-toolbar-h);
  flex-shrink: 0;
  background: var(--bg-elevated);
  border-bottom: 1px solid var(--hairline);
  padding: 0 14px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  overflow: hidden;
}

.pe-toolbar-left {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
  flex: 1;
}

.pe-toolbar-heading {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  flex-shrink: 0;
}

.pe-toolbar-icon {
  color: var(--text-3);
}

.pe-toolbar-title {
  margin: 0;
  font-size: 15px;
  font-weight: 600;
  letter-spacing: -0.01em;
  color: var(--text-1);
  white-space: nowrap;
}

.pe-toolbar-controls {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  padding-left: 10px;
  border-left: 1px solid var(--hairline);
  overflow-x: auto;
}

.pe-toolbar-controls:empty {
  display: none;
}

.pe-toolbar-right {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}

.pe-cmd-trigger {
  height: 28px;
  padding: 0 7px 0 9px;
  display: inline-flex;
  align-items: center;
  gap: 7px;
  background: var(--bg-chrome);
  border: 1px solid var(--input-border);
  border-radius: 4px;
  color: var(--text-2);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
  transition: border-color 100ms ease, color 100ms ease;
}

.pe-cmd-trigger:hover {
  border-color: var(--border-strong);
  color: var(--text-1);
}

.pe-menu-btn {
  display: none;
  padding: 0 6px;
}

.pe-insp-toggle {
  color: var(--text-2);
}

.pe-insp-toggle--active {
  background: var(--bg-selected);
  border-color: var(--btn-border);
  color: var(--text-1);
}

.pe-insp-toggle--active .pe-icon {
  color: var(--text-1);
}

/* Workspace + Right Inspector */
.pe-workspace {
  flex: 1;
  display: flex;
  min-height: 0;
  overflow: hidden;
  position: relative;
}

.pe-main {
  flex: 1;
  min-width: 0;
  min-height: 0;
  overflow: hidden;
  display: flex;
  flex-direction: column;
}

.pe-inspector {
  width: var(--pe-inspector-w);
  flex-shrink: 0;
  border-left: 1px solid var(--hairline);
  background: var(--bg-canvas);
  overflow: hidden;
  display: flex;
  flex-direction: column;
}

.pe-inspector-slot {
  height: 100%;
  min-height: 0;
  display: flex;
  flex-direction: column;
}

.pe-inspector-slot:empty {
  display: none;
}

.pe-insp-op-name {
  font-weight: 500;
  margin-bottom: 12px;
  word-break: break-word;
}

.pe-insp-kv {
  margin-bottom: 14px;
}

.pe-insp-section {
  padding-top: 12px;
  margin-top: 12px;
  border-top: 1px solid var(--hairline);
}

.pe-insp-actions {
  margin-top: 12px;
}

/* Bottom Status Bar (26px) */
.pe-statusbar {
  height: var(--pe-statusbar-h);
  flex-shrink: 0;
  background: var(--bg-chrome);
  border-top: 1px solid var(--hairline);
  padding: 0 12px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  font-size: 11.5px;
  color: var(--text-2);
  overflow: hidden;
}

.pe-statusbar-group {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
  white-space: nowrap;
}

.pe-status-sep {
  width: 1px;
  height: 12px;
  background: var(--hairline);
  flex-shrink: 0;
}

.pe-status-strong {
  font-weight: 600;
  color: var(--text-1);
}

.pe-conn-readout {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.pe-status-btn {
  height: 20px;
  font-size: 11.5px;
  padding: 0 5px;
  gap: 5px;
}

.pe-status-warn {
  color: var(--warn);
}

.pe-status-warn .pe-icon {
  color: var(--warn);
}

.pe-status-meta {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  color: var(--text-3);
}

/* Responsive narrow viewport adaptation: zero horizontal overflow */
@media (max-width: 960px) {
  .pe-menu-btn {
    display: inline-flex;
  }

  .pe-sidebar {
    position: absolute;
    top: 0;
    bottom: 0;
    left: 0;
    z-index: 35;
    transform: translateX(-100%);
    transition: transform 160ms ease;
  }

  .pe-sidebar--open {
    transform: translateX(0);
    box-shadow: 0 8px 24px rgba(0, 0, 0, 0.45);
  }

  .pe-sidebar-scrim {
    display: block;
    position: absolute;
    inset: 0;
    z-index: 34;
    background: var(--overlay-scrim);
  }

  .pe-inspector {
    position: absolute;
    top: 0;
    right: 0;
    bottom: 0;
    z-index: 25;
    width: min(320px, 100%);
    box-shadow: -8px 0 24px rgba(0, 0, 0, 0.36);
  }

  .pe-toolbar {
    padding: 0 10px;
    gap: 8px;
  }

  .pe-cmd-trigger,
  .pe-toolbar-sep {
    display: none;
  }

  .pe-status-meta {
    display: none;
  }
}
</style>
