<script setup lang="ts">
import { onMounted, ref } from "vue";
import { api, setToken } from "../api/client";
import { useAppState } from "../composables/useAppState";
import PeIcon from "./PeIcon.vue";

const emit = defineEmits<{ unlocked: [] }>();

const { health, serverConnected, refreshHealth, theme, toggleTheme } = useAppState();
const tokenInput = ref("");
const showToken = ref(false);
const checking = ref(false);
const errorMsg = ref("");

onMounted(() => {
  void refreshHealth();
});

async function submit(): Promise<void> {
  const value = tokenInput.value.trim();
  if (!value || checking.value) return;
  checking.value = true;
  errorMsg.value = "";
  setToken(value);
  try {
    const { response } = await api.GET("/api/v1/capabilities");
    if (response.status === 401) {
      setToken(null);
      errorMsg.value = "Invalid bearer token. Check the token printed by tansu serve.";
      return;
    }
    if (!response.ok) {
      setToken(null);
      errorMsg.value = `Server rejected authentication (${response.status}).`;
      return;
    }
    tokenInput.value = "";
    emit("unlocked");
  } catch {
    setToken(null);
    errorMsg.value = "Cannot reach the tansu server.";
  } finally {
    checking.value = false;
  }
}
</script>

<template>
  <div class="pe-unlock-root">
    <main class="pe-unlock-center">
      <section
        class="pe-unlock-panel"
        data-testid="unlock-panel"
        aria-labelledby="pe-unlock-heading"
      >
        <header class="pe-unlock-head">
          <div class="pe-unlock-brand">
            <PeIcon
              name="lock"
              :size="14"
              class="pe-unlock-brand-icon"
            />
            <h1
              id="pe-unlock-heading"
              class="pe-unlock-title"
            >
              Tansu
            </h1>
          </div>
          <span
            v-if="health?.version"
            class="pe-tabular pe-unlock-ver"
          >
            {{ health.version.split("-")[0] }}
          </span>
        </header>

        <form
          class="pe-unlock-body"
          @submit.prevent="submit"
        >
          <div>
            <label
              class="pe-label"
              for="pv-token"
            >
              Server bearer token
            </label>
            <div class="pe-token-wrap">
              <input
                id="pv-token"
                v-model="tokenInput"
                class="pe-input pe-mono pe-token-input"
                :type="showToken ? 'text' : 'password'"
                autocomplete="off"
                autofocus
                placeholder="Paste token from tansu serve"
              >
              <button
                type="button"
                class="pe-token-eye"
                :aria-label="showToken ? 'Hide token' : 'Show token'"
                @click="showToken = !showToken"
              >
                <PeIcon
                  :name="showToken ? 'eye-off' : 'eye'"
                  :size="14"
                />
              </button>
            </div>
          </div>

          <p
            v-if="errorMsg"
            class="pe-unlock-err"
            role="alert"
          >
            <PeIcon
              name="alert"
              :size="13"
            />
            <span>{{ errorMsg }}</span>
          </p>

          <div class="pe-unlock-actions">
            <button
              type="submit"
              class="pe-btn-primary"
              :disabled="!tokenInput.trim() || checking"
            >
              <PeIcon
                name="unlock"
                :size="14"
              />
              <span>{{ checking ? "Verifying..." : "Unlock" }}</span>
            </button>
          </div>

          <p class="pe-unlock-hint">
            Only needed when serve requires a token (non-loopback bind or --web-token). Held in tab memory only.
          </p>
        </form>
      </section>
    </main>

    <footer class="pe-unlock-status pe-tabular">
      <span class="pe-unlock-conn">
        <span
          class="pe-status-sq"
          :style="{ background: serverConnected ? 'var(--ok)' : 'var(--warn)' }"
        />
        <span>
          {{ health?.listenAddr || "localhost:8791" }}
          {{ serverConnected ? "Reachable" : "Connecting" }}
        </span>
      </span>
      <button
        type="button"
        class="pe-btn-ghost pe-unlock-theme"
        @click="toggleTheme"
      >
        <PeIcon
          :name="theme === 'graphite' ? 'moon' : 'sun'"
          :size="12"
        />
        <span>{{ theme === "graphite" ? "Theme: Graphite" : "Theme: Light" }}</span>
      </button>
    </footer>
  </div>
</template>

<style scoped>
.pe-unlock-root {
  height: 100vh;
  width: 100vw;
  display: flex;
  flex-direction: column;
  background: var(--bg-chrome);
}

.pe-unlock-center {
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 16px;
}

.pe-unlock-panel {
  width: min(440px, 100%);
  background: var(--bg-canvas);
  border: 1px solid var(--hairline);
  border-radius: 6px;
  overflow: hidden;
}

.pe-unlock-head {
  height: 50px;
  padding: 0 18px;
  background: var(--bg-elevated);
  border-bottom: 1px solid var(--hairline);
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.pe-unlock-brand {
  display: inline-flex;
  align-items: center;
  gap: 9px;
}

.pe-unlock-brand-icon {
  color: var(--accent-text);
}

.pe-unlock-title {
  margin: 0;
  font-size: 16px;
  font-weight: 600;
  color: var(--text-1);
}

.pe-unlock-ver {
  font-size: 12.5px;
  color: var(--text-3);
}

.pe-unlock-body {
  padding: 20px 18px;
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.pe-token-wrap {
  position: relative;
  display: flex;
  align-items: center;
}

.pe-token-input {
  padding-right: 34px;
}

.pe-token-eye {
  position: absolute;
  right: 4px;
  width: 24px;
  height: 24px;
  padding: 0;
  border: none;
  border-radius: 3px;
  background: transparent;
  color: var(--text-3);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
}

.pe-token-eye:hover {
  background: var(--bg-hover);
  color: var(--text-1);
}

.pe-unlock-err {
  margin: 0;
  font-size: 13px;
  color: var(--err);
  display: flex;
  align-items: center;
  gap: 7px;
}

.pe-unlock-actions {
  display: flex;
  justify-content: flex-end;
}

.pe-unlock-hint {
  margin: 0;
  padding-top: 12px;
  border-top: 1px solid var(--hairline);
  font-size: 13px;
  color: var(--text-3);
  line-height: 1.5;
}

.pe-unlock-status {
  height: var(--pe-statusbar-h);
  flex-shrink: 0;
  background: var(--bg-chrome);
  border-top: 1px solid var(--hairline);
  padding: 0 16px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 12.5px;
  color: var(--text-2);
}

.pe-unlock-conn {
  display: inline-flex;
  align-items: center;
  gap: 7px;
}

.pe-unlock-theme {
  height: 24px;
  font-size: 12.5px;
  padding: 0 7px;
  gap: 6px;
}
</style>
