<script setup lang="ts">
import { computed, nextTick, ref, watch } from "vue";
import { useAppState } from "../composables/useAppState";
import { VIEWS, type IconName } from "../views/views";
import PeIcon from "./PeIcon.vue";

interface CommandItem {
  id: string;
  label: string;
  category: string;
  icon: IconName;
  run: () => void;
}

const {
  cmdOpen,
  inspectorOpen,
  inspectorPortalCount,
  density,
  theme,
  jobs,
  triggerSystemDoctor,
  triggerVaultVerify,
  setView,
  setActivityTab,
  setSubscriptionsTab,
  setLibraryTab,
  setSettingsTab,
  toggleInspector,
  toggleDensity,
  toggleTheme,
  openJobInJobsView,
} = useAppState();

const query = ref("");
const activeIndex = ref(0);
const inputRef = ref<HTMLInputElement | null>(null);

const commands = computed<CommandItem[]>(() => {
  const list: CommandItem[] = [
    ...VIEWS.map((v) => ({
      id: `nav-${v.id}`,
      label: `Go to ${v.label}`,
      category: "Navigation",
      icon: v.icon,
      run: () => setView(v.id),
    })),
    {
      id: "tab-act-jobs",
      label: "Activity: Live Jobs",
      category: "Workspace",
      icon: "jobs",
      run: () => setActivityTab("jobs"),
    },
    {
      id: "tab-act-sessions",
      label: "Activity: Resumable Sessions",
      category: "Workspace",
      icon: "sessions",
      run: () => setActivityTab("sessions"),
    },
    {
      id: "tab-act-history",
      label: "Activity: History",
      category: "Workspace",
      icon: "history",
      run: () => setActivityTab("history"),
    },
    {
      id: "tab-sub-collections",
      label: "Subscriptions: Collections",
      category: "Workspace",
      icon: "collections",
      run: () => setSubscriptionsTab("collections"),
    },
    {
      id: "tab-sub-watches",
      label: "Subscriptions: Watches",
      category: "Workspace",
      icon: "watches",
      run: () => setSubscriptionsTab("watches"),
    },
    {
      id: "tab-lib-downloads",
      label: "Library: Downloads",
      category: "Workspace",
      icon: "folder",
      run: () => setLibraryTab("downloads"),
    },
    {
      id: "tab-lib-vault",
      label: "Library: Vault Archive",
      category: "Workspace",
      icon: "library",
      run: () => setLibraryTab("vault"),
    },
    {
      id: "tab-lib-backups",
      label: "Library: Vault Backups",
      category: "Workspace",
      icon: "archive",
      run: () => setLibraryTab("backups"),
    },
    {
      id: "tab-set-cookies",
      label: "Settings: Cookies",
      category: "Configure",
      icon: "cookies",
      run: () => setSettingsTab("cookies"),
    },
    {
      id: "tab-set-integrations",
      label: "Settings: Integrations (slskd)",
      category: "Configure",
      icon: "soulseek",
      run: () => setSettingsTab("integrations"),
    },
    {
      id: "tab-set-system",
      label: "Settings: System & Diagnostics",
      category: "Configure",
      icon: "system",
      run: () => setSettingsTab("system"),
    },
    ...(inspectorPortalCount.value > 0
      ? [
          {
            id: "view-inspector",
            label: `${inspectorOpen.value ? "Hide" : "Show"} right inspector`,
            category: "View",
            icon: "inspector" as IconName,
            run: () => toggleInspector(),
          },
        ]
      : []),
    {
      id: "view-density",
      label: `Switch table density to ${density.value === "compact" ? "Comfortable" : "Compact"}`,
      category: "View",
      icon: density.value === "compact" ? "rows-comfortable" : "rows-compact",
      run: () => toggleDensity(),
    },
    {
      id: "app-theme",
      label: `Switch theme to ${theme.value === "graphite" ? "Light Desktop" : "Matte Graphite"}`,
      category: "Appearance",
      icon: theme.value === "graphite" ? "sun" : "moon",
      run: () => toggleTheme(),
    },
    {
      id: "act-doctor",
      label: "System: Run doctor checks",
      category: "Action",
      icon: "stethoscope",
      run: () => {
        setSettingsTab("system");
        triggerSystemDoctor.value++;
      },
    },
    {
      id: "act-verify",
      label: "Library: Verify vault integrity",
      category: "Action",
      icon: "shield",
      run: () => {
        setLibraryTab("vault");
        triggerVaultVerify.value++;
      },
    },
    ...jobs.value.slice(0, 6).map((j) => ({
      id: `job-${j.jobId}`,
      label: `Inspect ${j.jobId}: ${j.urls[0] ?? j.session ?? "job"}`,
      category: "Job",
      icon: "jobs" as IconName,
      run: () => openJobInJobsView(j.jobId),
    })),
  ];

  const q = query.value.trim().toLowerCase();
  if (!q) return list;
  return list.filter(
    (item) =>
      item.label.toLowerCase().includes(q) || item.category.toLowerCase().includes(q),
  );
});

watch(cmdOpen, async (open) => {
  if (open) {
    query.value = "";
    activeIndex.value = 0;
    await nextTick();
    inputRef.value?.focus();
  }
});

watch(commands, (next) => {
  if (activeIndex.value >= next.length) {
    activeIndex.value = Math.max(0, next.length - 1);
  }
});

function close(): void {
  cmdOpen.value = false;
  query.value = "";
}

function execute(item: CommandItem): void {
  item.run();
  close();
}

function onKeyDown(e: KeyboardEvent): void {
  if (e.key === "ArrowDown") {
    e.preventDefault();
    activeIndex.value = Math.min(activeIndex.value + 1, Math.max(0, commands.value.length - 1));
  } else if (e.key === "ArrowUp") {
    e.preventDefault();
    activeIndex.value = Math.max(activeIndex.value - 1, 0);
  } else if (e.key === "Enter" && commands.value[activeIndex.value]) {
    e.preventDefault();
    execute(commands.value[activeIndex.value]);
  } else if (e.key === "Escape") {
    e.preventDefault();
    close();
  }
}
</script>

<template>
  <div
    v-if="cmdOpen"
    class="pe-cmd-backdrop"
    role="dialog"
    aria-modal="true"
    aria-label="Command palette"
    @click="close"
    @keydown.esc="close"
  >
    <div
      class="pe-cmd-panel"
      @click.stop
      @keydown.stop
    >
      <div class="pe-cmd-search">
        <PeIcon
          name="search"
          :size="15"
          class="pe-cmd-search-icon"
        />
        <input
          ref="inputRef"
          v-model="query"
          class="pe-cmd-input"
          type="text"
          placeholder="Type a workspace, tab, action, or job ID..."
          aria-label="Filter commands"
          @keydown="onKeyDown"
        >
        <kbd class="pe-kbd">Esc</kbd>
      </div>
      <div
        class="pe-cmd-list"
        role="listbox"
      >
        <button
          v-for="(item, idx) in commands"
          :key="item.id"
          type="button"
          role="option"
          :aria-selected="idx === activeIndex"
          :class="['pe-cmd-item', { 'pe-cmd-item--active': idx === activeIndex }]"
          @mouseenter="activeIndex = idx"
          @click="execute(item)"
        >
          <span class="pe-cmd-main">
            <PeIcon
              :name="item.icon"
              :size="14"
              class="pe-cmd-item-icon"
            />
            <span class="pe-cmd-label">{{ item.label }}</span>
          </span>
          <span class="pe-cmd-cat">{{ item.category }}</span>
        </button>
        <div
          v-if="commands.length === 0"
          class="pe-cmd-empty"
        >
          No matching commands.
        </div>
      </div>
      <div class="pe-cmd-foot">
        <span class="pe-cmd-hint"><kbd class="pe-kbd">↑↓</kbd> Navigate</span>
        <span class="pe-cmd-hint"><kbd class="pe-kbd">↵</kbd> Run</span>
        <span class="pe-cmd-hint"><kbd class="pe-kbd">Esc</kbd> Close</span>
      </div>
    </div>
  </div>
</template>

<style scoped>
.pe-cmd-backdrop {
  position: fixed;
  inset: 0;
  background: var(--overlay-scrim);
  display: flex;
  justify-content: center;
  align-items: flex-start;
  padding-top: 13vh;
  z-index: 50;
}

.pe-cmd-panel {
  width: min(560px, calc(100vw - 24px));
  background: var(--bg-elevated);
  border: 1px solid var(--border-strong);
  border-radius: 6px;
  box-shadow: 0 16px 40px rgba(0, 0, 0, 0.54);
  overflow: hidden;
}

.pe-cmd-search {
  padding: 12px 16px;
  border-bottom: 1px solid var(--hairline);
  display: flex;
  align-items: center;
  gap: 10px;
}

.pe-cmd-search-icon {
  color: var(--text-3);
}

.pe-cmd-input {
  flex: 1;
  min-width: 0;
  height: 30px;
  padding: 0;
  border: none;
  background: transparent;
  outline: none;
  color: var(--text-1);
  font-size: 14px;
}

.pe-cmd-input:focus-visible {
  outline: none;
}

.pe-cmd-list {
  max-height: 360px;
  overflow-y: auto;
  padding: 6px 0;
}

.pe-cmd-item {
  width: 100%;
  height: 38px;
  padding: 0 16px;
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 14px;
  background: transparent;
  border: none;
  border-left: 3px solid transparent;
  border-radius: 0;
  cursor: pointer;
  text-align: left;
  color: var(--text-1);
  font-size: 14px;
}

.pe-cmd-item--active {
  background: var(--bg-selected);
  border-left-color: var(--accent);
}

.pe-cmd-main {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}

.pe-cmd-item-icon {
  color: var(--text-3);
}

.pe-cmd-item--active .pe-cmd-item-icon {
  color: var(--accent-text);
}

.pe-cmd-label {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.pe-cmd-cat {
  font-size: 12px;
  color: var(--text-3);
  flex-shrink: 0;
}

.pe-cmd-empty {
  padding: 20px 16px;
  font-size: 13px;
  color: var(--text-3);
}

.pe-cmd-foot {
  height: 34px;
  padding: 0 16px;
  border-top: 1px solid var(--hairline);
  background: var(--bg-chrome);
  display: flex;
  align-items: center;
  gap: 16px;
  font-size: 12px;
  color: var(--text-3);
}

.pe-cmd-hint {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}
</style>
