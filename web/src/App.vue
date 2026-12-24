<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, type Component } from "vue";
import { hasToken } from "./api/client";
import PeCommandPalette from "./components/PeCommandPalette.vue";
import PeIcon from "./components/PeIcon.vue";
import PeState from "./components/PeState.vue";
import PeUnlockScreen from "./components/PeUnlockScreen.vue";
import { useAppState } from "./composables/useAppState";
import { formatBytes, formatUptime } from "./composables/useFormat";
import ActivityView from "./views/ActivityView.vue";
import CaptureView from "./views/CaptureView.vue";
import EncodeView from "./views/EncodeView.vue";
import LibraryView from "./views/LibraryView.vue";
import SettingsView from "./views/SettingsView.vue";
import SoulseekView from "./views/SoulseekView.vue";
import SubscriptionsView from "./views/SubscriptionsView.vue";
import TorrentView from "./views/TorrentView.vue";
import { NAV_GROUPS, viewMeta, type ViewId } from "./views/views";

const VIEW_COMPONENTS: Record<ViewId, Component> = {
  capture: CaptureView,
  activity: ActivityView,
  subscriptions: SubscriptionsView,
  library: LibraryView,
  torrent: TorrentView,
  soulseek: SoulseekView,
  encode: EncodeView,
  settings: SettingsView,
};

const {
  activeView,
  theme,
  density,
  inspectorOpen,
  inspectorWidth,
  inspectorPortalCount,
  sidebarOpen,
  cmdOpen,
  health,
  serverConnected,
  degradedSubsystems,
  activeJobsCount,
  vaultSummary,
  setView,
  setActivityTab,
  setLibraryTab,
  setSettingsTab,
  toggleTheme,
  toggleDensity,
  toggleInspector,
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
const hasInspector = computed(() => inspectorPortalCount.value > 0);
const showInspector = computed(() => hasInspector.value && inspectorOpen.value);

const shortVersion = computed(() => {
  const v = health.value?.version ?? "";
  if (!v) return "";
  return v.split("-")[0];
});

// Resizable right inspector splitter
const draggingInspector = ref(false);
let dragStartX = 0;
let dragStartW = 360;

function onInspectorPointerDown(e: PointerEvent): void {
  if (e.button !== 0) return;
  const target = e.currentTarget as HTMLElement | null;
  target?.setPointerCapture(e.pointerId);
  draggingInspector.value = true;
  dragStartX = e.clientX;
  dragStartW = inspectorWidth.value;
  document.body.style.userSelect = "none";
  document.body.style.cursor = "ew-resize";
}

function onInspectorPointerMove(e: PointerEvent): void {
  if (!draggingInspector.value) return;
  const delta = dragStartX - e.clientX;
  inspectorWidth.value = Math.min(520, Math.max(300, Math.round(dragStartW + delta)));
}

function finishInspectorDrag(e?: PointerEvent): void {
  if (!draggingInspector.value) return;
  draggingInspector.value = false;
  if (e) {
    const target = e.currentTarget as HTMLElement | null;
    if (target?.hasPointerCapture(e.pointerId)) {
      target.releasePointerCapture(e.pointerId);
    }
  }
  document.body.style.userSelect = "";
  document.body.style.cursor = "";
}

function resetInspectorWidth(): void {
  inspectorWidth.value = 360;
}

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
  const mod = e.metaKey || e.ctrlKey;
  if (mod && e.key.toLowerCase() === "k") {
    e.preventDefault();
    cmdOpen.value = !cmdOpen.value;
  } else if (mod && e.key.toLowerCase() === "i" && hasInspector.value) {
    e.preventDefault();
    toggleInspector();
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
  if (draggingInspector.value) finishInspectorDrag();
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
    <div class="pe-middle">
      <div
        v-if="sidebarOpen"
        class="pe-sidebar-scrim"
        @click="sidebarOpen = false"
        @keydown.esc="sidebarOpen = false"
      />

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
                  :size="16"
                />
                <span>{{ item.label }}</span>
              </span>
              <span
                v-if="item.id === 'activity' && activeJobsCount > 0"
                class="pe-tabular pe-nav-badge"
                aria-hidden="true"
              >
                {{ activeJobsCount }}
              </span>
            </button>
          </div>
        </nav>

        <div class="pe-sidebar-foot">
          <button
            type="button"
            class="pe-sidebar-util"
            :title="`Switch table density to ${density === 'compact' ? 'Comfortable' : 'Compact'}`"
            @click="toggleDensity"
          >
            <span class="pe-sidebar-util-main">
              <PeIcon
                :name="density === 'compact' ? 'rows-compact' : 'rows-comfortable'"
                :size="15"
              />
              <span>Rows</span>
            </span>
            <span class="pe-sidebar-util-val">{{ density === "compact" ? "Compact" : "Comfortable" }}</span>
          </button>
          <button
            type="button"
            class="pe-sidebar-util"
            :title="`Switch theme to ${theme === 'graphite' ? 'Light Desktop' : 'Matte Graphite'}`"
            @click="toggleTheme"
          >
            <span class="pe-sidebar-util-main">
              <PeIcon
                :name="theme === 'graphite' ? 'moon' : 'sun'"
                :size="15"
              />
              <span>Theme</span>
            </span>
            <span class="pe-sidebar-util-val">{{ theme === "graphite" ? "Graphite" : "Light" }}</span>
          </button>
        </div>
      </aside>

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
                :size="17"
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
            <template v-if="hasInspector">
              <span class="pe-toolbar-sep" />
              <button
                type="button"
                :class="['pe-btn-ghost pe-btn-sm pe-insp-toggle', { 'pe-insp-toggle--active': inspectorOpen }]"
                :aria-pressed="inspectorOpen"
                title="Toggle inspector (Ctrl+I)"
                @click="toggleInspector"
              >
                <PeIcon
                  name="inspector"
                  :size="14"
                />
                <span>Inspector</span>
              </button>
            </template>
          </div>
        </header>

        <div class="pe-workspace">
          <main class="pe-main">
            <PeState
              :state="bootState"
              :message="bootMessage"
              @retry="bootShell"
            >
              <KeepAlive>
                <component
                  :is="VIEW_COMPONENTS[activeView]"
                  :key="activeView"
                />
              </KeepAlive>
            </PeState>
          </main>

          <aside
            v-show="showInspector"
            :class="['pe-inspector', { 'pe-inspector--dragging': draggingInspector }]"
            aria-label="Inspector"
          >
            <div
              class="pe-inspector-splitter"
              role="separator"
              aria-orientation="vertical"
              aria-label="Resize inspector"
              title="Drag to resize inspector (double-click to reset)"
              @pointerdown="onInspectorPointerDown"
              @pointermove="onInspectorPointerMove"
              @pointerup="finishInspectorDrag"
              @pointercancel="finishInspectorDrag"
              @dblclick="resetInspectorWidth"
            />
            <div
              id="pe-inspector-content"
              class="pe-inspector-slot"
            />
          </aside>
        </div>
      </div>
    </div>

    <footer class="pe-statusbar pe-tabular">
      <div class="pe-statusbar-group">
        <span
          class="pe-conn-readout"
          :title="health?.listenAddr || 'localhost:8791'"
        >
          <span
            class="pe-status-sq"
            :style="{ background: serverConnected ? 'var(--ok)' : 'var(--err)' }"
          />
          <span class="pe-conn-addr">{{ health?.listenAddr || "localhost:8791" }}</span>
          <span :style="{ color: serverConnected ? 'var(--text-2)' : 'var(--err)' }">
            {{ serverConnected ? "Connected" : "Disconnected" }}
          </span>
        </span>
        <span class="pe-status-sep" />
        <button
          type="button"
          class="pe-btn-ghost pe-status-btn"
          @click="setActivityTab('jobs')"
        >
          <span>Active jobs: <strong class="pe-status-strong">{{ activeJobsCount }}</strong></span>
        </button>
        <template v-if="degradedSubsystems.length > 0">
          <span class="pe-status-sep" />
          <button
            type="button"
            class="pe-btn-ghost pe-status-btn pe-status-warn"
            @click="setSettingsTab('system')"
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
        <button
          v-if="vaultSummary !== null"
          type="button"
          class="pe-btn-ghost pe-status-btn pe-status-meta"
          @click="setLibraryTab('vault')"
        >
          <PeIcon
            name="hard-drive"
            :size="11"
          />
          <span>Vault {{ formatBytes(vaultSummary.totalBytes) }}</span>
        </button>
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
  padding: 0 16px;
  border-bottom: 1px solid var(--hairline);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-shrink: 0;
}

.pe-brand-wrap {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}

.pe-brand-mark {
  width: 10px;
  height: 10px;
  background: var(--accent);
  flex-shrink: 0;
}

.pe-brand {
  font-weight: 600;
  font-size: 15px;
  color: var(--text-1);
  white-space: nowrap;
  letter-spacing: -0.015em;
}

.pe-brand-ver {
  font-size: 12px;
  color: var(--text-3);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.pe-nav {
  flex: 1;
  overflow-y: auto;
  padding: 8px 0 12px;
}

.pe-nav-group {
  margin-bottom: 10px;
}

.pe-nav-item-main {
  display: inline-flex;
  align-items: center;
  gap: 11px;
  min-width: 0;
}

.pe-nav-badge {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 20px;
  height: 19px;
  padding: 0 6px;
  border-radius: 3px;
  background: var(--accent-soft);
  border: 1px solid var(--accent-border);
  font-size: 11.5px;
  font-weight: 600;
  color: var(--accent-text);
}

.pe-sidebar-foot {
  flex-shrink: 0;
  padding: 8px;
  border-top: 1px solid var(--hairline);
  background: var(--bg-chrome);
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.pe-sidebar-util {
  width: 100%;
  height: 34px;
  padding: 0 10px;
  border: 1px solid transparent;
  border-radius: 4px;
  background: transparent;
  color: var(--text-2);
  font-size: 13px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  cursor: pointer;
  transition: background-color 100ms ease, color 100ms ease, border-color 100ms ease;
}

.pe-sidebar-util:hover {
  background: var(--bg-surface);
  border-color: var(--hairline);
  color: var(--text-1);
}

.pe-sidebar-util-main {
  display: inline-flex;
  align-items: center;
  gap: 9px;
}

.pe-sidebar-util-main .pe-icon {
  color: var(--text-3);
}

.pe-sidebar-util:hover .pe-sidebar-util-main .pe-icon {
  color: var(--accent-text);
}

.pe-sidebar-util-val {
  font-size: 12px;
  font-weight: 500;
  padding: 2px 7px;
  border-radius: 3px;
  background: var(--bg-elevated);
  border: 1px solid var(--hairline);
  color: var(--text-2);
}

.pe-sidebar-scrim {
  display: none;
}

.pe-center-col {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.pe-toolbar {
  height: var(--pe-toolbar-h);
  flex-shrink: 0;
  background: var(--bg-elevated);
  border-bottom: 1px solid var(--hairline);
  padding: 0 20px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 14px;
  overflow: hidden;
}

.pe-toolbar-left {
  display: flex;
  align-items: center;
  gap: 14px;
  min-width: 0;
  flex: 1;
  height: 100%;
}

.pe-toolbar-heading {
  display: inline-flex;
  align-items: center;
  gap: 9px;
  flex-shrink: 0;
}

.pe-toolbar-icon {
  color: var(--accent-text);
}

.pe-toolbar-title {
  margin: 0;
  font-size: 17px;
  font-weight: 600;
  letter-spacing: -0.015em;
  color: var(--text-1);
  white-space: nowrap;
}

.pe-toolbar-controls {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
  height: 100%;
  padding-left: 14px;
  border-left: 1px solid var(--hairline);
  overflow-x: auto;
  scrollbar-width: none;
}

.pe-toolbar-controls::-webkit-scrollbar {
  display: none;
}

.pe-toolbar-controls:empty {
  display: none;
}

.pe-toolbar-right {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-shrink: 0;
}

.pe-cmd-trigger {
  height: 32px;
  padding: 0 8px 0 11px;
  display: inline-flex;
  align-items: center;
  gap: 9px;
  background: var(--bg-surface);
  border: 1px solid var(--btn-border);
  border-radius: 4px;
  color: var(--text-2);
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
  transition: border-color 100ms ease, color 100ms ease, background-color 100ms ease;
}

.pe-cmd-trigger:hover {
  background: var(--bg-hover);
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
  border-color: var(--accent-border);
  color: var(--text-1);
}

.pe-insp-toggle--active .pe-icon {
  color: var(--accent-text);
}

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
  position: relative;
  width: var(--pe-inspector-w);
  flex-shrink: 0;
  border-left: 1px solid var(--hairline);
  background: var(--bg-surface);
  overflow: hidden;
  display: flex;
  flex-direction: column;
}

.pe-inspector-splitter {
  position: absolute;
  top: 0;
  bottom: 0;
  left: -4px;
  width: 8px;
  cursor: ew-resize;
  z-index: 6;
}

.pe-inspector-splitter::after {
  content: "";
  position: absolute;
  top: 0;
  bottom: 0;
  left: 3px;
  width: 2px;
  background: transparent;
  transition: background-color 110ms ease;
}

.pe-inspector-splitter:hover::after,
.pe-inspector--dragging .pe-inspector-splitter::after {
  background: var(--accent);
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

.pe-statusbar {
  height: var(--pe-statusbar-h);
  flex-shrink: 0;
  background: var(--bg-chrome);
  border-top: 1px solid var(--hairline);
  padding: 0 16px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 14px;
  font-size: 12.5px;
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
  height: 14px;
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
  gap: 7px;
}

.pe-status-btn {
  height: 24px;
  font-size: 12.5px;
  padding: 0 6px;
  gap: 6px;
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

  .pe-inspector-splitter {
    display: none;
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

@media (max-width: 640px) {
  .pe-conn-addr {
    display: none;
  }
}
</style>
