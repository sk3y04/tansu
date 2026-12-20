<script setup lang="ts">
// EncodeView (M5): discover hardware AV1 encoders, pick a source directory or
// file, preview the exact ffmpeg commands with a dry run, then start a job and
// watch per-file progress. The encode package only targets hardware AV1
// (qsv/amf/nvenc); x264 is reported for reference but is never "available".
import { onMounted, onUnmounted, ref } from "vue";
import { api } from "../api/client";
import PvBadge from "../components/PvBadge.vue";
import PvButton from "../components/PvButton.vue";
import PvEmpty from "../components/PvEmpty.vue";
import PvPanel from "../components/PvPanel.vue";
import PvProgress from "../components/PvProgress.vue";
import PvState from "../components/PvState.vue";

interface Backend {
  name: string;
  available: boolean;
  devices?: string[];
  reason?: string;
}
interface FileEntry {
  id: string;
  name: string;
  isDir: boolean;
  bytes?: number;
}
interface FileListing {
  root: string;
  entries: FileEntry[];
}
interface EncodeJob {
  jobId: string;
  status: "queued" | "running" | "completed" | "failed" | "cancelled";
  source?: string;
  encoder?: string;
  progress?: number;
  filesDone?: number;
  filesTotal?: number;
  error?: string;
}
interface EncodeJobRef {
  jobId: string;
  dryRun?: boolean;
  commands?: string[];
}

const backends = ref<Backend[]>([]);
const backendsLoading = ref(true);
const entries = ref<FileEntry[]>([]);
const filesLoading = ref(true);
const sourceId = ref("");
const encoder = ref("auto");
const quality = ref("");
const suffix = ref("");
const removeOriginal = ref(false);
const dryRun = ref(true);
const commands = ref<string[]>([]);
const previewFor = ref("");
const message = ref("");
const starting = ref(false);

const jobs = ref<EncodeJob[]>([]);
const jobsLoading = ref(true);
const jobsError = ref("");
let poll: ReturnType<typeof setInterval> | null = null;

async function loadBackends() {
  backendsLoading.value = true;
  const { response } = await api.GET("/v1/encode/backends");
  backendsLoading.value = false;
  if (response.ok) {
    const body = (await response.json()) as { backends?: Backend[] };
    backends.value = body.backends ?? [];
    // Default the encoder to the first available hardware backend.
    const first = backends.value.find((b) => b.available && b.name !== "x264");
    if (first) encoder.value = first.name;
  }
}

async function loadFiles() {
  filesLoading.value = true;
  const { response } = await api.GET("/v1/files");
  filesLoading.value = false;
  if (response.ok) {
    const body = (await response.json()) as FileListing;
    entries.value = body.entries ?? [];
  }
}

async function loadJobs() {
  const { response, error } = await api.GET("/v1/encode/jobs");
  if (error || !response.ok) {
    jobsError.value = `Could not load encode jobs (${response.status}).`;
    jobsLoading.value = false;
    return;
  }
  jobsError.value = "";
  const body = (await response.json()) as { jobs?: EncodeJob[] };
  jobs.value = body.jobs ?? [];
  jobsLoading.value = false;
}

onMounted(() => {
  void loadBackends();
  void loadFiles();
  void loadJobs();
  poll = setInterval(() => void loadJobs(), 3000);
});
onUnmounted(() => {
  if (poll) clearInterval(poll);
});

function availableEncoders(): Backend[] {
  return backends.value.filter((b) => b.available);
}

async function submit() {
  message.value = "";
  if (!sourceId.value) {
    message.value = "Pick a source directory or file first.";
    return;
  }
  starting.value = true;
  const body = {
    source: sourceId.value,
    encoder: (encoder.value || "auto") as "auto" | "qsv" | "amf" | "nvenc" | "x264",
    removeOriginal: removeOriginal.value,
    dryRun: dryRun.value,
    ...(quality.value !== "" ? { quality: Number(quality.value) } : {}),
    ...(suffix.value.trim() ? { suffix: suffix.value.trim() } : {}),
  };
  const { response, error } = await api.POST("/v1/encode/jobs", { body });
  starting.value = false;
  if (error || !response.ok) {
    const e = (error as { error?: { message?: string } } | undefined)?.error;
    message.value = e?.message ?? `Encode failed (${response.status}).`;
    return;
  }
  const ref = (await response.json()) as EncodeJobRef;
  if (ref.dryRun) {
    commands.value = ref.commands ?? [];
    previewFor.value = sourceId.value;
    message.value = "Dry run — commands below were not executed.";
  } else {
    commands.value = [];
    previewFor.value = "";
    message.value = `Job ${ref.jobId} started.`;
    await loadJobs();
  }
}

function statusTone(status: EncodeJob["status"]): "neutral" | "accent" | "success" | "warning" | "danger" {
  switch (status) {
    case "completed":
      return "success";
    case "failed":
      return "danger";
    case "running":
      return "accent";
    case "cancelled":
      return "warning";
    default:
      return "neutral";
  }
}

function formatBytes(n?: number): string {
  if (n === undefined) return "";
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KiB`;
  return `${(n / (1024 * 1024)).toFixed(1)} MiB`;
}
</script>

<template>
  <div class="encode">
    <h2 class="encode__title">
      Encode
    </h2>

    <PvPanel title="Encoders">
      <PvState
        v-if="backendsLoading"
        state="loading"
      />
      <ul
        v-else
        class="encode__backends"
      >
        <li
          v-for="b in backends"
          :key="b.name"
          class="encode__backend"
        >
          <span class="pv-mono encode__backend-name">{{ b.name }}</span>
          <PvBadge :tone="b.available ? 'success' : 'neutral'">
            {{ b.available ? "available" : "unavailable" }}
          </PvBadge>
          <span
            v-if="!b.available && b.reason"
            class="encode__backend-reason"
          >{{ b.reason }}</span>
          <span
            v-if="b.available && b.devices && b.devices.length"
            class="encode__backend-devices pv-numeric"
          >{{ b.devices.join(", ") }}</span>
        </li>
      </ul>
    </PvPanel>

    <PvPanel title="New job">
      <div class="encode__form">
        <label
          class="encode__label"
          for="encode-source"
        >Source</label>
        <select
          id="encode-source"
          v-model="sourceId"
          class="encode__input"
        >
          <option value="">
            — pick a directory or file —
          </option>
          <option
            v-for="e in entries"
            :key="e.id"
            :value="e.id"
          >
            {{ e.isDir ? "📁" : "🎞" }} {{ e.name }}{{ e.bytes ? ` (${formatBytes(e.bytes)})` : "" }}
          </option>
        </select>

        <label
          class="encode__label"
          for="encode-encoder"
        >Encoder</label>
        <select
          id="encode-encoder"
          v-model="encoder"
          class="encode__input"
        >
          <option value="auto">
            auto
          </option>
          <option
            v-for="b in availableEncoders()"
            :key="b.name"
            :value="b.name"
          >
            {{ b.name }}
          </option>
        </select>

        <div class="encode__row">
          <div class="encode__field">
            <label
              class="encode__label"
              for="encode-quality"
            >Quality (CRF)</label>
            <input
              id="encode-quality"
              v-model="quality"
              class="encode__input"
              type="number"
              min="0"
              max="63"
              placeholder="default"
            >
          </div>
          <div class="encode__field">
            <label
              class="encode__label"
              for="encode-suffix"
            >Suffix</label>
            <input
              id="encode-suffix"
              v-model="suffix"
              class="encode__input"
              type="text"
              placeholder="e.g. -av1"
            >
          </div>
        </div>

        <label class="encode__check">
          <input
            v-model="removeOriginal"
            type="checkbox"
          >
          Remove original after encode
        </label>
        <label class="encode__check">
          <input
            v-model="dryRun"
            type="checkbox"
          >
          Dry run (preview commands, do not execute)
        </label>

        <div>
          <PvButton
            variant="primary"
            :loading="starting"
            :disabled="!sourceId"
            @click="submit"
          >
            {{ dryRun ? "Preview commands" : "Start encode" }}
          </PvButton>
        </div>

        <p
          v-if="message"
          class="encode__message"
          role="status"
        >
          {{ message }}
        </p>

        <div
          v-if="commands.length"
          class="encode__commands"
        >
          <p class="encode__commands-head">
            ffmpeg commands (dry run)
          </p>
          <pre
            v-for="(c, i) in commands"
            :key="i"
            class="encode__command pv-mono"
          >{{ c }}</pre>
        </div>
      </div>
    </PvPanel>

    <PvPanel title="Jobs">
      <PvState
        v-if="jobsError"
        state="error"
        :message="jobsError"
        @retry="loadJobs"
      />
      <PvState
        v-else-if="jobsLoading"
        state="loading"
      />
      <PvEmpty
        v-else-if="jobs.length === 0"
        title="No encode jobs"
        hint="Preview or start a job to see progress here."
      />
      <ul
        v-else
        class="encode__jobs"
      >
        <li
          v-for="j in jobs"
          :key="j.jobId"
          class="encode__job"
        >
          <div class="encode__job-head">
            <span class="pv-mono encode__job-id">{{ j.jobId }}</span>
            <PvBadge :tone="statusTone(j.status)">
              {{ j.status }}
            </PvBadge>
            <span
              v-if="j.encoder"
              class="encode__job-encoder pv-mono"
            >{{ j.encoder }}</span>
          </div>
          <PvProgress
            v-if="j.status === 'running' || j.status === 'queued'"
            :value="j.progress ?? 0"
            :max="100"
            :label="j.filesTotal ? `${j.filesDone ?? 0}/${j.filesTotal} files` : ''"
          />
          <p
            v-if="j.error"
            class="encode__job-error"
          >
            {{ j.error }}
          </p>
        </li>
      </ul>
    </PvPanel>
  </div>
</template>

<style scoped>
.encode {
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-4);
  max-width: 64rem;
}
.encode__title {
  margin: 0;
  font-family: var(--pv-font-display);
  font-size: 1.5rem;
}
.encode__backends {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-2);
}
.encode__backend {
  display: flex;
  align-items: center;
  gap: var(--pv-space-2);
  flex-wrap: wrap;
  font-size: 0.875rem;
}
.encode__backend-name {
  font-weight: 600;
}
.encode__backend-reason {
  color: var(--pv-text-faint);
  font-size: 0.8125rem;
}
.encode__backend-devices {
  color: var(--pv-text-muted);
  font-size: 0.75rem;
}
.encode__form {
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-3);
}
.encode__label {
  font-size: 0.8125rem;
  color: var(--pv-text-muted);
}
.encode__input {
  background: var(--pv-surface-1);
  border: 1px solid var(--pv-border-strong);
  border-radius: var(--pv-radius-sm);
  color: var(--pv-text);
  font-size: 0.875rem;
  padding: var(--pv-space-2) var(--pv-space-3);
  max-width: 28rem;
}
.encode__input:focus-visible {
  outline: 2px solid var(--pv-accent);
  outline-offset: 2px;
}
.encode__row {
  display: flex;
  gap: var(--pv-space-3);
  flex-wrap: wrap;
}
.encode__field {
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-1);
}
.encode__check {
  display: flex;
  align-items: center;
  gap: var(--pv-space-2);
  font-size: 0.875rem;
}
.encode__message {
  margin: 0;
  font-size: 0.875rem;
  color: var(--pv-warning);
}
.encode__commands {
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-2);
}
.encode__commands-head {
  margin: 0;
  font-size: 0.8125rem;
  color: var(--pv-text-muted);
}
.encode__command {
  margin: 0;
  padding: var(--pv-space-2) var(--pv-space-3);
  background: var(--pv-surface-1);
  border: 1px solid var(--pv-border-subtle);
  border-radius: var(--pv-radius-sm);
  font-size: 0.75rem;
  overflow-x: auto;
  white-space: pre-wrap;
  word-break: break-all;
}
.encode__jobs {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-3);
}
.encode__job {
  border: 1px solid var(--pv-border-subtle);
  border-radius: var(--pv-radius-md);
  padding: var(--pv-space-3);
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-2);
}
.encode__job-head {
  display: flex;
  align-items: center;
  gap: var(--pv-space-2);
  flex-wrap: wrap;
}
.encode__job-id {
  font-size: 0.8125rem;
}
.encode__job-encoder {
  color: var(--pv-text-muted);
  font-size: 0.75rem;
}
.encode__job-error {
  margin: 0;
  font-size: 0.8125rem;
  color: var(--pv-danger);
}
</style>