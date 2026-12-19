<script setup lang="ts">
// PvDialog — modal built on reka-ui's Dialog primitives (focus trap, ESC,
// scroll lock come from the primitive; the styling is ours). Shadows are
// allowed here: dialogs physically lift.
import { DialogRoot, DialogPortal, DialogOverlay, DialogContent, DialogClose, DialogTitle, DialogDescription } from "reka-ui";

defineProps<{ open?: boolean }>();
const emit = defineEmits<{ "update:open": [boolean] }>();
</script>

<template>
  <DialogRoot
    :open="open"
    @update:open="emit('update:open', $event)"
  >
    <DialogPortal>
      <DialogOverlay class="pv-dialog__overlay" />
      <DialogContent
        class="pv-dialog__content"
        @pointer-down-outside.prevent
      >
        <header class="pv-dialog__head">
          <DialogTitle class="pv-dialog__title">
            <slot name="title" />
          </DialogTitle>
          <DialogClose as-child>
            <button
              class="pv-dialog__close"
              aria-label="Close dialog"
            >
              ×
            </button>
          </DialogClose>
        </header>
        <div class="pv-dialog__body">
          <slot />
        </div>
        <DialogDescription class="pv-dialog__sr">
          <slot name="description" />
        </DialogDescription>
        <footer
          v-if="$slots.actions"
          class="pv-dialog__actions"
        >
          <slot name="actions" />
        </footer>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>

<style scoped>
.pv-dialog__overlay {
  position: fixed;
  inset: 0;
  background: oklch(0.1 0.01 255 / 0.72);
  z-index: 40;
}
.pv-dialog__content {
  position: fixed;
  top: 50%;
  left: 50%;
  transform: translate(-50%, -50%);
  z-index: 41;
  width: min(34rem, calc(100vw - 2rem));
  max-height: calc(100vh - 4rem);
  overflow-y: auto;
  background: var(--pv-bg-elevated);
  border: 1px solid var(--pv-border-strong);
  border-radius: var(--pv-radius-lg);
  box-shadow: 0 1.5rem 3rem oklch(0.08 0.01 255 / 0.55);
  padding: var(--pv-space-5);
}
.pv-dialog__head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: var(--pv-space-3);
  margin-bottom: var(--pv-space-4);
}
.pv-dialog__title {
  margin: 0;
  font-family: var(--pv-font-display);
  font-size: 1.25rem;
  font-weight: 600;
  color: var(--pv-text);
}
.pv-dialog__close {
  background: transparent;
  border: none;
  color: var(--pv-text-muted);
  font-size: 1.375rem;
  line-height: 1;
  cursor: pointer;
  padding: var(--pv-space-1);
  border-radius: var(--pv-radius-sm);
}
.pv-dialog__close:hover {
  color: var(--pv-text);
  background: var(--pv-surface-2);
}
.pv-dialog__close:focus-visible {
  outline: 2px solid var(--pv-accent);
  outline-offset: 2px;
}
.pv-dialog__body {
  color: var(--pv-text-muted);
  font-size: 0.9375rem;
}
.pv-dialog__actions {
  display: flex;
  justify-content: flex-end;
  gap: var(--pv-space-3);
  margin-top: var(--pv-space-5);
}
.pv-dialog__sr {
  position: absolute;
  width: 1px;
  height: 1px;
  overflow: hidden;
  clip: rect(0 0 0 0);
  white-space: nowrap;
}
</style>