<script setup lang="ts">
// PvPanel — the content container primitive. One scroll region per view;
// panels are quiet surfaces with a 1px border, never floating glass cards.
withDefaults(defineProps<{ title?: string; dense?: boolean }>(), { title: "", dense: false });
</script>

<template>
  <section :class="['pv-panel', { 'pv-panel--dense': dense }]">
    <header
      v-if="$slots.title || title"
      class="pv-panel__head"
    >
      <h2 class="pv-panel__title">
        <slot name="title">
          {{ title }}
        </slot>
      </h2>
      <div
        v-if="$slots.actions"
        class="pv-panel__actions"
      >
        <slot name="actions" />
      </div>
    </header>
    <div class="pv-panel__body">
      <slot />
    </div>
  </section>
</template>

<style scoped>
.pv-panel {
  background: var(--pv-surface-1);
  border: 1px solid var(--pv-border-subtle);
  border-radius: var(--pv-radius-md);
  overflow: hidden;
}
.pv-panel__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--pv-space-3);
  padding: var(--pv-space-3) var(--pv-space-4);
  border-bottom: 1px solid var(--pv-border-subtle);
}
.pv-panel__title {
  margin: 0;
  font-family: var(--pv-font-display);
  font-size: 1.0625rem;
  font-weight: 600;
  color: var(--pv-text);
}
.pv-panel__body {
  padding: var(--pv-space-4);
}
.pv-panel--dense .pv-panel__body {
  padding: var(--pv-space-3);
}
</style>