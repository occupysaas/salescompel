<script setup lang="ts">
import RequestError from '../app/RequestError.vue';
import { computed, onBeforeUnmount, reactive, watch } from 'vue';
import { t, language, languages } from '../i18n';
import { DashboardState } from './dashboard-state.ts';
import type { ComponentResult } from './api.ts';
import { formatMeasure } from './format.ts';
import MetricCard from './MetricCard.vue';
import TableCard from './TableCard.vue';
import BarChart from './BarChart.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
const props = defineProps<{ id: string; state?: DashboardState }>();
const state = reactive(props.state ?? new DashboardState());
const locale = computed(() => languages.find(l => l.code === language.value)?.bcp47 ?? 'en-US');
const rtl = computed(() => languages.find(l => l.code === language.value)?.direction === 'rtl');
watch(() => props.id, id => { if (!props.state) void state.load(id); }, { immediate: true });
onBeforeUnmount(() => state.cancel());
// Each card waits for the run and for its measure formats, so its value shows once, formatted.
const busy = computed(() => !state.result || state.loading);
function placeholder(result?: ComponentResult) {
  if (result?.status === 'noAccess') return t('analytics.noAccess');
  if (result?.status === 'deleted') return t('analytics.deleted');
  return result?.status === 'error' ? result.error?.message ?? t('analytics.componentError') : t('analytics.componentError');
}
</script>
<template>
  <section :aria-busy="state.loading">
    <div class="p-title">
      <h1 tabindex="-1"><bdi>{{ state.dashboard?.label ?? t('analytics.dashboard') }}</bdi></h1>
      <RouterLink v-if="state.dashboard?.canEdit" :to="`/analytics/dashboards/${encodeURIComponent(id)}/edit`">{{ t('analytics.edit') }}</RouterLink>
      <button :disabled="state.loading" @click="state.load(id)">{{ t('analytics.refresh') }}</button>
    </div>
    <LoadingSpinner v-if="state.loading && !state.dashboard?.components.length" />
    <p v-if="state.error" role="alert"><RequestError :code="state.error" bare /><button @click="state.load(id)">{{ t('app.retry') }}</button></p>
    <p v-if="state.result">{{ t('analytics.lastRan') }} <bdi>{{ formatMeasure(state.result.ranAt, 'datetime', locale) }}</bdi></p>
    <div v-if="state.dashboard" class="dashboard-grid">
      <article v-for="(component, i) in state.dashboard.components" :key="i" :aria-busy="busy">
        <h2><RouterLink :to="`/analytics/reports/${encodeURIComponent(component.reportId)}`"><bdi>{{ component.title || t(`analytics.${component.type === 'Metric' ? 'metric' : component.type === 'Table' ? 'table' : 'barChart'}`) }}</bdi></RouterLink></h2>
        <LoadingSpinner v-if="!state.result || state.loading" />
        <template v-else-if="state.result.components[i]?.status === 'ok'">
          <MetricCard v-if="component.type === 'Metric'" :value="state.result.components[i]!.value" :type="state.type(component)" :locale="locale" :currency="state.currency" />
          <TableCard v-else-if="component.type === 'Table'" :rows="state.result.components[i]!.rows" :more="state.result.components[i]!.more" :type="state.type(component)" :locale="locale" :currency="state.currency" />
          <BarChart v-else :rows="state.result.components[i]!.rows" :type="state.type(component)" :locale="locale" :currency="state.currency" :rtl="rtl" />
        </template>
        <p v-else role="status"><bdi>{{ placeholder(state.result.components[i]) }}</bdi></p>
      </article>
    </div>
  </section>
</template>
<style scoped>
.dashboard-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 1rem; }
article { border: 1px solid var(--p-hair); padding: 1rem; min-inline-size: 0; overflow-wrap: anywhere; }
@media (max-width: 800px) { .dashboard-grid { grid-template-columns: minmax(0, 1fr); } }
</style>
