<script setup lang="ts">
import PeIcon from "./PeIcon.vue";

defineProps<{
  state?: "loading" | "error" | "ready";
  message?: string;
}>();

const emit = defineEmits<{ retry: [] }>();
</script>

<template>
  <div
    v-if="state === 'loading'"
    class="pe-state"
    role="status"
  >
    <span class="pe-status-sq pe-state-sq" />
    <span>{{ message || "Loading..." }}</span>
  </div>
  <div
    v-else-if="state === 'error'"
    class="pe-state pe-state--error"
    role="alert"
  >
    <PeIcon
      name="alert"
      :size="14"
    />
    <span class="pe-state-msg">{{ message || "Request failed." }}</span>
    <button
      type="button"
      class="pe-btn-secondary pe-btn-sm"
      @click="emit('retry')"
    >
      <PeIcon
        name="retry"
        :size="13"
      />
      <span>Retry</span>
    </button>
  </div>
  <slot v-else />
</template>

<style scoped>
.pe-state {
  padding: 24px 24px;
  display: flex;
  align-items: center;
  gap: 12px;
  color: var(--text-2);
  font-size: 14px;
}

.pe-state-sq {
  background: var(--accent);
}

.pe-state--error {
  color: var(--err);
}

.pe-state-msg {
  word-break: break-word;
}
</style>
