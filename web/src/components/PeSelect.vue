<script setup lang="ts" generic="T extends string = string">
import {
  SelectContent,
  SelectIcon,
  SelectItem,
  SelectItemIndicator,
  SelectItemText,
  SelectPortal,
  SelectRoot,
  SelectTrigger,
  SelectValue,
  SelectViewport,
} from "reka-ui";
import { computed } from "vue";
import PeIcon from "./PeIcon.vue";

export interface SelectOption<V extends string = string> {
  value: V;
  label: string;
  disabled?: boolean;
}

// Reka UI SelectItem forbids an empty string value; map "" transparently.
const EMPTY_SENTINEL = "__pe_empty__";

const props = withDefaults(
  defineProps<{
    modelValue: T;
    options: SelectOption<T>[];
    id?: string;
    ariaLabel?: string;
    size?: "sm" | "md";
    disabled?: boolean;
    placeholder?: string;
  }>(),
  {
    id: undefined,
    ariaLabel: undefined,
    size: "md",
    disabled: false,
    placeholder: "Select...",
  },
);

const emit = defineEmits<{
  "update:modelValue": [value: T];
}>();

const encodedOptions = computed(() =>
  props.options.map((o) => ({
    ...o,
    encoded: o.value === "" ? EMPTY_SENTINEL : o.value,
  })),
);

const internalValue = computed({
  get: () => (props.modelValue === "" ? EMPTY_SENTINEL : props.modelValue),
  set: (val: string) => {
    emit("update:modelValue", (val === EMPTY_SENTINEL ? "" : val) as T);
  },
});

const selectedLabel = computed(
  () => props.options.find((o) => o.value === props.modelValue)?.label ?? "",
);
</script>

<template>
  <SelectRoot
    v-model="internalValue"
    :disabled="disabled"
  >
    <SelectTrigger
      :id="id"
      :aria-label="ariaLabel"
      :class="['pe-select-trigger', { 'pe-select-trigger--sm': size === 'sm' }]"
    >
      <SelectValue
        class="pe-select-value"
        :placeholder="placeholder"
      >
        {{ selectedLabel || placeholder }}
      </SelectValue>
      <SelectIcon class="pe-select-chevron">
        <PeIcon
          name="chevron-down"
          :size="size === 'sm' ? 12 : 13"
        />
      </SelectIcon>
    </SelectTrigger>

    <SelectPortal>
      <SelectContent
        class="pe-select-content"
        position="popper"
        :side-offset="4"
        align="start"
      >
        <SelectViewport class="pe-select-viewport">
          <SelectItem
            v-for="opt in encodedOptions"
            :key="opt.encoded"
            :value="opt.encoded"
            :disabled="opt.disabled"
            class="pe-select-item"
          >
            <SelectItemText>{{ opt.label }}</SelectItemText>
            <SelectItemIndicator class="pe-select-check">
              <PeIcon
                name="check"
                :size="13"
              />
            </SelectItemIndicator>
          </SelectItem>
        </SelectViewport>
      </SelectContent>
    </SelectPortal>
  </SelectRoot>
</template>

<style>
.pe-select-trigger {
  width: 100%;
  height: 32px;
  padding: 0 9px 0 10px;
  display: inline-flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  background: var(--bg-chrome);
  border: 1px solid var(--input-border);
  border-radius: 4px;
  color: var(--text-1);
  font-family: var(--pe-font-ui);
  font-size: 13px;
  line-height: 1.4;
  text-align: left;
  cursor: pointer;
  outline: none;
  transition: border-color 110ms ease, background-color 110ms ease;
}

.pe-select-trigger--sm {
  height: 28px;
  padding: 0 7px 0 8px;
  font-size: 12px;
}

.pe-select-trigger:hover:not([data-disabled]) {
  border-color: var(--border-strong);
}

.pe-select-trigger:focus-visible,
.pe-select-trigger[data-state="open"] {
  border-color: var(--accent);
  outline: none;
}

.pe-select-trigger[data-disabled] {
  opacity: 0.48;
  cursor: not-allowed;
}

.pe-select-value {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.pe-select-chevron {
  color: var(--text-3);
  display: inline-flex;
  align-items: center;
  flex-shrink: 0;
  transition: transform 120ms ease, color 100ms ease;
}

.pe-select-trigger:hover:not([data-disabled]) .pe-select-chevron,
.pe-select-trigger[data-state="open"] .pe-select-chevron {
  color: var(--text-1);
}

.pe-select-trigger[data-state="open"] .pe-select-chevron {
  transform: rotate(180deg);
}

/* Floating matte popover menu (6px overlay radius + allowed shadow) */
.pe-select-content {
  z-index: 80;
  min-width: var(--reka-select-trigger-width);
  max-height: min(260px, var(--reka-select-content-available-height));
  background: var(--bg-elevated);
  border: 1px solid var(--border-strong);
  border-radius: 6px;
  box-shadow: 0 10px 28px rgba(0, 0, 0, 0.42);
  overflow: hidden;
}

.pe-select-viewport {
  padding: 4px;
}

.pe-select-item {
  height: 28px;
  padding: 0 8px 0 9px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  border-radius: 3px;
  font-family: var(--pe-font-ui);
  font-size: 12.5px;
  color: var(--text-1);
  cursor: pointer;
  outline: none;
  user-select: none;
  white-space: nowrap;
}

.pe-select-item[data-highlighted] {
  background: var(--bg-selected);
  color: var(--text-1);
}

.pe-select-item[data-state="checked"] {
  font-weight: 500;
}

.pe-select-item[data-disabled] {
  color: var(--text-3);
  opacity: 0.55;
  cursor: not-allowed;
}

.pe-select-check {
  color: var(--accent);
  display: inline-flex;
  align-items: center;
  flex-shrink: 0;
}
</style>
