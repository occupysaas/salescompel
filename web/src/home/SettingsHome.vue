<script setup lang="ts">
import { t } from '../i18n';
import { objects, catalogLoading } from '../app/catalog.ts';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import { setupAllowed } from '../setup/setup-access.ts';
const setup = [
  { path: '/setup', label: 'nav.setup' }, { path: '/setup/flows', label: 'setup.flows.title' },
  { path: '/setup/workflow-rules', label: 'setup.workflow.title' }, { path: '/setup/outbound-messages', label: 'setup.outbound.title' },
  { path: '/setup/assignment-rules', label: 'setup.assignmentRules.title' },
];
</script>
<template>
  <div class="p-title"><h1 tabindex="-1">{{ t('nav.settingsHome') }}</h1></div>
  <section v-if="setupAllowed" class="p-panel" aria-labelledby="settings-setup">
    <h2 id="settings-setup">{{ t('nav.setup') }}</h2>
    <ul><li v-for="page in setup" :key="page.path"><RouterLink :to="page.path">{{ t(page.label) }}</RouterLink></li></ul>
  </section>
  <section class="p-panel" aria-labelledby="settings-objects">
    <h2 id="settings-objects">{{ t('app.objects') }}</h2>
    <p>{{ t('app.homeHint') }}</p>
    <div :aria-busy="catalogLoading">
      <LoadingSpinner v-if="catalogLoading" />
      <ul v-else class="objects"><li v-for="object in objects" :key="object.name"><RouterLink :to="`/o/${encodeURIComponent(object.name)}`"><bdi>{{ object.labelPlural }}</bdi></RouterLink></li></ul>
    </div>
  </section>
</template>
<style scoped>
h2 { margin-block-start: 0; font-size: 1rem; }
ul { list-style: none; margin: 0; padding: 0; display: grid; gap: .75rem; }
.objects { grid-template-columns: repeat(auto-fill, minmax(min(100%, 14rem), 1fr)); }
</style>
