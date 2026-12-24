<script setup lang="ts">
import { ref, watch } from "vue";
import { api } from "../api/client";
import { apiErrorMessage } from "../composables/useFormat";
import PeDialog from "./PeDialog.vue";
import PeIcon from "./PeIcon.vue";

const props = defineProps<{
  open: boolean;
  siteHint?: string;
  cookieHint?: string;
}>();

const emit = defineEmits<{
  "update:open": [boolean];
  imported: [];
}>();

const tab = ref<"file" | "paste">("file");
const fileInput = ref<HTMLInputElement | null>(null);
const selectedFile = ref<File | null>(null);
const jarName = ref("");
const siteScope = ref("");
const pasteText = ref("");
const dragOver = ref(false);
const saving = ref(false);
const errorText = ref("");

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      tab.value = "file";
      selectedFile.value = null;
      pasteText.value = "";
      errorText.value = "";
      siteScope.value = props.siteHint ?? "";
      jarName.value = props.siteHint ? `${props.siteHint}.txt` : "";
    }
  },
);

function onFileChange(e: Event): void {
  const input = e.target as HTMLInputElement;
  const f = input.files?.[0] ?? null;
  selectedFile.value = f;
  if (f && !jarName.value.trim()) jarName.value = f.name;
}

function onDrop(e: DragEvent): void {
  dragOver.value = false;
  const f = e.dataTransfer?.files?.[0] ?? null;
  if (!f) return;
  selectedFile.value = f;
  if (!jarName.value.trim()) jarName.value = f.name;
}

async function submit(): Promise<void> {
  if (saving.value) return;
  errorText.value = "";
  saving.value = true;

  if (tab.value === "file") {
    const file = selectedFile.value;
    if (!file) {
      saving.value = false;
      return;
    }
    const form = new FormData();
    form.append("file", file, file.name);
    if (jarName.value.trim()) form.append("name", jarName.value.trim());
    if (siteScope.value.trim()) form.append("site", siteScope.value.trim());

    type ImportBody = { file?: string; content?: string; name?: string; site?: string };
    const { error, response } = await api.POST("/api/v1/cookies/import", {
      body: form as unknown as ImportBody,
    });
    saving.value = false;
    if (!response.ok) {
      errorText.value = apiErrorMessage(response.status, error, `Import failed (${response.status})`);
      return;
    }
  } else {
    if (!pasteText.value.trim()) {
      saving.value = false;
      return;
    }
    const body: { content: string; name?: string; site?: string } = { content: pasteText.value };
    if (jarName.value.trim()) body.name = jarName.value.trim();
    if (siteScope.value.trim()) body.site = siteScope.value.trim();
    const { error, response } = await api.POST("/api/v1/cookies/import", { body });
    saving.value = false;
    if (!response.ok) {
      errorText.value = apiErrorMessage(response.status, error, `Import failed (${response.status})`);
      return;
    }
  }

  emit("imported");
  emit("update:open", false);
}
</script>

<template>
  <PeDialog
    :open="open"
    @update:open="emit('update:open', $event)"
  >
    <template #title>
      Import cookies
    </template>
    <template #description>
      Import a Netscape cookies.txt file or paste an export without leaving Capture.
    </template>

    <p
      v-if="cookieHint"
      class="qck-hint"
    >
      {{ cookieHint }}
    </p>

    <div class="qck-tabs">
      <button
        type="button"
        :class="['pe-tab', { 'pe-tab-active': tab === 'file' }]"
        @click="tab = 'file'"
      >
        <PeIcon
          name="file"
          :size="12"
        />
        <span>Cookie file (.txt)</span>
      </button>
      <button
        type="button"
        :class="['pe-tab', { 'pe-tab-active': tab === 'paste' }]"
        @click="tab = 'paste'"
      >
        <PeIcon
          name="upload"
          :size="12"
        />
        <span>Paste export</span>
      </button>
    </div>

    <div
      v-if="tab === 'file'"
      :class="['qck-drop', { 'qck-drop--active': dragOver }]"
      @dragover.prevent="dragOver = true"
      @dragleave="dragOver = false"
      @drop.prevent="onDrop"
    >
      <input
        ref="fileInput"
        type="file"
        accept=".txt,.cookies,text/plain"
        class="pe-sr-only"
        aria-label="Choose cookie file"
        @change="onFileChange"
      >
      <span class="qck-drop-name pe-mono">
        {{ selectedFile ? selectedFile.name : "Drop cookies.txt here or browse..." }}
      </span>
      <button
        type="button"
        class="pe-btn-secondary pe-btn-sm"
        @click="fileInput?.click()"
      >
        <PeIcon
          name="file"
          :size="12"
        />
        <span>{{ selectedFile ? "Change file" : "Browse" }}</span>
      </button>
    </div>

    <div v-else>
      <label
        class="pe-label"
        for="qck-paste"
      >Netscape cookies.txt content</label>
      <textarea
        id="qck-paste"
        v-model="pasteText"
        class="pe-input pe-mono"
        rows="4"
        placeholder="# Netscape HTTP Cookie File..."
      />
    </div>

    <div class="qck-grid">
      <div>
        <label
          class="pe-label"
          for="qck-jar"
        >Jar filename</label>
        <input
          id="qck-jar"
          v-model="jarName"
          class="pe-input pe-mono"
          type="text"
          placeholder="cookies.txt"
        >
      </div>
      <div>
        <label
          class="pe-label"
          for="qck-site"
        >Site scope (optional)</label>
        <input
          id="qck-site"
          v-model="siteScope"
          class="pe-input pe-mono"
          type="text"
          placeholder="twitter, instagram, reddit"
        >
      </div>
    </div>

    <p
      v-if="errorText"
      class="qck-err"
      role="alert"
    >
      {{ errorText }}
    </p>

    <template #actions>
      <button
        type="button"
        class="pe-btn-secondary pe-btn-sm"
        @click="emit('update:open', false)"
      >
        Cancel
      </button>
      <button
        type="button"
        class="pe-btn-primary pe-btn-sm"
        :disabled="saving || (tab === 'file' ? !selectedFile : !pasteText.trim())"
        @click="submit"
      >
        <PeIcon
          name="upload"
          :size="12"
        />
        <span>{{ saving ? "Importing..." : "Import cookies" }}</span>
      </button>
    </template>
  </PeDialog>
</template>

<style scoped>
.qck-hint {
  margin: 0;
  font-size: 13px;
  color: var(--text-2);
  line-height: 1.5;
}

.qck-tabs {
  height: 36px;
  display: flex;
  gap: 16px;
  border-bottom: 1px solid var(--hairline);
}

.qck-drop {
  padding: 14px;
  border: 1px dashed var(--btn-border);
  border-radius: 4px;
  background: var(--bg-chrome);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.qck-drop--active {
  border-color: var(--accent);
  background: var(--bg-selected);
}

.qck-drop-name {
  font-size: 13px;
  color: var(--text-2);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  min-width: 0;
}

.qck-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
}

.qck-err {
  margin: 0;
  font-size: 13px;
  color: var(--err);
}
</style>
