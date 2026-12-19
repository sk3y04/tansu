<script setup lang="ts">
// M0 scaffold shell: replaced by the nav shell + v-show views in Milestone 1.
// Kept minimal so `vue-tsc --noEmit` and `vite build` pass from day one.
</script>

<template>
  <main class="pv-shell">
    <p>Provenance web UI — scaffold (Milestone 0).</p>
  </main>
</template>

<style scoped>
.pv-shell {
  min-height: 100vh;
  padding: 2rem;
  background: var(--pv-surface-0, #14100e);
  color: var(--pv-ink-1, #e8e0d8);
  font-family: "Public Sans Variable", "Public Sans", system-ui, sans-serif;
}
</style>