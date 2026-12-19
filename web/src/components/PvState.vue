<script setup lang="ts">
// PvState — the loading/error/partial state primitive. Views compose it with
// PvEmpty: every view must render all states (DESIGN.md definition-of-done).
defineProps<{
  state?: "loading" | "error" | "ready";
  message?: string;
}>();
const emit = defineEmits<{ retry: [] }>();
</script>

<template>
  <div
    v-if="$props.state === 'loading'"
    class="pv-state pv-state--loading"
    role="status"
  >
    <span
      class="pv-state__spinner"
      aria-hidden="true"
    />
    <span>Loading…</span>
  </div>
  <div
    v-else-if="$props.state === 'error'"
    class="pv-state pv-state--error"
    role="alert"
  >
    <span class="pv-state__msg">{{ message || "Something went wrong." }}</span>
    <button
      class="pv-state__retry"
      @click="emit('retry')"
    >
      Retry
    </button>
  </div>
  <slot v-else />
</template>

<style scoped>
.pv-state {
  display: flex;
  align-items: center;
  gap: var(--pv-space-3);
  padding: var(--pv-space-5);
  color: var(--pv-text-muted);
  font-size: 0.9375rem;
}
.pv-state__spinner {
  width: 1rem;
  height: 1rem;
  border: 2px solid var(--pv-border-strong);
  border-top-color: var(--pv-accent);
  border-radius: 50%;
  animation: pv-state-spin 700ms linear infinite;
}
.pv-state--error {
  color: var(--pv-danger);
}
.pv-state__retry {
  background: transparent;
  border: 1px solid var(--pv-border-strong);
  border-radius: var(--pv-radius-sm);
  color: var(--pv-text);
  padding: var(--pv-space-1) var(--pv-space-3);
  cursor: pointer;
  font-size: 0.875rem;
}
.pv-state__retry:hover {
  background: var(--pv-surface-2);
}
.pv-state__retry:focus-visible {
  outline: 2px solid var(--pv-accent);
  outline-offset: 2px;
}
@keyframes pv-state-spin {
  to {
    transform: rotate(360deg);
  }
}
@media (prefers-reduced-motion: reduce) {
  .pv-state__spinner {
    animation-duration: 1.4s;
  }
}
</style>