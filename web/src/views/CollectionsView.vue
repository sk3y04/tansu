<script setup lang="ts">
// CollectionsView (M3): named collection sources with a sync button that streams
// live progress from the collection-sync task over SSE.
import { computed, onMounted, ref } from "vue";
import { api } from "../api/client";
import { useJobEvents } from "../composables/useJobEvents";
import PvBadge from "../components/PvBadge.vue";
import PvButton from "../components/PvButton.vue";
import PvEmpty from "../components/PvEmpty.vue";
import PvPanel from "../components/PvPanel.vue";
import PvProgress from "../components/PvProgress.vue";
import PvState from "../components/PvState.vue";

interface Collection {
  name: string;
  url: string;
  site?: string;
  addedAt?: string;
  lastSyncAt?: string;
  lastSyncStatus?: string;
  seenCount?: number;
}

const collections = ref<Collection[]>([]);
const loading = ref(true);
const loadError = ref("");
const message = ref("");

// Add form.
const newName = ref("");
const newUrl = ref("");
const adding = ref(false);

// The single active sync task (one at a time is the common case). Its stream
// drives the inline progress on the matching card.
const syncTask = ref<{ name: string; taskId: string } | null>(null);
const syncTaskId = computed<string | null>(() => syncTask.value?.taskId ?? null);
const { events, ended } = useJobEvents(syncTaskId);

async function load() {
  loading.value = true;
  loadError.value = "";
  const { response } = await api.GET("/v1/collections");
  loading.value = false;
  if (response.ok) {
    const body = (await response.json()) as { collections?: Collection[] };
    collections.value = body.collections ?? [];
  } else {
    loadError.value = `Could not load collections (${response.status}).`;
  }
}

onMounted(load);

async function add() {
  const name = newName.value.trim();
  const url = newUrl.value.trim();
  if (!name || !url) return;
  adding.value = true;
  message.value = "";
  const res = await api.POST("/v1/collections", { body: { name, url } });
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
  const res = await api.DELETE("/v1/collections/{name}", { params: { path: { name } } });
  if (!res.response.ok) {
    const e = res.error as { error?: { message?: string } } | undefined;
    message.value = e?.error?.message ?? `Delete failed (${res.response.status}).`;
  }
  await load();
}

function sync(name: string) {
  message.value = "";
  void (async () => {
    const res = await api.POST("/v1/collections/{name}/sync", { params: { path: { name } } });
    if (!res.response.ok) {
      const e = res.error as { error?: { message?: string } } | undefined;
      message.value = e?.error?.message ?? `Sync failed (${res.response.status}).`;
      return;
    }
    const ref = (await res.response.json()) as { jobId?: string };
    if (ref.jobId) syncTask.value = { name, taskId: ref.jobId };
  })();
}

// Derive the live progress view for the active sync task.
const activeSync = computed(() => {
  if (!syncTask.value) return null;
  const evs = events.value;
  const last = evs.length ? evs[evs.length - 1] : undefined;
  const stageEv = [...evs].reverse().find((e) => e.kind === "stage_changed");
  const progEv = [...evs].reverse().find((e) => e.kind === "progress" && e.total);
  const summaryEv = [...evs].reverse().find((e) => e.kind === "summary" && e.summary);
  return {
    name: syncTask.value.name,
    stage: stageEv?.stage ?? last?.stage ?? "",
    done: ended.value,
    summary: summaryEv?.summary,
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
    default:
      return "neutral";
  }
}
</script>

<template>
  <div class="collections">
    <h2 class="collections__title">
      Collections
    </h2>
    <p
      v-if="message"
      class="collections__message"
      role="status"
    >
      {{ message }}
    </p>

    <form
      class="collections__add"
      @submit.prevent="add"
    >
      <label
        class="collections__label"
        for="col-name"
      >Name</label>
      <input
        id="col-name"
        v-model="newName"
        class="collections__input"
        type="text"
        placeholder="my-feed"
        autocomplete="off"
      >
      <label
        class="collections__label"
        for="col-url"
      >Source URL</label>
      <input
        id="col-url"
        v-model="newUrl"
        class="collections__input"
        type="url"
        placeholder="https://example.com/feed"
        autocomplete="off"
      >
      <PvButton
        type="submit"
        variant="primary"
        :disabled="!newName.trim() || !newUrl.trim()"
        :loading="adding"
      >
        Add collection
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
      v-else-if="collections.length === 0"
      title="No collections"
      hint="Add a source above to sync it on demand."
    />
    <PvPanel
      v-for="c in collections"
      v-else
      :key="c.name"
      :title="c.name"
    >
      <template #actions>
        <PvButton
          size="sm"
          :loading="activeSync?.name === c.name && !activeSync.done"
          @click="sync(c.name)"
        >
          Sync
        </PvButton>
        <PvButton
          size="sm"
          variant="danger"
          @click="remove(c.name)"
        >
          Delete
        </PvButton>
      </template>
      <div class="collections__meta">
        <a
          class="collections__url pv-mono"
          :href="c.url"
          target="_blank"
          rel="noreferrer"
        >{{ c.url }}</a>
        <PvBadge
          v-if="c.site"
          tone="neutral"
        >
          {{ c.site }}
        </PvBadge>
        <PvBadge :tone="tone(c.lastSyncStatus)">
          {{ c.lastSyncStatus ?? "never synced" }}
        </PvBadge>
        <span
          v-if="c.seenCount"
          class="pv-numeric collections__seen"
        >{{ c.seenCount }} seen</span>
      </div>
      <div
        v-if="activeSync?.name === c.name"
        class="collections__progress"
      >
        <PvProgress
          v-if="activeSync.progress"
          :value="activeSync.progress.written"
          :max="activeSync.progress.total"
        />
        <p
          v-else-if="!activeSync.done"
          class="collections__stage"
        >
          {{ activeSync.stage ? `Syncing — ${activeSync.stage}` : "Syncing…" }}
        </p>
        <p
          v-else
          class="collections__summary"
        >
          Synced: {{ activeSync.summary?.done ?? 0 }} new,
          {{ activeSync.summary?.failed ?? 0 }} failed,
          {{ activeSync.summary?.skipped ?? 0 }} skipped
        </p>
      </div>
    </PvPanel>
  </div>
</template>

<style scoped>
.collections {
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-4);
  max-width: 60rem;
}
.collections__title {
  margin: 0;
  font-family: var(--pv-font-display);
  font-size: 1.5rem;
}
.collections__message {
  margin: 0;
  font-size: 0.875rem;
  color: var(--pv-warning);
}
.collections__add {
  display: grid;
  grid-template-columns: auto 1fr;
  gap: var(--pv-space-2) var(--pv-space-3);
  align-items: center;
  padding: var(--pv-space-4);
  background: var(--pv-bg-elevated);
  border: 1px solid var(--pv-border-subtle);
  border-radius: var(--pv-radius-lg);
}
.collections__label {
  font-size: 0.8125rem;
  color: var(--pv-text-muted);
}
.collections__input {
  background: var(--pv-surface-1);
  border: 1px solid var(--pv-border-strong);
  border-radius: var(--pv-radius-sm);
  color: var(--pv-text);
  font-size: 0.875rem;
  padding: var(--pv-space-2) var(--pv-space-3);
}
.collections__input:focus-visible {
  outline: 2px solid var(--pv-accent);
  outline-offset: 2px;
}
.collections__add button {
  grid-column: 1 / -1;
  justify-self: start;
}
.collections__meta {
  display: flex;
  align-items: center;
  gap: var(--pv-space-3);
  flex-wrap: wrap;
  font-size: 0.875rem;
}
.collections__url {
  color: var(--pv-text-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 26rem;
}
.collections__seen {
  color: var(--pv-text-faint);
  font-size: 0.75rem;
}
.collections__progress {
  margin-top: var(--pv-space-3);
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-2);
}
.collections__stage,
.collections__summary {
  margin: 0;
  font-size: 0.8125rem;
  color: var(--pv-text-muted);
}
</style>