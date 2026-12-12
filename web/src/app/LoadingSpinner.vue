<script setup lang="ts">
// The one spinner for every area waiting on a GET (docs/ui-ux.md, "Loading").
// The area being loaded sets aria-busy="true" itself; this is the status inside it.
import { t } from '../i18n';
defineProps<{
  /** A compact, inline spinner for "Load more" and small areas. */
  inline?: boolean;
  /** Shows the "Loading…" text only to assistive technology. */
  hideText?: boolean;
  /** Only the picture, with no status of its own: for an area whose always-present live region
   *  already announces "Loading…" (a status inserted already filled is often not announced). */
  quiet?: boolean;
}>();
</script>
<template>
  <span class="p-loading" :class="{ 'p-loading-inline': inline }" v-bind="quiet ? { 'aria-hidden': 'true' } : { role: 'status', 'aria-label': t('state.loading') }">
    <span class="p-spinner" aria-hidden="true"></span>
    <span class="p-loading-text" :class="{ 'p-sr-only': hideText }">{{ t('state.loading') }}</span>
  </span>
</template>
<style scoped>
.p-loading { display: flex; align-items: center; justify-content: center; gap: .6rem; min-block-size: 6rem; color: var(--p-muted); }
.p-loading-inline { display: inline-flex; justify-content: flex-start; min-block-size: 2rem; gap: .4rem; }
.p-spinner {
  flex: none; inline-size: 1.5rem; block-size: 1.5rem; box-sizing: border-box; border-radius: 50%;
  border: 3px solid var(--p-hair); border-block-start-color: var(--p-accent);
  animation: p-spin .8s linear infinite;
}
.p-loading-inline .p-spinner { inline-size: 1rem; block-size: 1rem; border-width: 2px; }
@keyframes p-spin { to { transform: rotate(360deg); } }
@media (prefers-reduced-motion: reduce) {
  .p-spinner { animation: none; }
}
</style>
