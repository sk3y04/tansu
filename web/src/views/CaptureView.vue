<script setup lang="ts">
// CaptureView (M2): the capture bench. URL field with platform detection,
// resolve preview contact sheet, progressive bulk options, job submission.
import { computed, ref } from "vue";
import { api } from "../api/client";
import PvBadge from "../components/PvBadge.vue";
import PvButton from "../components/PvButton.vue";
import PvEmpty from "../components/PvEmpty.vue";
import PvPanel from "../components/PvPanel.vue";
import PvState from "../components/PvState.vue";

const url = ref("");
const session = ref("");
const quality = ref("");
const audioOnly = ref(false);
const maxItems = ref<number | "">("");
const showOptions = ref(false);

const resolving = ref(false);
const resolveError = ref("");
const resolved = ref<Record<string, unknown> | null>(null);
const submitting = ref(false);
const submitError = ref("");
const submittedJob = ref("");

// Platform detection is a hint, never a gate: the engine decides the real
// extractor during resolve.
const PLATFORMS: [RegExp, string][] = [
  [/instagram\.com/i, "Instagram"],
  [/(twitter\.com|x\.com)/i, "X"],
  [/reddit\.com/i, "Reddit"],
  [/tiktok\.com/i, "TikTok"],
  [/youtube\.com|youtu\.be/i, "YouTube"],
];
const platform = computed(() => {
  for (const [re, name] of PLATFORMS) if (re.test(url.value)) return name;
  return "";
});

async function doResolve() {
  if (!url.value.trim()) return;
  resolving.value = true;
  resolveError.value = "";
  resolved.value = null;
  const { response, error } = await api.POST("/v1/resolve", {
    body: { url: url.value.trim(), limit: maxItems.value === "" ? undefined : Number(maxItems.value) },
  });
  resolving.value = false;
  if (response.ok) {
    resolved.value = (await response.json()) as Record<string, unknown>;
  } else {
    resolveError.value = errorMessage(response.status, error);
  }
}

async function doSubmit() {
  if (!url.value.trim()) return;
  submitting.value = true;
  submitError.value = "";
  submittedJob.value = "";
  const body: Record<string, unknown> = { urls: [url.value.trim()] };
  if (session.value.trim()) body.session = session.value.trim();
  if (quality.value) body.quality = quality.value;
  if (audioOnly.value) body.audioOnly = true;
  if (maxItems.value !== "") body.maxItems = Number(maxItems.value);
  const { response, error } = await api.POST("/v1/jobs", { body: body as never });
  submitting.value = false;
  if (response.ok) {
    const ref = (await response.json()) as { jobId?: string };
    submittedJob.value = ref.jobId ?? "";
  } else {
    submitError.value = errorMessage(response.status, error);
  }
}

function errorMessage(status: number, error: unknown): string {
  const e = error as { error?: { code?: string; message?: string } } | undefined;
  if (e?.error?.message) return `${e.error.code ?? "error"}: ${e.error.message}`;
  return `request failed (${status})`;
}

const items = computed(() => (resolved.value?.items as Record<string, unknown>[]) ?? []);
</script>

<template>
  <div class="capture">
    <h2 class="capture__title">
      Capture
    </h2>
    <PvPanel title="Grab a URL">
      <div class="capture__field">
        <input
          v-model="url"
          class="capture__input"
          type="text"
          inputmode="url"
          placeholder="https://..."
          aria-label="URL to capture"
          @keydown.enter="doResolve"
        >
        <PvBadge
          v-if="platform"
          tone="accent"
        >
          {{ platform }}
        </PvBadge>
      </div>
      <div class="capture__actions">
        <PvButton
          variant="primary"
          :loading="resolving"
          :disabled="!url.trim()"
          @click="doResolve"
        >
          Resolve
        </PvButton>
        <PvButton
          :loading="submitting"
          :disabled="!url.trim()"
          @click="doSubmit"
        >
          Download
        </PvButton>
        <PvButton
          variant="ghost"
          @click="showOptions = !showOptions"
        >
          {{ showOptions ? "Hide options" : "Options" }}
        </PvButton>
      </div>

      <div
        v-if="showOptions"
        class="capture__options"
      >
        <label class="capture__opt">
          Session
          <input
            v-model="session"
            type="text"
            placeholder="auto"
          >
        </label>
        <label class="capture__opt">
          Quality
          <select v-model="quality">
            <option value="">default</option>
            <option value="best">best</option>
            <option value="1080">1080</option>
            <option value="720">720</option>
            <option value="480">480</option>
          </select>
        </label>
        <label class="capture__opt">
          Max items
          <input
            v-model.number="maxItems"
            type="number"
            min="1"
            placeholder="default"
          >
        </label>
        <label class="capture__opt capture__opt--check">
          <input
            v-model="audioOnly"
            type="checkbox"
          > Audio only
        </label>
      </div>

      <PvState
        v-if="resolveError"
        state="error"
        :message="resolveError"
        @retry="doResolve"
      />
      <PvState
        v-else-if="resolving"
        state="loading"
      />
      <template v-else-if="resolved">
        <div class="capture__preview-head">
          <strong>{{ String(resolved.title ?? resolved.url ?? "resolved") }}</strong>
          <PvBadge tone="neutral">
            {{ String(resolved.kind ?? "") }}
          </PvBadge>
          <span class="pv-mono">{{ String(resolved.itemCount ?? 0) }} item(s)</span>
        </div>
        <PvEmpty
          v-if="items.length === 0"
          title="No preview items"
          hint="The source resolved but exposed no items."
        />
        <ul
          v-else
          class="capture__items"
        >
          <li
            v-for="(it, i) in items"
            :key="i"
            class="capture__item"
          >
            <span class="capture__item-title">{{ String(it.title ?? it.url ?? "item") }}</span>
            <span
              v-if="it.author"
              class="capture__item-author"
            >{{ String(it.author) }}</span>
          </li>
        </ul>
      </template>
      <PvEmpty
        v-else
        title="Nothing resolved yet"
        hint="Paste a URL and resolve to preview what will be captured."
      />

      <PvState
        v-if="submitError"
        state="error"
        :message="submitError"
      />
      <p
        v-else-if="submittedJob"
        class="capture__submitted pv-mono"
      >
        job {{ submittedJob }} started — watch it in Jobs.
      </p>
    </PvPanel>
  </div>
</template>

<style scoped>
.capture {
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-4);
  max-width: 52rem;
}
.capture__title {
  margin: 0;
  font-family: var(--pv-font-display);
  font-size: 1.5rem;
}
.capture__field {
  display: flex;
  align-items: center;
  gap: var(--pv-space-3);
  margin-bottom: var(--pv-space-3);
}
.capture__input {
  flex: 1;
  background: var(--pv-surface-1);
  border: 1px solid var(--pv-border-strong);
  border-radius: var(--pv-radius-sm);
  color: var(--pv-text);
  font-family: var(--pv-font-mono);
  font-size: 0.9375rem;
  padding: var(--pv-space-2) var(--pv-space-3);
}
.capture__input:focus-visible {
  outline: 2px solid var(--pv-accent);
  outline-offset: 2px;
}
.capture__actions {
  display: flex;
  gap: var(--pv-space-3);
  flex-wrap: wrap;
}
.capture__options {
  display: flex;
  gap: var(--pv-space-4);
  flex-wrap: wrap;
  margin-top: var(--pv-space-4);
  padding-top: var(--pv-space-4);
  border-top: 1px solid var(--pv-border-subtle);
}
.capture__opt {
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-1);
  font-size: 0.8125rem;
  color: var(--pv-text-muted);
}
.capture__opt--check {
  flex-direction: row;
  align-items: center;
}
.capture__opt input,
.capture__opt select {
  background: var(--pv-surface-1);
  border: 1px solid var(--pv-border-strong);
  border-radius: var(--pv-radius-sm);
  color: var(--pv-text);
  padding: var(--pv-space-1) var(--pv-space-2);
}
.capture__preview-head {
  display: flex;
  align-items: center;
  gap: var(--pv-space-3);
  margin-top: var(--pv-space-4);
}
.capture__items {
  list-style: none;
  margin: var(--pv-space-3) 0 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-2);
}
.capture__item {
  display: flex;
  justify-content: space-between;
  gap: var(--pv-space-3);
  padding: var(--pv-space-2) var(--pv-space-3);
  background: var(--pv-surface-1);
  border: 1px solid var(--pv-border-subtle);
  border-radius: var(--pv-radius-sm);
  font-size: 0.875rem;
}
.capture__item-title {
  color: var(--pv-text);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.capture__item-author {
  color: var(--pv-text-faint);
  flex-shrink: 0;
}
.capture__submitted {
  margin-top: var(--pv-space-3);
  font-size: 0.8125rem;
  color: var(--pv-success);
}
</style>