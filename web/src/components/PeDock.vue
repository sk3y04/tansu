<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from "vue";
import PeIcon from "./PeIcon.vue";

const props = withDefaults(
  defineProps<{
    storageKey?: string;
    defaultHeight?: number;
    minHeight?: number;
    maxRatio?: number;
    testid?: string;
    initialCollapsed?: boolean;
  }>(),
  {
    storageKey: "pe.dock.height",
    defaultHeight: 280,
    minHeight: 140,
    maxRatio: 0.78,
    testid: undefined,
    initialCollapsed: false,
  },
);

function readHeight(): number {
  try {
    const raw = window.localStorage.getItem(props.storageKey);
    if (raw !== null) {
      const n = Number(raw);
      if (Number.isFinite(n) && n >= props.minHeight && n <= 1200) return Math.round(n);
    }
  } catch {
    /* storage unavailable */
  }
  return props.defaultHeight;
}

function saveHeight(px: number): void {
  try {
    window.localStorage.setItem(props.storageKey, String(Math.round(px)));
  } catch {
    /* storage unavailable */
  }
}

const dockEl = ref<HTMLElement | null>(null);
const height = ref<number>(readHeight());
const collapsed = ref<boolean>(props.initialCollapsed);
const maximized = ref<boolean>(false);
const dragging = ref<boolean>(false);

let dragStartY = 0;
let dragStartHeight = 0;

function maxAllowedHeight(): number {
  const parent = dockEl.value?.parentElement;
  if (parent && parent.clientHeight > 0) {
    return Math.max(props.minHeight, Math.floor(parent.clientHeight * props.maxRatio));
  }
  return Math.max(props.minHeight, Math.floor(window.innerHeight * 0.7));
}

function clampHeight(px: number): number {
  return Math.min(maxAllowedHeight(), Math.max(props.minHeight, Math.round(px)));
}

const dockStyle = computed(() => {
  if (collapsed.value) {
    return { height: "39px" };
  }
  if (maximized.value) {
    return { height: `${maxAllowedHeight()}px` };
  }
  return { height: `${height.value}px` };
});

function onPointerDown(e: PointerEvent): void {
  if (e.button !== 0) return;
  const target = e.currentTarget as HTMLElement | null;
  target?.setPointerCapture(e.pointerId);
  dragging.value = true;
  dragStartY = e.clientY;
  dragStartHeight = collapsed.value
    ? 39
    : maximized.value
      ? maxAllowedHeight()
      : height.value;
  maximized.value = false;
  document.body.style.userSelect = "none";
  document.body.style.cursor = "ns-resize";
}

function onPointerMove(e: PointerEvent): void {
  if (!dragging.value) return;
  const delta = dragStartY - e.clientY;
  const raw = dragStartHeight + delta;
  if (raw < props.minHeight * 0.6) {
    collapsed.value = true;
    return;
  }
  collapsed.value = false;
  height.value = clampHeight(raw);
}

function finishDrag(e?: PointerEvent): void {
  if (!dragging.value) return;
  dragging.value = false;
  if (e) {
    const target = e.currentTarget as HTMLElement | null;
    if (target?.hasPointerCapture(e.pointerId)) {
      target.releasePointerCapture(e.pointerId);
    }
  }
  document.body.style.userSelect = "";
  document.body.style.cursor = "";
  if (!collapsed.value) {
    saveHeight(height.value);
  }
}

function resetHeight(): void {
  collapsed.value = false;
  maximized.value = false;
  height.value = clampHeight(props.defaultHeight);
  saveHeight(height.value);
}

function onSplitterKeyDown(e: KeyboardEvent): void {
  if (e.key === "ArrowUp") {
    e.preventDefault();
    collapsed.value = false;
    maximized.value = false;
    height.value = clampHeight(height.value + 28);
    saveHeight(height.value);
  } else if (e.key === "ArrowDown") {
    e.preventDefault();
    maximized.value = false;
    const next = height.value - 28;
    if (next < props.minHeight) {
      collapsed.value = true;
    } else {
      height.value = next;
      saveHeight(height.value);
    }
  } else if (e.key === "Home") {
    e.preventDefault();
    resetHeight();
  }
}

function toggleCollapsed(): void {
  collapsed.value = !collapsed.value;
  if (collapsed.value) maximized.value = false;
}

function toggleMaximized(): void {
  if (collapsed.value) {
    collapsed.value = false;
    maximized.value = true;
    return;
  }
  maximized.value = !maximized.value;
}

function expand(): void {
  if (collapsed.value) collapsed.value = false;
}

function onTabsKeyDown(e: KeyboardEvent): void {
  if (e.target !== e.currentTarget) return;
  if (e.key === "Enter" || e.key === " ") {
    e.preventDefault();
    expand();
  }
}

defineExpose({ expand, toggleCollapsed, toggleMaximized, resetHeight });

onBeforeUnmount(() => {
  if (dragging.value) finishDrag();
});
</script>

<template>
  <div
    ref="dockEl"
    :class="[
      'pe-dock-shell',
      {
        'pe-dock-shell--dragging': dragging,
        'pe-dock-shell--collapsed': collapsed,
        'pe-dock-shell--maximized': maximized,
      },
    ]"
    :style="dockStyle"
    :data-testid="testid"
  >
    <div
      class="pe-dock-splitter"
      role="separator"
      aria-orientation="horizontal"
      aria-label="Resize bottom panel"
      :aria-valuenow="collapsed ? 0 : height"
      :aria-valuemin="minHeight"
      tabindex="0"
      title="Drag to resize (double-click to reset)"
      @pointerdown="onPointerDown"
      @pointermove="onPointerMove"
      @pointerup="finishDrag"
      @pointercancel="finishDrag"
      @dblclick="resetHeight"
      @keydown="onSplitterKeyDown"
    />

    <div class="pe-dock-bar">
      <div
        class="pe-dock-tabs"
        role="group"
        aria-label="Dock tabs"
        tabindex="0"
        @click="expand"
        @keydown="onTabsKeyDown"
      >
        <slot name="tabs" />
      </div>

      <div class="pe-dock-right">
        <slot name="actions" />
        <span class="pe-dock-win-sep" />
        <button
          type="button"
          class="pe-btn-ghost pe-dock-win-btn"
          :title="maximized ? 'Restore panel height' : 'Maximize panel height'"
          :aria-label="maximized ? 'Restore panel height' : 'Maximize panel height'"
          @click="toggleMaximized"
        >
          <PeIcon
            :name="maximized ? 'minimize' : 'maximize'"
            :size="12"
          />
        </button>
        <button
          type="button"
          class="pe-btn-ghost pe-dock-win-btn"
          :title="collapsed ? 'Expand panel' : 'Collapse panel'"
          :aria-label="collapsed ? 'Expand panel' : 'Collapse panel'"
          @click="toggleCollapsed"
        >
          <PeIcon
            :name="collapsed ? 'chevron-up' : 'chevron-down'"
            :size="13"
          />
        </button>
      </div>
    </div>

    <div
      v-show="!collapsed"
      class="pe-dock-body"
    >
      <slot />
    </div>
  </div>
</template>

<style scoped>
.pe-dock-shell {
  position: relative;
  flex-shrink: 0;
  border-top: 1px solid var(--hairline);
  background: var(--bg-chrome);
  display: flex;
  flex-direction: column;
  min-height: 39px;
}

.pe-dock-shell:not(.pe-dock-shell--maximized):not(.pe-dock-shell--collapsed):not(.pe-dock-shell--dragging) {
  max-height: min(50%, calc(100% - 170px));
}

.pe-dock-splitter {
  position: absolute;
  top: -4px;
  left: 0;
  right: 0;
  height: 8px;
  cursor: ns-resize;
  z-index: 6;
  background: transparent;
}

.pe-dock-splitter::before {
  content: "";
  position: absolute;
  top: 2px;
  left: 50%;
  transform: translateX(-50%);
  width: 36px;
  height: 3px;
  border-radius: 2px;
  background: var(--border-strong);
  opacity: 0;
  transition: opacity 110ms ease;
}

.pe-dock-splitter:hover::before,
.pe-dock-splitter:focus-visible::before,
.pe-dock-shell--dragging .pe-dock-splitter::before {
  opacity: 1;
  background: var(--accent-text);
}

.pe-dock-splitter::after {
  content: "";
  position: absolute;
  top: 3px;
  left: 0;
  right: 0;
  height: 2px;
  background: transparent;
  transition: background-color 110ms ease;
}

.pe-dock-splitter:hover::after,
.pe-dock-splitter:focus-visible::after,
.pe-dock-shell--dragging .pe-dock-splitter::after {
  background: var(--accent);
}

.pe-dock-splitter:focus-visible {
  outline: none;
}

.pe-dock-right {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  flex-shrink: 0;
}

.pe-dock-win-sep {
  width: 1px;
  height: 14px;
  background: var(--hairline);
  flex-shrink: 0;
}

.pe-dock-win-btn {
  width: 28px;
  height: 28px;
  padding: 0;
  border: 1px solid transparent;
}

.pe-dock-win-btn:hover {
  border-color: var(--btn-border);
}
</style>
