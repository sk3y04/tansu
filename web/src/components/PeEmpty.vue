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
    <div
      v-if="icon"
      class="pe-empty-icon"
    >
      <PeIcon
        :name="icon"
        :size="16"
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
  </div>
</template>

<style scoped>
.pe-empty {
  padding: 28px 20px;
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 6px;
}

.pe-empty-icon {
  width: 32px;
  height: 32px;
  margin-bottom: 4px;
  border-radius: 4px;
  background: var(--bg-elevated);
  border: 1px solid var(--hairline);
  color: var(--text-3);
  display: flex;
  align-items: center;
  justify-content: center;
}

.pe-empty-title {
  font-size: 13.5px;
  font-weight: 600;
  color: var(--text-1);
}

.pe-empty-hint {
  font-size: 12.5px;
  color: var(--text-2);
  max-width: 500px;
  line-height: 1.5;
}

.pe-empty-actions {
  margin-top: 8px;
  display: flex;
  gap: 8px;
}
</style>
