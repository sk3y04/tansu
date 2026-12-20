<script setup lang="ts">
// SystemView (M5): the operator surface — run the doctor checks, pre-warm the
// external tools (streamed output), and check for a newer release. Install is a
// POST that streams SSE, so it is consumed with fetch() rather than the typed
// client (which cannot stream a response body).
import { ref } from "vue";
import { api, eventStream } from "../api/client";
import PvBadge from "../components/PvBadge.vue";
import PvButton from "../components/PvButton.vue";
import PvPanel from "../components/PvPanel.vue";

interface DoctorCheck {
  name: string;
  status: "ok" | "warning" | "fail" | "skipped";
  detail?: string;
}
interface DoctorReport {
  checks: DoctorCheck[];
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

const doctorRunning = ref(false);
const doctorError = ref("");
const checks = ref<DoctorCheck[]>([]);

const updateRunning = ref(false);
const updateError = ref("");
const update = ref<UpdateCheck | null>(null);

const installing = ref(false);
const installError = ref("");
const installLog = ref<string[]>([]);

async function runDoctor() {
  doctorRunning.value = true;
  doctorError.value = "";
  const { response, error } = await api.POST("/v1/doctor");
  doctorRunning.value = false;
  if (error || !response.ok) {
    doctorError.value = `Doctor failed (${response.status}).`;
    return;
  }
  const report = (await response.json()) as DoctorReport;
  checks.value = report.checks ?? [];
}

async function runUpdateCheck() {
  updateRunning.value = true;
  updateError.value = "";
  const { response, error } = await api.POST("/v1/update-check");
  updateRunning.value = false;
  if (error || !response.ok) {
    updateError.value = `Update check failed (${response.status}).`;
    return;
  }
  update.value = (await response.json()) as UpdateCheck;
}

async function runInstall() {
  installing.value = true;
  installError.value = "";
  installLog.value = [];
  const { url, headers } = eventStream("/v1/install");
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
  let done = false;
  try {
    while (!done) {
      const chunk = await reader.read();
      done = chunk.done;
      if (chunk.value) {
        buf += decoder.decode(chunk.value, { stream: true });
        let sep: number;
        while ((sep = buf.indexOf("\n\n")) >= 0) {
          const frame = buf.slice(0, sep);
          buf = buf.slice(sep + 2);
          const dataLine = frame.split("\n").find((l) => l.startsWith("data:"));
          if (!dataLine) continue;
          try {
            const ev = JSON.parse(dataLine.slice(5).trim()) as InstallEvent;
            handleInstallEvent(ev);
          } catch {
            /* partial/malformed frame: skip */
          }
        }
      }
    }
  } finally {
    installing.value = false;
  }
}

function handleInstallEvent(ev: InstallEvent) {
  if (ev.kind === "output") {
    installLog.value.push(ev.tool ? `[${ev.tool}] ${ev.line ?? ""}` : (ev.line ?? ""));
  } else if (ev.kind === "done") {
    installLog.value.push(ev.ok === false ? "— failed" : "— done");
  } else if (ev.kind === "error") {
    installLog.value.push(`error: ${ev.line ?? "unknown"}`);
  }
}

function doctorTone(status: DoctorCheck["status"]): "neutral" | "accent" | "success" | "warning" | "danger" {
  switch (status) {
    case "ok":
      return "success";
    case "warning":
      return "warning";
    case "fail":
      return "danger";
    default:
      return "neutral";
  }
}

function updateTone(state: UpdateCheck["state"]): "neutral" | "accent" | "success" | "warning" | "danger" {
  switch (state) {
    case "up_to_date":
      return "success";
    case "update_available":
      return "accent";
    default:
      return "warning";
  }
}
</script>

<template>
  <div class="system">
    <h2 class="system__title">
      System
    </h2>

    <PvPanel title="Doctor">
      <template #actions>
        <PvButton
          size="sm"
          :loading="doctorRunning"
          @click="runDoctor"
        >
          Run checks
        </PvButton>
      </template>
      <p
        v-if="doctorError"
        class="system__err"
        role="alert"
      >
        {{ doctorError }}
      </p>
      <ul
        v-else-if="checks.length"
        class="system__checks"
      >
        <li
          v-for="c in checks"
          :key="c.name"
          class="system__check"
        >
          <span class="system__check-name">{{ c.name }}</span>
          <PvBadge :tone="doctorTone(c.status)">
            {{ c.status }}
          </PvBadge>
          <span
            v-if="c.detail"
            class="system__check-detail"
          >{{ c.detail }}</span>
        </li>
      </ul>
      <p
        v-else
        class="system__hint"
      >
        Run the checks to verify tools, encoders, and configuration.
      </p>
    </PvPanel>

    <PvPanel title="Update check">
      <template #actions>
        <PvButton
          size="sm"
          :loading="updateRunning"
          @click="runUpdateCheck"
        >
          Check
        </PvButton>
      </template>
      <p
        v-if="updateError"
        class="system__err"
        role="alert"
      >
        {{ updateError }}
      </p>
      <div
        v-else-if="update"
        class="system__update"
      >
        <PvBadge :tone="updateTone(update.state)">
          {{ update.state }}
        </PvBadge>
        <span class="pv-numeric system__update-versions">
          current {{ update.current }}<template v-if="update.latest"> → latest {{ update.latest }}</template>
        </span>
        <span
          v-if="update.detail"
          class="system__check-detail"
        >{{ update.detail }}</span>
      </div>
      <p
        v-else
        class="system__hint"
      >
        Check whether a newer release is available.
      </p>
    </PvPanel>

    <PvPanel title="Install tools">
      <template #actions>
        <PvButton
          size="sm"
          :loading="installing"
          @click="runInstall"
        >
          Pre-warm yt-dlp / ffmpeg
        </PvButton>
      </template>
      <p
        v-if="installError"
        class="system__err"
        role="alert"
      >
        {{ installError }}
      </p>
      <pre
        v-if="installLog.length"
        class="system__install-log pv-mono"
      >{{ installLog.join("\n") }}</pre>
      <p
        v-else-if="!installing"
        class="system__hint"
      >
        Pre-warm the external tools so the first grab does not pay the download cost.
      </p>
    </PvPanel>
  </div>
</template>

<style scoped>
.system {
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-4);
  max-width: 64rem;
}
.system__title {
  margin: 0;
  font-family: var(--pv-font-display);
  font-size: 1.5rem;
}
.system__checks {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-2);
}
.system__check {
  display: flex;
  align-items: center;
  gap: var(--pv-space-2);
  flex-wrap: wrap;
  font-size: 0.875rem;
}
.system__check-name {
  font-weight: 600;
  min-width: 8rem;
}
.system__check-detail {
  color: var(--pv-text-muted);
  font-size: 0.8125rem;
}
.system__update {
  display: flex;
  align-items: center;
  gap: var(--pv-space-2);
  flex-wrap: wrap;
  font-size: 0.875rem;
}
.system__update-versions {
  color: var(--pv-text-muted);
}
.system__install-log {
  margin: 0;
  padding: var(--pv-space-3);
  background: var(--pv-surface-1);
  border: 1px solid var(--pv-border-subtle);
  border-radius: var(--pv-radius-sm);
  font-size: 0.75rem;
  max-height: 18rem;
  overflow-y: auto;
  white-space: pre-wrap;
  word-break: break-word;
}
.system__hint {
  margin: 0;
  font-size: 0.875rem;
  color: var(--pv-text-faint);
}
.system__err {
  margin: 0;
  font-size: 0.875rem;
  color: var(--pv-danger);
}
</style>