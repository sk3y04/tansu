<script setup lang="ts">
import { computed } from "vue";
import PeIcon from "../components/PeIcon.vue";
import { useAppState } from "../composables/useAppState";
import CollectionsView from "./CollectionsView.vue";
import WatchesView from "./WatchesView.vue";

const { activeView, subscriptionsTab, setSubscriptionsTab } = useAppState();
const isActive = computed(() => activeView.value === "subscriptions");
</script>

<template>
  <div class="sub-root">
    <Teleport
      v-if="isActive"
      to="#pe-toolbar-controls"
    >
      <div
        class="pe-subtabs"
        role="tablist"
        aria-label="Subscription types"
      >
        <button
          type="button"
          role="tab"
          :aria-selected="subscriptionsTab === 'collections'"
          :class="['pe-tab', { 'pe-tab-active': subscriptionsTab === 'collections' }]"
          @click="setSubscriptionsTab('collections')"
        >
          <PeIcon
            name="collections"
            :size="13"
          />
          <span>Collections</span>
        </button>
        <button
          type="button"
          role="tab"
          :aria-selected="subscriptionsTab === 'watches'"
          :class="['pe-tab', { 'pe-tab-active': subscriptionsTab === 'watches' }]"
          @click="setSubscriptionsTab('watches')"
        >
          <PeIcon
            name="watches"
            :size="13"
          />
          <span>Watches</span>
        </button>
      </div>
    </Teleport>

    <KeepAlive>
      <CollectionsView
        v-if="subscriptionsTab === 'collections'"
        :active="isActive && subscriptionsTab === 'collections'"
      />
      <WatchesView
        v-else
        :active="isActive && subscriptionsTab === 'watches'"
      />
    </KeepAlive>
  </div>
</template>

<style scoped>
.sub-root {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
}
</style>
