import { onBeforeUnmount, ref } from "vue";

export function useCopy() {
  const copiedKey = ref<string | null>(null);
  let timer: ReturnType<typeof setTimeout> | null = null;

  async function copy(key: string, text: string): Promise<void> {
    if (!text) return;
    try {
      await navigator.clipboard?.writeText(text);
    } catch {
      /* clipboard permission unavailable */
    }
    copiedKey.value = key;
    if (timer) clearTimeout(timer);
    timer = setTimeout(() => {
      if (copiedKey.value === key) copiedKey.value = null;
    }, 1500);
  }

  onBeforeUnmount(() => {
    if (timer) clearTimeout(timer);
  });

  return { copiedKey, copy };
}
