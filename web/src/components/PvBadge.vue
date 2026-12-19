<script setup lang="ts">
// PvBadge — small status/identity chip. Tone maps to DESIGN.md semantics:
// neutral, accent, success, warning, danger. Platform identity must never
// rely on color alone — the label text always carries the meaning.
type Tone = "neutral" | "accent" | "success" | "warning" | "danger";
withDefaults(defineProps<{ tone?: Tone }>(), { tone: "neutral" });
</script>

<template>
  <span :class="['pv-badge', `pv-badge--${tone}`]"><slot /></span>
</template>

<style scoped>
.pv-badge {
  display: inline-flex;
  align-items: center;
  gap: var(--pv-space-1);
  padding: 0.125rem var(--pv-space-2);
  border-radius: var(--pv-radius-sm);
  border: 1px solid var(--pv-border-subtle);
  font-size: 0.75rem;
  font-weight: 600;
  letter-spacing: 0.01em;
  color: var(--pv-text-muted);
  background: var(--pv-surface-2);
  white-space: nowrap;
}
.pv-badge--accent {
  color: var(--pv-text);
  background: var(--pv-accent-soft);
  border-color: var(--pv-accent-border);
}
.pv-badge--success {
  color: var(--pv-success);
  border-color: color-mix(in oklch, var(--pv-success) 40%, transparent);
  background: color-mix(in oklch, var(--pv-success) 12%, transparent);
}
.pv-badge--warning {
  color: var(--pv-warning);
  border-color: color-mix(in oklch, var(--pv-warning) 40%, transparent);
  background: color-mix(in oklch, var(--pv-warning) 12%, transparent);
}
.pv-badge--danger {
  color: var(--pv-danger);
  border-color: color-mix(in oklch, var(--pv-danger) 40%, transparent);
  background: color-mix(in oklch, var(--pv-danger) 12%, transparent);
}
</style>