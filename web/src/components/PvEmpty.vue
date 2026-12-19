<script setup lang="ts">
// PvEmpty — the empty-state primitive. Never a dead end: every empty state
// offers the next action (DESIGN.md: empty states are designed, not omitted).
defineProps<{
  title?: string;
  hint?: string;
}>();
</script>

<template>
  <div class="pv-empty">
    <div
      class="pv-empty__mark"
      aria-hidden="true"
    >
      ▚
    </div>
    <p
      v-if="title"
      class="pv-empty__title"
    >
      {{ title }}
    </p>
    <p
      v-if="hint"
      class="pv-empty__hint"
    >
      {{ hint }}
    </p>
    <div
      v-if="$slots.actions"
      class="pv-empty__actions"
    >
      <slot name="actions" />
    </div>
  </div>
</template>

<style scoped>
.pv-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: var(--pv-space-3);
  padding: var(--pv-space-6) var(--pv-space-4);
  text-align: center;
}
.pv-empty__mark {
  font-size: 1.75rem;
  color: var(--pv-text-faint);
  letter-spacing: 0.2em;
}
.pv-empty__title {
  margin: 0;
  font-family: var(--pv-font-display);
  font-size: 1.0625rem;
  color: var(--pv-text);
}
.pv-empty__hint {
  margin: 0;
  max-width: 32rem;
  font-size: 0.875rem;
  color: var(--pv-text-muted);
}
.pv-empty__actions {
  display: flex;
  gap: var(--pv-space-3);
  margin-top: var(--pv-space-2);
}
</style>