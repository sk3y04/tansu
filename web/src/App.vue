<script setup lang="ts">
// Nav shell (M1): view list per the milestone plan, token unlock screen, and
// health gating. Views are stubs until their milestone fills them in; the
// shell itself must prove the design system: tokens, primitives, states,
// keyboard/focus, reduced motion, one h1.
import { onMounted, ref, type Component } from "vue";
import { api, hasToken, setToken } from "./api/client";
import PvButton from "./components/PvButton.vue";
import PvState from "./components/PvState.vue";
import StubView from "./views/StubView.vue";
import CaptureView from "./views/CaptureView.vue";
import JobsView from "./views/JobsView.vue";
import SessionsView from "./views/SessionsView.vue";
import HistoryView from "./views/HistoryView.vue";
import LibraryView from "./views/LibraryView.vue";
import CollectionsView from "./views/CollectionsView.vue";
import WatchesView from "./views/WatchesView.vue";
import TorrentView from "./views/TorrentView.vue";
import SoulseekView from "./views/SoulseekView.vue";
import EncodeView from "./views/EncodeView.vue";
import SettingsView from "./views/SettingsView.vue";
import CookiesView from "./views/CookiesView.vue";
import SystemView from "./views/SystemView.vue";
import { VIEWS, type ViewId, type ViewMeta } from "./views/views";

// Real views replace their stubs as milestones land; everything else keeps
// the design-proof stub so the nav stays complete and honest.
const REAL_VIEWS: Partial<Record<ViewId, Component>> = {
  capture: CaptureView,
  jobs: JobsView,
  sessions: SessionsView,
  history: HistoryView,
  library: LibraryView,
  collections: CollectionsView,
  watches: WatchesView,
  torrent: TorrentView,
  soulseek: SoulseekView,
  encode: EncodeView,
  settings: SettingsView,
  cookies: CookiesView,
  system: SystemView,
};

const active = ref<ViewId>("capture");
const unlocked = ref(hasToken());
const bootState = ref<"loading" | "error" | "ready">("loading");
const bootMessage = ref("");
const tokenInput = ref("");
const views: ViewMeta[] = VIEWS;

async function boot(): Promise<void> {
  bootState.value = "loading";
  bootMessage.value = "";
  try {
    const { response } = await api.GET("/v1/health");
    if (!response.ok) {
      bootState.value = "error";
      bootMessage.value = `Health check failed (${response.status}).`;
      return;
    }
    bootState.value = "ready";
  } catch (err) {
    bootState.value = "error";
    bootMessage.value = err instanceof Error ? err.message : "Cannot reach the server.";
  }
}

function unlock(): void {
  const t = tokenInput.value.trim();
  if (!t) return;
  setToken(t);
  unlocked.value = true;
  tokenInput.value = "";
  void boot();
}

function retry(): void {
  if (hasToken()) void boot();
  else unlocked.value = false;
}

onMounted(() => {
  if (hasToken()) void boot();
});
</script>

<template>
  <div class="pv-app">
    <h1 class="pv-app__sr">
      Provenance
    </h1>

    <!-- Unlock screen: token paste, shown until a token is held. -->
    <main
      v-if="!unlocked"
      class="pv-unlock"
    >
      <section class="pv-unlock__card">
        <p class="pv-unlock__brand">
          Provenance
        </p>
        <label
          class="pv-unlock__label"
          for="pv-token"
        >Server token</label>
        <input
          id="pv-token"
          v-model="tokenInput"
          class="pv-unlock__input"
          type="password"
          autocomplete="off"
          placeholder="Paste the token printed by `provenance serve`"
          @keydown.enter="unlock"
        >
        <PvButton
          variant="primary"
          :disabled="!tokenInput.trim()"
          @click="unlock"
        >
          Unlock
        </PvButton>
        <p class="pv-unlock__hint">
          The token lives in this tab only — never in storage, never in the bundle.
        </p>
      </section>
    </main>

    <!-- Shell: nav rail + one scroll region. -->
    <div
      v-else
      class="pv-shell"
    >
      <nav
        class="pv-nav"
        aria-label="Views"
      >
        <ul class="pv-nav__list">
          <li
            v-for="v in views"
            :key="v.id"
          >
            <button
              :class="['pv-nav__item', { 'pv-nav__item--active': active === v.id }]"
              :aria-current="active === v.id ? 'page' : undefined"
              @click="active = v.id"
            >
              {{ v.label }}
            </button>
          </li>
        </ul>
      </nav>
      <main class="pv-main">
        <PvState
          :state="bootState"
          :message="bootMessage"
          @retry="retry"
        >
          <!-- Real views render directly; unimplemented views keep the stub.
               The extra props fall through as attrs on stub views only. -->
          <component
            :is="REAL_VIEWS[active] ?? StubView"
            :view-id="active"
            :views="views"
          />
        </PvState>
      </main>
    </div>
  </div>
</template>

<style scoped>
.pv-app {
  min-height: 100vh;
  background: var(--pv-bg);
  color: var(--pv-text);
  font-family: var(--pv-font-ui);
}
.pv-app__sr {
  position: absolute;
  width: 1px;
  height: 1px;
  overflow: hidden;
  clip: rect(0 0 0 0);
  white-space: nowrap;
}
.pv-unlock {
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: 100vh;
  padding: var(--pv-space-4);
}
.pv-unlock__card {
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-3);
  width: min(26rem, 100%);
  padding: var(--pv-space-6);
  background: var(--pv-bg-elevated);
  border: 1px solid var(--pv-border-subtle);
  border-radius: var(--pv-radius-lg);
}
.pv-unlock__brand {
  margin: 0;
  font-family: var(--pv-font-display);
  font-size: 1.5rem;
  font-weight: 600;
}
.pv-unlock__label {
  font-size: 0.8125rem;
  color: var(--pv-text-muted);
}
.pv-unlock__input {
  background: var(--pv-surface-1);
  border: 1px solid var(--pv-border-strong);
  border-radius: var(--pv-radius-sm);
  color: var(--pv-text);
  font-family: var(--pv-font-mono);
  font-size: 0.875rem;
  padding: var(--pv-space-2) var(--pv-space-3);
}
.pv-unlock__input:focus-visible {
  outline: 2px solid var(--pv-accent);
  outline-offset: 2px;
}
.pv-unlock__hint {
  margin: 0;
  font-size: 0.75rem;
  color: var(--pv-text-faint);
}
.pv-shell {
  display: grid;
  grid-template-columns: 12rem 1fr;
  min-height: 100vh;
}
.pv-nav {
  border-right: 1px solid var(--pv-border-subtle);
  background: var(--pv-bg-elevated);
  padding: var(--pv-space-4) var(--pv-space-2);
}
.pv-nav__list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: var(--pv-space-1);
}
.pv-nav__item {
  display: block;
  width: 100%;
  text-align: left;
  background: transparent;
  border: none;
  border-radius: var(--pv-radius-sm);
  color: var(--pv-text-muted);
  cursor: pointer;
  font-family: var(--pv-font-ui);
  font-size: 0.9375rem;
  padding: var(--pv-space-2) var(--pv-space-3);
}
.pv-nav__item:hover {
  color: var(--pv-text);
  background: var(--pv-surface-1);
}
.pv-nav__item:focus-visible {
  outline: 2px solid var(--pv-accent);
  outline-offset: -2px;
}
.pv-nav__item--active {
  color: var(--pv-text);
  background: var(--pv-accent-soft);
  box-shadow: inset 2px 0 0 var(--pv-accent);
}
.pv-main {
  padding: var(--pv-space-5);
  overflow-y: auto;
  max-height: 100vh;
}
@media (max-width: 768px) {
  .pv-shell {
    grid-template-columns: 1fr;
  }
  .pv-nav {
    border-right: none;
    border-bottom: 1px solid var(--pv-border-subtle);
  }
  .pv-nav__list {
    flex-direction: row;
    flex-wrap: wrap;
  }
  .pv-main {
    max-height: none;
  }
}
</style>