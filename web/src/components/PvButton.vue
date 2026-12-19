<script setup lang="ts">
// PvButton — the single button primitive. Variants map to DESIGN.md:
// primary = solid accent tint, secondary = quiet surface, ghost = text only.
// Never a loud full-width gradient (forbidden pattern).
type Variant = "primary" | "secondary" | "ghost" | "danger";
type Size = "sm" | "md";

const props = withDefaults(
  defineProps<{
    variant?: Variant;
    size?: Size;
    disabled?: boolean;
    loading?: boolean;
    type?: "button" | "submit";
  }>(),
  { variant: "secondary", size: "md", disabled: false, loading: false, type: "button" },
);

const emit = defineEmits<{ click: [MouseEvent] }>();
</script>

<template>
  <button
    :type="props.type"
    :disabled="props.disabled || props.loading"
    :class="['pv-btn', `pv-btn--${props.variant}`, `pv-btn--${props.size}`, { 'pv-btn--loading': props.loading }]"
    @click="emit('click', $event)"
  >
    <span
      v-if="props.loading"
      class="pv-btn__spinner"
      aria-hidden="true"
    />
    <span :class="{ 'pv-btn__label--dim': props.loading }"><slot /></span>
  </button>
</template>

<style scoped>
.pv-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: var(--pv-space-2);
  border: 1px solid var(--pv-border-strong);
  border-radius: var(--pv-radius-sm);
  font-family: var(--pv-font-ui);
  font-weight: 600;
  cursor: pointer;
  transition:
    background 160ms ease,
    border-color 160ms ease,
    opacity 160ms ease;
  color: var(--pv-text);
  background: var(--pv-surface-2);
}
.pv-btn:focus-visible {
  outline: 2px solid var(--pv-accent);
  outline-offset: 2px;
}
.pv-btn:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}
.pv-btn--sm {
  padding: var(--pv-space-1) var(--pv-space-3);
  font-size: 0.8125rem;
}
.pv-btn--md {
  padding: var(--pv-space-2) var(--pv-space-4);
  font-size: 0.9375rem;
}
.pv-btn--primary {
  background: var(--pv-accent-soft);
  border-color: var(--pv-accent-border);
  color: var(--pv-text);
}
.pv-btn--primary:hover:not(:disabled) {
  background: color-mix(in oklch, var(--pv-accent) 22%, transparent);
}
.pv-btn--secondary:hover:not(:disabled) {
  background: var(--pv-surface-3);
}
.pv-btn--ghost {
  background: transparent;
  border-color: transparent;
  color: var(--pv-text-muted);
}
.pv-btn--ghost:hover:not(:disabled) {
  color: var(--pv-text);
  background: var(--pv-surface-1);
}
.pv-btn--danger {
  background: color-mix(in oklch, var(--pv-danger) 16%, transparent);
  border-color: color-mix(in oklch, var(--pv-danger) 40%, transparent);
}
.pv-btn__spinner {
  width: 0.875rem;
  height: 0.875rem;
  border: 2px solid var(--pv-border-strong);
  border-top-color: var(--pv-accent);
  border-radius: 50%;
  animation: pv-spin 700ms linear infinite;
}
.pv-btn__label--dim {
  opacity: 0.7;
}
@keyframes pv-spin {
  to {
    transform: rotate(360deg);
  }
}
@media (prefers-reduced-motion: reduce) {
  .pv-btn__spinner {
    animation-duration: 1.4s;
  }
}
</style>