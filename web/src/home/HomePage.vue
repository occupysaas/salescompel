<script setup lang="ts">
// The frame of a home page: the title row, the figures, and the other cards two to a row.
import { t } from '../i18n';
import ScopeSwitch from './ScopeSwitch.vue';
import type { Home } from './use-home.ts';
defineProps<{ title: string; home: Home; scoped?: boolean; /** The area's menu, named when there is nothing to show. */ menu?: string }>();
</script>
<template>
  <div class="p-title">
    <h1 tabindex="-1">{{ title }}</h1>
    <div class="actions">
      <slot name="actions" />
      <ScopeSwitch v-if="scoped" />
      <button type="button" :disabled="home.state.loading" @click="home.refresh()">{{ t('analytics.refresh') }}</button>
    </div>
  </div>
  <p v-if="menu && home.state.nothing" role="status">{{ t('home.nothing', { menu }) }}</p>
  <div v-if="$slots.figures" class="figures"><slot name="figures" /></div>
  <div class="cards"><slot /></div>
</template>
<style scoped>
.actions { display: flex; flex-wrap: wrap; gap: .75rem; align-items: center; justify-content: flex-end; }
.figures, .cards { display: grid; gap: 24px; margin-block-end: 24px; align-items: stretch; }
.figures { grid-template-columns: repeat(auto-fit, minmax(min(100%, 14rem), 1fr)); }
/* At most two to a row: a third would need more than 40% of the width. */
.cards { grid-template-columns: repeat(auto-fit, minmax(min(100%, max(24rem, 40%)), 1fr)); }
.cards > :slotted(.p-panel) { margin: 0; padding: 20px; }
.cards :deep(h2) { margin-block-start: 0; font-size: 1rem; }
/* The last card fills its row when it would be alone in it. */
.cards > :slotted(.p-panel:last-child:nth-child(odd)) { grid-column: 1 / -1; }
@media (max-width: 800px) {
  .figures, .cards { grid-template-columns: minmax(0, 1fr); gap: 16px; }
  .actions { justify-content: flex-start; }
}
</style>
