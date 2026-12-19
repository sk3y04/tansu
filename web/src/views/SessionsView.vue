<script setup lang="ts">
// SessionsView (M2): resumable session list with per-entry status, resume and
// retry-failed actions, delete.
import { onMounted, ref } from "vue";
import { api } from "../api/client";
import PvBadge from "../components/PvBadge.vue";
import PvButton from "../components/PvButton.vue";
import PvEmpty from "../components/PvEmpty.vue";
import PvPanel from "../components/PvPanel.vue";
import PvState from "../components/PvState.vue";

interface SessionEntry {
  url: string;
  status: string;
  attempts?: number;
  lastError?: string;
}
interface Session {
  name: string;
  createdAt?: string;
  updatedAt?: string;
  entries: SessionEntry[];
}

const sessions = ref<Session[]>([]);
const loading = ref(true);
const loadError = ref("");
const acting = ref<string | null>(null);
const message = ref("");

async function load() {
  loading.value = true;
  loadError.value = "";
  const { response, error } = await api.GET("/v1/sessions");
  loading.value = false;
  if (response.ok) {
    const body = (await response.json()) as { sessions?: Session[] };
    sessions.value = body.sessions ?? [];
  } else {
    loadError.value = JSON.stringify((error as unknown as { error?: unknown })?.error ?? response.status);
  }
}

onMounted(load);

function tone(status?: string): "neutral" | "accent" | "success" | "warning" | "danger" {
  switch (status) {
    case "succeeded":
      return "success";
    case "running":
      return "accent";
    case "failed":
      return "danger";
    case "skipped":
      return "warning";
    default:
      return "neutral";
  }
}

async function act(kind: "resume" | "retry" | "delete", name: string) {
  acting.value = name + kind;
  message.value = "";
  let res;
  if (kind === "delete") {
    res = await api.DELETE("/v1/sessions/{name}", { params: { path: { name } } });
  } else if (kind === "resume") {
    res = await api.POST("/v1/sessions/{name}/resume", { params: { path: { name } } });
  } else {
    res = await api.POST("/v1/sessions/{name}/retry-failed", { params: { path: { name } } });
  }
  acting.value = null;
  if (!res.response.ok) {
    const e = res.error as { error?: { message?: string } } | undefined;
    message.value = e?.error?.message ?? `request failed (${res.response.status})`;
  }
  await load();
}
</script>

<template>
  <div class="sessions">
    <h2 class="sessions__title">
      Sessions
    </h2>
    <p
      v-if="message"
      class="sessions__message"
    >
      {{ message }}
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
      v-else-if="sessions.length === 0"
      title="No sessions"
      hint="Sessions are created automatically when you download."
    />
    <PvPanel
      v-for="s in sessions"
      v-else
      :key="s.name"
      :title="s.name"
    >
      <template #actions>
        <PvButton
          size="sm"
          :loading="acting === s.name + 'resume'"
          @click="act('resume', s.name)"
        >
          Resume
        </PvButton>
        <PvButton
          size="sm"
          :loading="acting === s.name + 'retry'"
          @click="act('retry', s.name)"
        >
          Retry failed
        </PvButton>
        <PvButton
          size="sm"
          variant="danger"
          :loading="acting === s.name + 'delete'"
          @click="act('delete', s.name)"
        >
          Delete
        </PvButton>
      </template>
      <ul class="sessions__entries">
        <li
          v-for="e in s.entries"
          :key="e.url"
          class="sessions__entry"
        >
          <span class="sessions__url pv-mono">{{ e.url }}</span>
          <PvBadge :tone="tone(e.status)">
            {{ e.status }}
          </PvBadge>
          <span
            v-if="e.attempts"
            class="pv-numeric sessions__attempts"
          >×{{ e.attempts }}</span>
          <span
            v-if="e.lastError"
            class="sessions__error"
          >{{ e.lastError }}</span>
        </li>
      </ul>
    </PvPanel>
  </div>
</template>

<style scoped>
.sessions {
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-4);
  max-width: 60rem;
}
.sessions__title {
  margin: 0;
  font-family: var(--pv-font-display);
  font-size: 1.5rem;
}
.sessions__message {
  margin: 0;
  font-size: 0.875rem;
  color: var(--pv-warning);
}
.sessions__entries {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-2);
}
.sessions__entry {
  display: flex;
  align-items: center;
  gap: var(--pv-space-3);
  flex-wrap: wrap;
  font-size: 0.875rem;
}
.sessions__url {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 28rem;
}
.sessions__attempts {
  color: var(--pv-text-faint);
  font-size: 0.75rem;
}
.sessions__error {
  color: var(--pv-danger);
  font-size: 0.8125rem;
}
</style>