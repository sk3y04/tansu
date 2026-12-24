<script setup lang="ts">
import type { IconName } from "../views/views";
import PeIcon from "./PeIcon.vue";

defineProps<{
  title: string;
  hint?: string;
  icon?: IconName;
}>();
</script>

<template>
  <div class="pe-empty">
    <div class="pe-empty-inner">
      <div
        v-if="icon"
        class="pe-empty-icon"
      >
        <PeIcon
          :name="icon"
          :size="22"
        />
      </div>
      <div class="pe-empty-title">
        {{ title }}
      </div>
      <div
        v-if="hint"
        class="pe-empty-hint"
      >
        {{ hint }}
      </div>
      <div
        v-if="$slots.actions"
        class="pe-empty-actions"
      >
        <slot name="actions" />
      </div>
      <div
        v-if="$slots.extra"
        class="pe-empty-extra"
      >
        <slot name="extra" />
      </div>
    </div>
  </div>
</template>

<style scoped>
.pe-empty {
  flex: 1;
  min-height: 100%;
  width: 100%;
  padding: 40px 28px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
}

.pe-empty-inner {
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
  gap: 10px;
  max-width: 680px;
  width: 100%;
}

.pe-empty-icon {
  width: 56px;
  height: 56px;
  margin-bottom: 6px;
  border-radius: 6px;
  background: var(--accent-soft);
  border: 1px solid var(--accent-border);
  color: var(--accent-text);
  display: flex;
  align-items: center;
  justify-content: center;
}

.pe-empty-title {
  font-size: 17px;
  font-weight: 600;
  letter-spacing: -0.015em;
  color: var(--text-1);
}

.pe-empty-hint {
  font-size: 14px;
  color: var(--text-2);
  max-width: 520px;
  line-height: 1.6;
}

.pe-empty-actions {
  margin-top: 8px;
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  gap: 10px;
}

.pe-empty-extra {
  margin-top: 20px;
  width: 100%;
}
</style>
