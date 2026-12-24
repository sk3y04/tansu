<script setup lang="ts">
import {
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogOverlay,
  DialogPortal,
  DialogRoot,
  DialogTitle,
} from "reka-ui";
import PeIcon from "./PeIcon.vue";

defineProps<{ open?: boolean }>();
const emit = defineEmits<{ "update:open": [boolean] }>();
</script>

<template>
  <DialogRoot
    :open="open"
    @update:open="emit('update:open', $event)"
  >
    <DialogPortal>
      <DialogOverlay class="pe-dialog-overlay" />
      <DialogContent class="pe-dialog-content">
        <header class="pe-dialog-head">
          <DialogTitle class="pe-dialog-title">
            <slot name="title" />
          </DialogTitle>
          <DialogClose as-child>
            <button
              type="button"
              class="pe-btn-ghost pe-dialog-close"
              aria-label="Close dialog"
            >
              <PeIcon
                name="close"
                :size="13"
              />
            </button>
          </DialogClose>
        </header>
        <div class="pe-dialog-body">
          <slot />
        </div>
        <DialogDescription class="pe-sr-only">
          <slot name="description" />
        </DialogDescription>
        <footer
          v-if="$slots.actions"
          class="pe-dialog-actions"
        >
          <slot name="actions" />
        </footer>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>

<style scoped>
.pe-dialog-overlay {
  position: fixed;
  inset: 0;
  background: var(--overlay-scrim);
  z-index: 50;
}

.pe-dialog-content {
  position: fixed;
  top: 50%;
  left: 50%;
  transform: translate(-50%, -50%);
  z-index: 51;
  width: min(500px, calc(100vw - 24px));
  max-height: calc(100vh - 48px);
  display: flex;
  flex-direction: column;
  background: var(--bg-elevated);
  border: 1px solid var(--border-strong);
  border-radius: 6px;
  box-shadow: 0 14px 36px rgba(0, 0, 0, 0.5);
  overflow: hidden;
}

.pe-dialog-head {
  height: 48px;
  padding: 0 14px 0 18px;
  border-bottom: 1px solid var(--hairline);
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-shrink: 0;
}

.pe-dialog-title {
  margin: 0;
  font-size: 15px;
  font-weight: 600;
  color: var(--text-1);
}

.pe-dialog-close {
  width: 30px;
  height: 30px;
  padding: 0;
}

.pe-dialog-body {
  padding: 18px;
  overflow-y: auto;
  color: var(--text-2);
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.pe-dialog-actions {
  padding: 12px 18px;
  border-top: 1px solid var(--hairline);
  background: var(--bg-chrome);
  display: flex;
  justify-content: flex-end;
  gap: 10px;
}
</style>
