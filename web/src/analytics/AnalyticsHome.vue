<script setup lang="ts">
import { t } from '../i18n';
</script>
<template>
  <section>
    <nav :aria-label="t('preview.nav.analytics')" class="analytics-tabs">
      <RouterLink to="/analytics/reports">{{ t('analytics.reports') }}</RouterLink>
      <RouterLink to="/analytics/dashboards">{{ t('analytics.dashboards') }}</RouterLink>
    </nav>
    <RouterView />
  </section>
</template>
<style scoped>
.analytics-tabs { display: flex; gap: 1.5rem; margin-block-end: 1.5rem; }
.router-link-active { font-weight: bold; text-decoration-thickness: .2em; }
</style>
