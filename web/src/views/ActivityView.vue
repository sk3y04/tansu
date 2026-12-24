<script setup lang="ts">
import { computed } from "vue";
import PeIcon from "../components/PeIcon.vue";
import { useAppState } from "../composables/useAppState";
import HistoryView from "./HistoryView.vue";
import JobsView from "./JobsView.vue";
import SessionsView from "./SessionsView.vue";

const { activeView, activityTab, activeJobsCount, setActivityTab } = useAppState();
const isActive = computed(() => activeView.value === "activity");
</script>

<template>
  <div class="act-root">
    <Teleport
      v-if="isActive"
      to="#pe-toolbar-controls"
    >
      <div
        class="pe-subtabs"
        role="tablist"
        aria-label="Activity sections"
      >
        <button
          type="button"
          role="tab"
          :aria-selected="activityTab === 'jobs'"
          :class="['pe-tab', { 'pe-tab-active': activityTab === 'jobs' }]"
          @click="setActivityTab('jobs')"
        >
          <PeIcon
            name="jobs"
            :size="13"
          />
          <span>Jobs</span>
          <span
            v-if="activeJobsCount > 0"
            class="pe-tab-count"
          >{{ activeJobsCount }}</span>
        </button>
        <button
          type="button"
          role="tab"
          :aria-selected="activityTab === 'sessions'"
          :class="['pe-tab', { 'pe-tab-active': activityTab === 'sessions' }]"
          @click="setActivityTab('sessions')"
        >
          <PeIcon
            name="sessions"
            :size="13"
          />
          <span>Sessions</span>
        </button>
        <button
          type="button"
          role="tab"
          :aria-selected="activityTab === 'history'"
          :class="['pe-tab', { 'pe-tab-active': activityTab === 'history' }]"
          @click="setActivityTab('history')"
        >
          <PeIcon
            name="history"
            :size="13"
          />
          <span>History</span>
        </button>
      </div>
    </Teleport>

    <KeepAlive>
      <JobsView
        v-if="activityTab === 'jobs'"
        :active="isActive && activityTab === 'jobs'"
      />
      <SessionsView
        v-else-if="activityTab === 'sessions'"
        :active="isActive && activityTab === 'sessions'"
      />
      <HistoryView
        v-else
        :active="isActive && activityTab === 'history'"
      />
    </KeepAlive>
  </div>
</template>

<style scoped>
.act-root {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
}
</style>
