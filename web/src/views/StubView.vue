<script setup lang="ts">
// StubView — the milestone placeholder. It proves the design system (panel,
// badge, empty state, type scale) and names the milestone that fills the view,
// so "not implemented yet" is stated, never faked.
import PvBadge from "../components/PvBadge.vue";
import PvEmpty from "../components/PvEmpty.vue";
import PvPanel from "../components/PvPanel.vue";
import type { ViewId, ViewMeta } from "./views";

const props = defineProps<{ viewId: ViewId; views: ViewMeta[] }>();

function meta(): ViewMeta | undefined {
  return props.views.find((v) => v.id === props.viewId);
}
</script>

<template>
  <PvPanel>
    <template #title>
      {{ meta()?.label ?? props.viewId }}
      <PvBadge tone="neutral">
        M{{ meta()?.milestone }}
      </PvBadge>
    </template>
    <PvEmpty
      :title="`This view lands in Milestone ${meta()?.milestone}`"
      :hint="`The ${meta()?.label ?? props.viewId} view is wired into the nav shell; its content arrives with the milestone that owns it.`"
    >
      <template #actions>
        <span class="pv-stub__note">Design-proof state: tokens, panel, badge and empty primitive are live.</span>
      </template>
    </PvEmpty>
  </PvPanel>
</template>

<style scoped>
.pv-stub__note {
  font-size: 0.8125rem;
  color: var(--pv-text-faint);
}
</style>