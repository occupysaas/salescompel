<script setup lang="ts">
import ErrorText from '../app/ErrorText.vue';
import { onMounted, onBeforeUnmount, reactive } from 'vue';
import { t, language, languages } from '../i18n';
import { AnalyticsListState } from './state.ts';
import { formatMeasure } from './format.ts';
import type { Kind } from './api.ts';
import { onModalClosed } from '../app/route-modal.ts';
import LoadingSpinner from '../app/LoadingSpinner.vue';
const props = defineProps<{ kind: Kind; state?: AnalyticsListState }>();
const state = reactive(props.state ?? new AnalyticsListState(props.kind));
onMounted(() => { void state.load(); });
onModalClosed(() => { void state.load(); });
onBeforeUnmount(() => state.cancel());
const locale = () => languages.find(l => l.code === language.value)?.bcp47 ?? 'en-US';
</script>
<template>
  <section :aria-busy="state.loading">
    <div class="p-title">
      <h1 tabindex="-1">{{ t(`analytics.${kind}`) }}</h1>
      <RouterLink v-if="kind === 'reports'" class="p-primary" to="/analytics/reports/new">{{ t('analytics.newReport') }}</RouterLink>
      <RouterLink v-if="kind === 'dashboards' && state.canCreateDashboard" class="p-primary" to="/analytics/dashboards/new">{{ t('analytics.newDashboard') }}</RouterLink>
    </div>
    <form class="analytics-filters" @submit.prevent="state.load()">
      <label>{{ t('analytics.folder') }}
        <select :aria-label="t('analytics.folder')" v-model="state.folder" @change="state.load()">
          <option value="">{{ t('analytics.all') }}</option>
          <option value="Private">{{ t('analytics.private') }}</option>
          <option value="Public">{{ t('analytics.public') }}</option>
        </select>
      </label>
      <label>{{ t('analytics.search') }}<input v-model="state.query" type="search" /></label>
      <button type="submit">{{ t('analytics.search') }}</button>
    </form>
    <p v-if="state.error" role="alert"><ErrorText :code="state.error" />
      <button @click="state.load()">{{ t('app.retry') }}</button>
    </p>
    <LoadingSpinner v-if="state.loading" />
    <div v-else-if="state.rows.length" class="p-table-wrap">
      <table>
        <caption>{{ t(`analytics.${kind}`) }}</caption>
        <thead><tr><th scope="col">{{ t('analytics.name') }}</th><th scope="col">{{ t('analytics.folder') }}</th><th scope="col">{{ t('analytics.modified') }}</th><th scope="col">{{ t('analytics.actions') }}</th></tr></thead>
        <tbody><tr v-for="row in state.rows" :key="row.id">
          <td><RouterLink :to="`/analytics/${kind}/${encodeURIComponent(row.id)}`"><bdi>{{ row.label }}</bdi></RouterLink></td>
          <td>{{ t(row.folder === 'Private' ? 'analytics.private' : 'analytics.public') }}</td>
          <td><bdi>{{ formatMeasure(row.lastModifiedDate, 'datetime', locale()) }}</bdi></td>
          <td><RouterLink v-if="row.canEdit" :to="`/analytics/${kind}/${encodeURIComponent(row.id)}/edit`">{{ t('analytics.edit') }}</RouterLink></td>
        </tr></tbody>
      </table>
    </div>
    <p v-else-if="!state.loading && !state.error" role="status">{{ t('analytics.empty') }}</p>
  </section>
</template>
<style scoped>
.analytics-filters { display: flex; flex-wrap: wrap; gap: .75rem; align-items: end; margin-block: 1rem; }
.analytics-filters label { display: grid; gap: .3rem; }
.analytics-filters input { margin: 0; }
th, td { text-align: start; }
</style>
