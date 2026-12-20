<script setup lang="ts">
// WatchesView (M3): watched URLs with a run button that streams live progress
// from the watch-run task over SSE.
import { computed, onMounted, ref } from "vue";
import { api } from "../api/client";
import { useJobEvents } from "../composables/useJobEvents";
import PvBadge from "../components/PvBadge.vue";
import PvButton from "../components/PvButton.vue";
import PvEmpty from "../components/PvEmpty.vue";
import PvPanel from "../components/PvPanel.vue";
import PvProgress from "../components/PvProgress.vue";
import PvState from "../components/PvState.vue";

interface Watch {
  name: string;
  url: string;
  addedAt?: string;
  lastRunAt?: string;
  lastRunStatus?: string;
  lastRunDurationMs?: number;
}

const watches = ref<Watch[]>([]);
const loading = ref(true);
const loadError = ref("");
const message = ref("");

const newName = ref("");
const newUrl = ref("");
const adding = ref(false);

const runTask = ref<{ name: string; taskId: string } | null>(null);
const runTaskId = computed<string | null>(() => runTask.value?.taskId ?? null);
const { events, ended } = useJobEvents(runTaskId);

async function load() {
  loading.value = true;
  loadError.value = "";
  const { response } = await api.GET("/v1/watches");
  loading.value = false;
  if (response.ok) {
    const body = (await response.json()) as { watches?: Watch[] };
    watches.value = body.watches ?? [];
  } else {
    loadError.value = `Could not load watches (${response.status}).`;
  }
}

onMounted(load);

async function add() {
  const name = newName.value.trim();
  const url = newUrl.value.trim();
  if (!name || !url) return;
  adding.value = true;
  message.value = "";
  const res = await api.POST("/v1/watches", { body: { name, url } });
  adding.value = false;
  if (!res.response.ok) {
    const e = res.error as { error?: { message?: string } } | undefined;
    message.value = e?.error?.message ?? `Add failed (${res.response.status}).`;
    return;
  }
  newName.value = "";
  newUrl.value = "";
  await load();
}

async function remove(name: string) {
  message.value = "";
  const res = await api.DELETE("/v1/watches/{name}", { params: { path: { name } } });
  if (!res.response.ok) {
    const e = res.error as { error?: { message?: string } } | undefined;
    message.value = e?.error?.message ?? `Delete failed (${res.response.status}).`;
  }
  await load();
}

function run(name: string) {
  message.value = "";
  void (async () => {
    const res = await api.POST("/v1/watches/{name}/run", { params: { path: { name } } });
    if (!res.response.ok) {
      const e = res.error as { error?: { message?: string } } | undefined;
      message.value = e?.error?.message ?? `Run failed (${res.response.status}).`;
      return;
    }
    const ref = (await res.response.json()) as { jobId?: string };
    if (ref.jobId) runTask.value = { name, taskId: ref.jobId };
  })();
}

const activeRun = computed(() => {
  if (!runTask.value) return null;
  const evs = events.value;
  const last = evs.length ? evs[evs.length - 1] : undefined;
  const stageEv = [...evs].reverse().find((e) => e.kind === "stage_changed");
  const progEv = [...evs].reverse().find((e) => e.kind === "progress" && e.total);
  return {
    name: runTask.value.name,
    stage: stageEv?.stage ?? last?.stage ?? "",
    done: ended.value,
    progress: progEv ? { written: progEv.written ?? 0, total: progEv.total ?? 0 } : null,
  };
});

function tone(status?: string): "neutral" | "accent" | "success" | "warning" | "danger" {
  switch (status) {
    case "success":
      return "success";
    case "failed":
      return "danger";
    case "running":
      return "accent";
    case "interrupted":
      return "warning";
    default:
      return "neutral";
  }
}
</script>

<template>
  <div class="watches">
    <h2 class="watches__title">
      Watches
    </h2>
    <p
      v-if="message"
      class="watches__message"
      role="status"
    >
      {{ message }}
    </p>

    <form
      class="watches__add"
      @submit.prevent="add"
    >
      <label
        class="watches__label"
        for="watch-name"
      >Name</label>
      <input
        id="watch-name"
        v-model="newName"
        class="watches__input"
        type="text"
        placeholder="my-watch"
        autocomplete="off"
      >
      <label
        class="watches__label"
        for="watch-url"
      >URL</label>
      <input
        id="watch-url"
        v-model="newUrl"
        class="watches__input"
        type="url"
        placeholder="https://example.com/video"
        autocomplete="off"
      >
      <PvButton
        type="submit"
        variant="primary"
        :disabled="!newName.trim() || !newUrl.trim()"
        :loading="adding"
      >
        Add watch
      </PvButton>
    </form>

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
      v-else-if="watches.length === 0"
      title="No watches"
      hint="Add a URL above to run it on demand."
    />
    <PvPanel
      v-for="w in watches"
      v-else
      :key="w.name"
      :title="w.name"
    >
      <template #actions>
        <PvButton
          size="sm"
          :loading="activeRun?.name === w.name && !activeRun.done"
          @click="run(w.name)"
        >
          Run
        </PvButton>
        <PvButton
          size="sm"
          variant="danger"
          @click="remove(w.name)"
        >
          Delete
        </PvButton>
      </template>
      <div class="watches__meta">
        <a
          class="watches__url pv-mono"
          :href="w.url"
          target="_blank"
          rel="noreferrer"
        >{{ w.url }}</a>
        <PvBadge :tone="tone(w.lastRunStatus)">
          {{ w.lastRunStatus ?? "never run" }}
        </PvBadge>
        <span
          v-if="typeof w.lastRunDurationMs === 'number'"
          class="pv-numeric watches__dur"
        >{{ w.lastRunDurationMs }} ms</span>
      </div>
      <div
        v-if="activeRun?.name === w.name"
        class="watches__progress"
      >
        <PvProgress
          v-if="activeRun.progress"
          :value="activeRun.progress.written"
          :max="activeRun.progress.total"
        />
        <p
          v-else-if="!activeRun.done"
          class="watches__stage"
        >
          {{ activeRun.stage ? `Running — ${activeRun.stage}` : "Running…" }}
        </p>
        <p
          v-else
          class="watches__done"
        >
          Run complete.
        </p>
      </div>
    </PvPanel>
  </div>
</template>

<style scoped>
.watches {
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-4);
  max-width: 60rem;
}
.watches__title {
  margin: 0;
  font-family: var(--pv-font-display);
  font-size: 1.5rem;
}
.watches__message {
  margin: 0;
  font-size: 0.875rem;
  color: var(--pv-warning);
}
.watches__add {
  display: grid;
  grid-template-columns: auto 1fr;
  gap: var(--pv-space-2) var(--pv-space-3);
  align-items: center;
  padding: var(--pv-space-4);
  background: var(--pv-bg-elevated);
  border: 1px solid var(--pv-border-subtle);
  border-radius: var(--pv-radius-lg);
}
.watches__label {
  font-size: 0.8125rem;
  color: var(--pv-text-muted);
}
.watches__input {
  background: var(--pv-surface-1);
  border: 1px solid var(--pv-border-strong);
  border-radius: var(--pv-radius-sm);
  color: var(--pv-text);
  font-size: 0.875rem;
  padding: var(--pv-space-2) var(--pv-space-3);
}
.watches__input:focus-visible {
  outline: 2px solid var(--pv-accent);
  outline-offset: 2px;
}
.watches__add button {
  grid-column: 1 / -1;
  justify-self: start;
}
.watches__meta {
  display: flex;
  align-items: center;
  gap: var(--pv-space-3);
  flex-wrap: wrap;
  font-size: 0.875rem;
}
.watches__url {
  color: var(--pv-text-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 26rem;
}
.watches__dur {
  color: var(--pv-text-faint);
  font-size: 0.75rem;
}
.watches__progress {
  margin-top: var(--pv-space-3);
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-2);
}
.watches__stage,
.watches__done {
  margin: 0;
  font-size: 0.8125rem;
  color: var(--pv-text-muted);
}
</style>