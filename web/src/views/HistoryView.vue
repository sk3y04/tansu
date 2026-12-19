<script setup lang="ts">
// HistoryView (M2): capture history with relative output dirs, delete and
// clear.
import { onMounted, ref } from "vue";
import { api } from "../api/client";
import PvBadge from "../components/PvBadge.vue";
import PvButton from "../components/PvButton.vue";
import PvEmpty from "../components/PvEmpty.vue";
import PvPanel from "../components/PvPanel.vue";
import PvState from "../components/PvState.vue";

interface HistoryRun {
  id: string;
  url?: string;
  at?: string;
  site?: string;
  itemCount?: number;
  outputDir?: string;
  status?: string;
}

const runs = ref<HistoryRun[]>([]);
const loading = ref(true);
const loadError = ref("");
const acting = ref(false);

async function load() {
  loading.value = true;
  loadError.value = "";
  const { response, error } = await api.GET("/v1/history");
  loading.value = false;
  if (response.ok) {
    const body = (await response.json()) as { runs?: HistoryRun[] };
    runs.value = body.runs ?? [];
  } else {
    loadError.value = JSON.stringify((error as unknown as { error?: unknown })?.error ?? response.status);
  }
}

onMounted(load);

function tone(status?: string): "neutral" | "success" | "warning" | "danger" {
  switch (status) {
    case "completed":
      return "success";
    case "partial":
      return "warning";
    case "failed":
      return "danger";
    default:
      return "neutral";
  }
}

async function remove(id: string) {
  acting.value = true;
  await api.DELETE("/v1/history/{id}", { params: { path: { id } } });
  acting.value = false;
  await load();
}

async function clear() {
  acting.value = true;
  await api.DELETE("/v1/history");
  acting.value = false;
  await load();
}
</script>

<template>
  <div class="history">
    <h2 class="history__title">
      History
    </h2>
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
    <template v-else>
      <PvEmpty
        v-if="runs.length === 0"
        title="No history"
        hint="Completed captures are recorded here."
      >
        <template #actions>
          <PvButton
            size="sm"
            :loading="acting"
            @click="clear"
          >
            Clear history
          </PvButton>
        </template>
      </PvEmpty>
      <PvPanel
        v-else
        title="Captures"
      >
        <template #actions>
          <PvButton
            size="sm"
            variant="danger"
            :loading="acting"
            @click="clear"
          >
            Clear all
          </PvButton>
        </template>
        <table class="history__table">
          <thead>
            <tr>
              <th>When</th>
              <th>Source</th>
              <th>Items</th>
              <th>Output</th>
              <th>Status</th>
              <th aria-label="Actions" />
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="r in runs"
              :key="r.id"
            >
              <td class="pv-mono">
                {{ r.at ?? "" }}
              </td>
              <td class="history__url">
                {{ r.url ?? r.site ?? "" }}
              </td>
              <td class="pv-numeric">
                {{ r.itemCount ?? 0 }}
              </td>
              <td class="pv-mono history__dir">
                {{ r.outputDir ?? "" }}
              </td>
              <td>
                <PvBadge :tone="tone(r.status)">
                  {{ r.status ?? "" }}
                </PvBadge>
              </td>
              <td>
                <PvButton
                  size="sm"
                  variant="ghost"
                  :loading="acting"
                  @click="remove(r.id)"
                >
                  Delete
                </PvButton>
              </td>
            </tr>
          </tbody>
        </table>
      </PvPanel>
    </template>
  </div>
</template>

<style scoped>
.history {
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-4);
  max-width: 64rem;
}
.history__title {
  margin: 0;
  font-family: var(--pv-font-display);
  font-size: 1.5rem;
}
.history__table {
  width: 100%;
  border-collapse: collapse;
  font-size: 0.875rem;
}
.history__table th,
.history__table td {
  text-align: left;
  padding: var(--pv-space-2);
  border-bottom: 1px solid var(--pv-border-subtle);
}
.history__url {
  max-width: 20rem;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.history__dir {
  color: var(--pv-text-faint);
  font-size: 0.8125rem;
}
</style>