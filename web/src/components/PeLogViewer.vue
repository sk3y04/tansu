<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from "vue";
import { useCopy } from "../composables/useCopy";
import PeIcon from "./PeIcon.vue";

export interface LogLine {
  id: string | number;
  timestamp?: string;
  seq?: number;
  tag?: string;
  text: string;
  level?: "info" | "ok" | "warn" | "error";
}

const props = withDefaults(
  defineProps<{
    lines: LogLine[];
    emptyText?: string;
    followDefault?: boolean;
    copyKey?: string;
    compact?: boolean;
  }>(),
  {
    emptyText: "No output yet.",
    followDefault: true,
    copyKey: "log-output",
    compact: false,
  },
);

const { copiedKey, copy } = useCopy();

const scrollEl = ref<HTMLElement | null>(null);
const following = ref<boolean>(props.followDefault);
const wrapLines = ref<boolean>(true);
const levelFilter = ref<"all" | "issues">("all");
const searchText = ref<string>("");
const unreadCount = ref<number>(0);

let lastScrollTop = 0;

const issueCount = computed(() =>
  props.lines.filter((l) => l.level === "warn" || l.level === "error").length,
);

const visibleLines = computed(() => {
  const q = searchText.value.trim().toLowerCase();
  return props.lines.filter((line) => {
    if (levelFilter.value === "issues" && line.level !== "warn" && line.level !== "error") {
      return false;
    }
    if (q) {
      const hay = `${line.tag ?? ""} ${line.text}`.toLowerCase();
      if (!hay.includes(q)) return false;
    }
    return true;
  });
});

const fullText = computed(() =>
  props.lines
    .map((line) => {
      const parts: string[] = [];
      if (line.timestamp) parts.push(line.timestamp);
      if (line.seq !== undefined) parts.push(`#${line.seq}`);
      if (line.tag) parts.push(`[${line.tag}]`);
      if (line.text) parts.push(line.text);
      return parts.join(" ");
    })
    .join("\n"),
);

function lineColor(level?: LogLine["level"]): string {
  if (level === "error") return "var(--err)";
  if (level === "warn") return "var(--warn)";
  if (level === "ok") return "var(--ok)";
  return "var(--text-2)";
}

function scrollToBottom(): void {
  const el = scrollEl.value;
  if (!el) return;
  el.scrollTop = el.scrollHeight;
  lastScrollTop = el.scrollTop;
}

function enableFollow(): void {
  following.value = true;
  unreadCount.value = 0;
  void nextTick(scrollToBottom);
}

function toggleFollow(): void {
  if (following.value) {
    following.value = false;
  } else {
    enableFollow();
  }
}

function onScroll(): void {
  const el = scrollEl.value;
  if (!el) return;
  const distanceFromBottom = el.scrollHeight - el.scrollTop - el.clientHeight;
  if (el.scrollTop < lastScrollTop && distanceFromBottom > 24) {
    following.value = false;
  } else if (distanceFromBottom <= 16) {
    following.value = true;
    unreadCount.value = 0;
  }
  lastScrollTop = el.scrollTop;
}

watch(
  () => props.lines.length,
  (nextLen, prevLen) => {
    if (nextLen === 0) {
      unreadCount.value = 0;
      if (props.followDefault) following.value = true;
      return;
    }
    if (following.value) {
      void nextTick(scrollToBottom);
    } else if (nextLen > prevLen) {
      unreadCount.value += nextLen - prevLen;
    }
  },
);

watch([levelFilter, searchText], () => {
  if (following.value) {
    void nextTick(scrollToBottom);
  }
});

onMounted(() => {
  if (following.value && props.lines.length > 0) {
    void nextTick(scrollToBottom);
  }
});
</script>

<template>
  <div class="log-root">
    <div class="log-bar">
      <div class="log-bar-left">
        <div
          v-if="!compact"
          class="pe-search-wrap log-search"
        >
          <PeIcon
            name="search"
            :size="12"
            class="pe-search-icon"
          />
          <input
            v-model="searchText"
            class="pe-input log-search-input"
            type="text"
            placeholder="Filter output..."
            aria-label="Filter log output"
          >
          <button
            v-if="searchText"
            type="button"
            class="pe-search-clear"
            aria-label="Clear log filter"
            @click="searchText = ''"
          >
            <PeIcon
              name="close"
              :size="11"
            />
          </button>
        </div>

        <div
          class="pe-seg-group log-seg"
          role="group"
          aria-label="Filter log severity"
        >
          <button
            type="button"
            :class="['pe-seg-btn', { 'pe-seg-btn--active': levelFilter === 'all' }]"
            @click="levelFilter = 'all'"
          >
            <span>All</span>
            <span class="pe-count-tag">{{ lines.length }}</span>
          </button>
          <button
            type="button"
            :class="['pe-seg-btn', { 'pe-seg-btn--active': levelFilter === 'issues' }]"
            @click="levelFilter = 'issues'"
          >
            <span>Warnings &amp; errors</span>
            <span
              :class="['pe-count-tag', { 'log-issue-count': issueCount > 0 }]"
            >{{ issueCount }}</span>
          </button>
        </div>
      </div>

      <div class="log-bar-right">
        <button
          type="button"
          :class="['pe-btn-ghost pe-btn-xs log-toggle', { 'log-toggle--active': following }]"
          :aria-pressed="following"
          title="Automatically scroll to follow the latest line"
          @click="toggleFollow"
        >
          <PeIcon
            name="arrow-down-to-line"
            :size="12"
          />
          <span>Follow</span>
        </button>

        <button
          type="button"
          :class="['pe-btn-ghost pe-btn-xs log-toggle', { 'log-toggle--active': wrapLines }]"
          :aria-pressed="wrapLines"
          title="Wrap long log lines"
          @click="wrapLines = !wrapLines"
        >
          <PeIcon
            name="wrap-text"
            :size="12"
          />
          <span>Wrap</span>
        </button>

        <button
          type="button"
          :class="['pe-btn-ghost pe-btn-xs', { 'pe-btn-copy--done': copiedKey === copyKey }]"
          :disabled="!fullText"
          @click="copy(copyKey, fullText)"
        >
          <PeIcon
            :name="copiedKey === copyKey ? 'check' : 'copy'"
            :size="11"
          />
          <span>{{ copiedKey === copyKey ? "Copied" : "Copy" }}</span>
        </button>
      </div>
    </div>

    <div class="log-viewport-wrap">
      <div
        ref="scrollEl"
        :class="['log-viewport pe-mono', { 'log-viewport--nowrap': !wrapLines }]"
        data-testid="log-viewport"
        @scroll="onScroll"
      >
        <div
          v-for="line in visibleLines"
          :key="line.id"
          class="log-line"
        >
          <span
            v-if="line.timestamp"
            class="log-ts"
          >{{ line.timestamp }}</span>
          <span
            v-if="line.seq !== undefined"
            class="log-seq"
          >#{{ line.seq }}</span>
          <span
            v-if="line.tag"
            class="log-tag"
            :style="{ color: lineColor(line.level) }"
          >[{{ line.tag }}]</span>
          <span
            class="log-msg"
            :style="{ color: lineColor(line.level) }"
          >{{ line.text }}</span>
        </div>

        <div
          v-if="visibleLines.length === 0"
          class="log-empty"
        >
          {{ lines.length === 0 ? emptyText : "No log lines match the active filter." }}
        </div>
      </div>

      <button
        v-if="!following && visibleLines.length > 0"
        type="button"
        class="pe-btn-primary pe-btn-xs log-jump-btn"
        data-testid="log-jump-latest"
        @click="enableFollow"
      >
        <PeIcon
          name="arrow-down"
          :size="12"
        />
        <span>{{ unreadCount > 0 ? `Jump to latest (${unreadCount} new)` : "Follow latest" }}</span>
      </button>
    </div>
  </div>
</template>

<style scoped>
.log-root {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
  background: var(--bg-chrome);
}

.log-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 7px 14px;
  border-bottom: 1px solid var(--hairline);
  background: var(--bg-surface);
  flex-shrink: 0;
  flex-wrap: wrap;
}

.log-bar-left,
.log-bar-right {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.log-search {
  width: 220px;
}

.log-search-input {
  height: 30px;
  font-size: 13px;
}

.log-seg {
  height: 30px;
}

.log-seg .pe-seg-btn {
  height: 24px;
  font-size: 12.5px;
  padding: 0 9px;
}

.log-issue-count {
  background: var(--warn-soft);
  border-color: var(--warn-border);
  color: var(--warn);
}

.log-toggle--active {
  background: var(--bg-selected);
  border-color: var(--accent-border);
  color: var(--text-1);
}

.log-toggle--active .pe-icon {
  color: var(--accent-text);
}

.log-viewport-wrap {
  position: relative;
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
}

.log-viewport {
  flex: 1;
  min-height: 0;
  overflow: auto;
  padding: 12px 16px;
  font-size: 13px;
  line-height: 1.65;
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.log-line {
  display: flex;
  align-items: baseline;
  gap: 10px;
  word-break: break-word;
}

.log-viewport--nowrap .log-line {
  white-space: pre;
  word-break: normal;
}

.log-ts,
.log-seq {
  color: var(--text-3);
  flex-shrink: 0;
  font-variant-numeric: tabular-nums;
}

.log-tag {
  flex-shrink: 0;
}

.log-msg {
  min-width: 0;
  white-space: pre-wrap;
  word-break: break-word;
}

.log-viewport--nowrap .log-msg {
  white-space: pre;
  word-break: normal;
}

.log-empty {
  font-family: var(--pe-font-ui);
  color: var(--text-3);
  font-size: 13px;
  padding: 6px 0;
}

.log-jump-btn {
  position: absolute;
  right: 14px;
  bottom: 10px;
  z-index: 4;
  box-shadow: 0 4px 12px rgba(0, 0, 0, 0.35);
}
</style>
