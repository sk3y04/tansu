<script setup lang="ts">
// PvProgress — determinate progress bar. Values are counts/bytes, never
// spinners for real work (DESIGN.md: "counts and bytes, not spinners").
// Tabular numerals keep the percentage steady while updating.
import { computed } from "vue";

const props = withDefaults(defineProps<{ value?: number; max?: number; label?: string }>(), {
  value: 0,
  max: 100,
  label: "",
});
const pct = computed(() => {
  if (props.max <= 0) return 0;
  return Math.min(100, Math.max(0, (props.value / props.max) * 100));
});
</script>

<template>
  <div class="pv-progress">
    <div
      v-if="label"
      class="pv-progress__label pv-numeric"
    >
      {{ label }}
    </div>
    <div
      class="pv-progress__track"
      role="progressbar"
      :aria-valuenow="Math.round(pct)"
      aria-valuemin="0"
      aria-valuemax="100"
    >
      <div
        class="pv-progress__fill"
        :style="{ width: pct + '%' }"
      />
    </div>
  </div>
</template>

<style scoped>
.pv-progress {
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-1);
  width: 100%;
}
.pv-progress__label {
  font-size: 0.75rem;
  color: var(--pv-text-muted);
}
.pv-progress__track {
  height: 0.375rem;
  border-radius: var(--pv-radius-sm);
  background: var(--pv-surface-3);
  overflow: hidden;
}
.pv-progress__fill {
  height: 100%;
  border-radius: var(--pv-radius-sm);
  background: linear-gradient(90deg, var(--pv-accent), var(--pv-accent-2));
  transition: width 220ms ease;
}
@media (prefers-reduced-motion: reduce) {
  .pv-progress__fill {
    transition: none;
  }
}
</style>