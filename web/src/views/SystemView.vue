<script setup lang="ts">
import { computed, onMounted, ref, watch } from "vue";
import { api, eventStream } from "../api/client";
import PeIcon from "../components/PeIcon.vue";
import { useAppState, useViewInspector } from "../composables/useAppState";
import { useCopy } from "../composables/useCopy";
import {
  apiErrorMessage,
  formatUptime,
  statusColorVar,
  statusLabel,
} from "../composables/useFormat";

useViewInspector();

interface DoctorCheck {
  name: string;
  status: "ok" | "warning" | "fail" | "skipped";
  detail?: string;
}

interface UpdateCheck {
  current: string;
  state: "up_to_date" | "update_available" | "check_failed";
  latest?: string;
  detail?: string;
}

interface InstallEvent {
  kind: "output" | "done" | "error";
  tool?: string;
  line?: string;
  ok?: boolean;
}

interface DiagnosticsBundle {
  exportedAt: string;
  redacted: boolean;
  version: string;
  tools: { name: string; required: boolean; available: boolean }[];
  subsystems: { subsystem: string; state: string; reason?: string }[];
}

const {
  health,
  tools,
  subsystems,
  triggerSystemDoctor,
  refreshHealth,
  refreshCapabilities,
} = useAppState();
const { copiedKey, copy } = useCopy();

const doctorRunning = ref(false);
const doctorError = ref("");
const checks = ref<DoctorCheck[]>([]);

const updateRunning = ref(false);
const updateError = ref("");
const updateInfo = ref<UpdateCheck | null>(null);

const installing = ref(false);
const installError = ref("");
const installLog = ref<string[]>([]);

const diagnostics = ref<DiagnosticsBundle | null>(null);
const torrentRunner = ref("");
const slskState = ref("");
const slskDetail = ref("");

const componentsTable = computed(() => {
  const doctorByName = new Map(checks.value.map((c) => [c.name, c]));
  const rows: { name: string; detail: string; status: string }[] = [
    {
      name: "provenance-engine",
      detail: `${health.value?.listenAddr || "localhost:8791"} (${health.value?.version || "unknown"})`,
      status: health.value?.status === "ok" ? "ok" : "warning",
    },
  ];
  for (const t of tools.value) {
    const doc = doctorByName.get(t.name);
    rows.push({
      name: t.name,
      detail: doc?.detail || (t.available ? "Available on host" : "Not found"),
      status: t.available ? "ok" : t.required ? "fail" : "skipped",
    });
  }
  if (torrentRunner.value) {
    rows.push({
      name: "torrent-queue",
      detail: `runner: ${torrentRunner.value}`,
      status: torrentRunner.value === "owned" ? "ok" : "warning",
    });
  }
  if (slskState.value) {
    rows.push({
      name: "slskd bridge",
      detail: slskDetail.value || slskState.value,
      status: slskState.value,
    });
  }
  return rows;
});

async function loadOverview(): Promise<void> {
  await Promise.all([refreshHealth(), refreshCapabilities()]);
  const [diagRes, torRes, slskRes] = await Promise.all([
    api.GET("/api/v1/diagnostics"),
    api.GET("/api/v1/torrents/status"),
    api.GET("/api/v1/soulseek/health"),
  ]);
  if (diagRes.response.ok && diagRes.data) {
    diagnostics.value = diagRes.data as unknown as DiagnosticsBundle;
  }
  if (torRes.response.ok && torRes.data) {
    const t = torRes.data as unknown as { runner?: string };
    torrentRunner.value = t.runner ?? "";
  }
  if (slskRes.response.ok && slskRes.data) {
    const s = slskRes.data as unknown as { state?: string; detail?: string };
    slskState.value = s.state ?? "";
    slskDetail.value = s.detail ?? "";
  }
}

async function runDoctor(): Promise<void> {
  doctorRunning.value = true;
  doctorError.value = "";
  const { data, error, response } = await api.POST("/api/v1/doctor");
  doctorRunning.value = false;
  if (!response.ok || !data) {
    doctorError.value = apiErrorMessage(response.status, error, `Doctor failed (${response.status})`);
    return;
  }
  const rep = data as unknown as { checks?: DoctorCheck[] };
  checks.value = rep.checks ?? [];
}

async function runUpdateCheck(): Promise<void> {
  updateRunning.value = true;
  updateError.value = "";
  const { data, error, response } = await api.POST("/api/v1/update-check");
  updateRunning.value = false;
  if (!response.ok || !data) {
    updateError.value = apiErrorMessage(response.status, error, `Update check failed (${response.status})`);
    return;
  }
  updateInfo.value = data as unknown as UpdateCheck;
}

async function runInstall(): Promise<void> {
  installing.value = true;
  installError.value = "";
  installLog.value = [];
  const { url, headers } = eventStream("/api/v1/install");
  let res: Response;
  try {
    res = await fetch(url, { method: "POST", headers });
  } catch {
    installError.value = "Could not reach the server.";
    installing.value = false;
    return;
  }
  if (!res.ok || !res.body) {
    installError.value = `Install failed (${res.status}).`;
    installing.value = false;
    return;
  }

  const reader = res.body.getReader();
  const decoder = new TextDecoder();
  let buf = "";
  try {
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      buf += decoder.decode(value, { stream: true });
      let sep: number;
      while ((sep = buf.indexOf("\n\n")) >= 0) {
        const frame = buf.slice(0, sep);
        buf = buf.slice(sep + 2);
        const dataLine = frame.split("\n").find((l) => l.startsWith("data:"));
        if (!dataLine) continue;
        try {
          const ev = JSON.parse(dataLine.slice(5).trim()) as InstallEvent;
          if (ev.kind === "output") {
            installLog.value.push(ev.tool ? `[${ev.tool}] ${ev.line ?? ""}` : (ev.line ?? ""));
          } else if (ev.kind === "done") {
            installLog.value.push(ev.ok === false ? "[done] failed" : `[done] ${ev.line ?? "tools ready"}`);
          } else if (ev.kind === "error") {
            installLog.value.push(`[error] ${ev.line ?? "unknown"}`);
          }
        } catch {
          /* skip malformed SSE frame */
        }
      }
    }
  } finally {
    installing.value = false;
    await loadOverview();
    await runDoctor();
  }
}

function downloadDiagnostics(): void {
  if (!diagnostics.value) return;
  const blob = new Blob([JSON.stringify(diagnostics.value, null, 2)], {
    type: "application/json",
  });
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = "provenance-diagnostics.json";
  a.click();
  URL.revokeObjectURL(url);
}

watch(triggerSystemDoctor, () => {
  void runDoctor();
});

onMounted(() => {
  void loadOverview();
  void runDoctor();
});
</script>

<template>
  <div class="sys-root">
    <Teleport to="#pe-toolbar-controls">
      <button
        type="button"
        class="pe-btn-secondary pe-btn-sm"
        title="Run host prerequisite doctor checks"
        :disabled="doctorRunning"
        @click="runDoctor"
      >
        <PeIcon
          name="stethoscope"
          :size="13"
        />
        <span>{{ doctorRunning ? "Running..." : "Run doctor" }}</span>
      </button>
      <button
        type="button"
        class="pe-btn-secondary pe-btn-sm"
        title="Check for newer provenance-engine releases"
        :disabled="updateRunning"
        @click="runUpdateCheck"
      >
        <PeIcon
          name="update"
          :size="13"
        />
        <span>{{ updateRunning ? "Checking..." : "Updates" }}</span>
      </button>
      <button
        type="button"
        class="pe-btn-secondary pe-btn-sm"
        title="Download or pre-warm external extractor binaries"
        :disabled="installing"
        @click="runInstall"
      >
        <PeIcon
          name="wrench"
          :size="13"
        />
        <span>{{ installing ? "Installing..." : "Pre-warm" }}</span>
      </button>
      <span class="pe-toolbar-sep" />
      <button
        type="button"
        class="pe-btn-ghost pe-btn-sm"
        title="Export redacted diagnostics JSON"
        :disabled="!diagnostics"
        @click="downloadDiagnostics"
      >
        <PeIcon
          name="download"
          :size="13"
        />
        <span>Export</span>
      </button>
    </Teleport>

    <div class="sys-scroll">
      <!-- Engine components table -->
      <section class="sys-section">
        <div class="sys-section-head">
          <span class="sys-section-title">
            <PeIcon
              name="system"
              :size="14"
              class="sys-section-icon"
            />
            <span>Engine components</span>
          </span>
          <span class="pe-tabular sys-section-count">{{ componentsTable.length }}</span>
        </div>
        <table class="pe-table sys-table">
          <thead>
            <tr>
              <th style="width: 180px">
                Component
              </th>
              <th>Binary / Endpoint</th>
              <th
                class="pe-num-col"
                style="width: 126px"
              >
                Status
              </th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="row in componentsTable"
              :key="row.name"
            >
              <td style="font-weight: 500">
                {{ row.name }}
              </td>
              <td class="pe-mono sys-muted">
                {{ row.detail }}
              </td>
              <td class="pe-num-col">
                <span
                  class="pe-status-inline sys-status-right"
                  :style="{ color: statusColorVar(row.status) }"
                >
                  <span
                    class="pe-status-sq"
                    :style="{ background: statusColorVar(row.status) }"
                  />
                  <span>{{ statusLabel(row.status) }}</span>
                </span>
              </td>
            </tr>
          </tbody>
        </table>
      </section>

      <!-- Subsystems table -->
      <section class="sys-section">
        <div class="sys-section-head">
          <span class="sys-section-title">
            <PeIcon
              name="database"
              :size="14"
              class="sys-section-icon"
            />
            <span>Subsystems</span>
          </span>
          <span class="pe-tabular sys-section-count">{{ subsystems.length }}</span>
        </div>
        <table class="pe-table sys-table">
          <thead>
            <tr>
              <th style="width: 180px">
                Subsystem
              </th>
              <th>Detail</th>
              <th
                class="pe-num-col"
                style="width: 126px"
              >
                State
              </th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="sub in subsystems"
              :key="sub.subsystem"
            >
              <td style="font-weight: 500">
                {{ sub.subsystem }}
              </td>
              <td class="sys-muted">
                {{ sub.reason || "Operational" }}
              </td>
              <td class="pe-num-col">
                <span
                  class="pe-status-inline sys-status-right"
                  :style="{ color: statusColorVar(sub.state) }"
                >
                  <span
                    class="pe-status-sq"
                    :style="{ background: statusColorVar(sub.state) }"
                  />
                  <span>{{ statusLabel(sub.state) }}</span>
                </span>
              </td>
            </tr>
          </tbody>
        </table>
      </section>

      <!-- Doctor checks table -->
      <section class="sys-section">
        <div class="sys-section-head">
          <span class="sys-section-title">
            <PeIcon
              name="stethoscope"
              :size="14"
              class="sys-section-icon"
            />
            <span>Doctor checks</span>
          </span>
          <span
            v-if="doctorError"
            style="color: var(--err); font-size: 12px"
          >{{ doctorError }}</span>
          <span
            v-else
            class="pe-tabular sys-section-count"
          >{{ checks.length }}</span>
        </div>
        <table class="pe-table sys-table">
          <thead>
            <tr>
              <th style="width: 180px">
                Check
              </th>
              <th>Detail</th>
              <th
                class="pe-num-col"
                style="width: 126px"
              >
                Status
              </th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="c in checks"
              :key="c.name"
            >
              <td style="font-weight: 500">
                {{ c.name }}
              </td>
              <td class="pe-mono sys-muted">
                {{ c.detail || "—" }}
              </td>
              <td class="pe-num-col">
                <span
                  class="pe-status-inline sys-status-right"
                  :style="{ color: statusColorVar(c.status) }"
                >
                  <span
                    class="pe-status-sq"
                    :style="{ background: statusColorVar(c.status) }"
                  />
                  <span>{{ statusLabel(c.status) }}</span>
                </span>
              </td>
            </tr>
            <tr v-if="checks.length === 0">
              <td
                colspan="3"
                class="sys-empty"
              >
                {{ doctorRunning ? "Running doctor checks..." : "Click Run doctor in the toolbar to probe host prerequisites." }}
              </td>
            </tr>
          </tbody>
        </table>
      </section>

      <!-- Update check & tool pre-warm log -->
      <section
        v-if="updateInfo || updateError || installLog.length || installError"
        class="sys-section"
      >
        <div class="sys-section-title">
          Maintenance output
        </div>

        <div
          v-if="updateError"
          class="pe-mono-box"
          style="color: var(--err); margin-bottom: 10px"
        >
          {{ updateError }}
        </div>
        <div
          v-else-if="updateInfo"
          class="pe-banner"
          style="margin-bottom: 10px"
        >
          <span :style="{ color: statusColorVar(updateInfo.state) }">{{ statusLabel(updateInfo.state) }}</span>
          <span class="pe-tabular sys-muted">
            Current {{ updateInfo.current }}<template v-if="updateInfo.latest"> → Latest {{ updateInfo.latest }}</template>
          </span>
          <span
            v-if="updateInfo.detail"
            class="sys-muted"
          >{{ updateInfo.detail }}</span>
        </div>

        <div
          v-if="installError"
          class="pe-mono-box"
          style="color: var(--err)"
        >
          {{ installError }}
        </div>
        <pre
          v-else-if="installLog.length"
          class="pe-mono-box sys-log"
        >{{ installLog.join("\n") }}</pre>
      </section>
    </div>

    <Teleport to="#pe-inspector-content">
      <div class="pe-insp-body">
        <div class="pe-insp-header">
          <span class="pe-insp-header-title">
            <PeIcon
              name="system"
              :size="14"
            />
            <span>Runtime and diagnostics</span>
          </span>
        </div>
        <div
          class="pe-kv-grid"
          style="margin-bottom: 14px"
        >
          <span class="pe-kv-k">Listen addr</span>
          <span class="pe-kv-v pe-mono">{{ health?.listenAddr || "localhost:8791" }}</span>
          <span class="pe-kv-k">Version</span>
          <span class="pe-kv-v pe-tabular">{{ health?.version || "—" }}</span>
          <span class="pe-kv-k">Uptime</span>
          <span class="pe-kv-v pe-tabular">{{ formatUptime(health?.uptimeSeconds) }}</span>
          <span class="pe-kv-k">Diagnostics</span>
          <span class="pe-kv-v">{{ diagnostics?.redacted ? "Redacted" : "—" }}</span>
        </div>

        <div
          v-if="diagnostics"
          class="pe-form-stack"
        >
          <div class="pe-label-row">
            <span
              class="pe-label"
              style="margin: 0"
            >Redacted JSON bundle</span>
            <button
              type="button"
              :class="['pe-btn-ghost pe-btn-copy', { 'pe-btn-copy--done': copiedKey === 'sys-diag' }]"
              @click="copy('sys-diag', JSON.stringify(diagnostics, null, 2))"
            >
              <PeIcon
                :name="copiedKey === 'sys-diag' ? 'check' : 'copy'"
                :size="11"
              />
              <span>{{ copiedKey === "sys-diag" ? "Copied" : "Copy" }}</span>
            </button>
          </div>
          <pre class="pe-mono-box sys-diag-box">{{ JSON.stringify(diagnostics, null, 2) }}</pre>
        </div>
      </div>
    </Teleport>
  </div>
</template>

<style scoped>
.sys-root {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
}

.sys-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 20px;
  display: flex;
  flex-direction: column;
  gap: 24px;
}

.sys-section {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.sys-section-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
}

.sys-section-title {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  font-size: 13.5px;
  font-weight: 600;
  color: var(--text-1);
}

.sys-section-icon {
  color: var(--text-3);
}

.sys-section-count {
  font-size: 12px;
  color: var(--text-3);
}

.sys-status-right {
  justify-content: flex-end;
}

.sys-table {
  border-top: 1px solid var(--hairline);
}

.sys-muted {
  color: var(--text-2);
}

.sys-empty {
  padding: 14px 12px;
  color: var(--text-3);
}

.sys-log {
  margin: 0;
  max-height: 180px;
  overflow-y: auto;
  white-space: pre-wrap;
}

.sys-diag-box {
  margin: 0;
  max-height: 280px;
  overflow-y: auto;
  white-space: pre-wrap;
}
</style>
