<script setup lang="ts">
// List workflow rules and their execution status for the selected object.
import { computed, ref, onBeforeUnmount } from 'vue';
import { useRouter } from 'vue-router';
import { onModalClosed } from '../app/route-modal.ts';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import RequestError from '../app/RequestError.vue';
import { t } from '../i18n';
import { workflowApi, type RuleSummary } from './workflow-rules-api.ts';
import { runs, workflowLabel, workflowFailure } from './workflow-rule-state.ts';

const props = defineProps<{ object: string }>();
const router = useRouter();
const list = ref<RuleSummary[]>([]);
const rows = computed(() => list.value.filter(row => !props.object || row.object.toLowerCase() === props.object.toLowerCase()));
const objects = computed(() => [...new Set([...list.value.map(row => row.object), props.object].filter(Boolean))].sort());
const loading = ref(false), error = ref('');
let version = 0;
async function load(refresh = false) {
  const token = ++version;
  loading.value = true; error.value = '';
  if (!refresh) list.value = [];
  try {
    const result = await workflowApi.list();
    if (token === version) list.value = result;
  } catch (e) {
    if (token === version) { error.value = workflowFailure(e); list.value = []; }
  } finally { if (token === version) loading.value = false; }
}
void load();
onModalClosed(() => { void load(true); });
onBeforeUnmount(() => { version++; });
function filter(event: Event) {
  void router.push({ path: '/setup/workflow-rules', query: { object: (event.target as HTMLSelectElement).value || undefined } });
}
</script>
<template>
  <section :aria-busy="loading">
    <nav :aria-label="t('setup.breadcrumb')"><RouterLink to="/setup">{{ t('setup.title') }}</RouterLink> › {{ workflowLabel('title') }}</nav>
    <h1 tabindex="-1">{{ workflowLabel('title') }}</h1>
    <label for="workflow-object">{{ t('setup.object') }}</label>
    <select id="workflow-object" :value="object" @change="filter"><option value="">{{ workflowLabel('all') }}</option>
      <option v-for="name in objects" :key="name" :value="name">{{ name }}</option></select>
    <p v-if="error" class="p-error" role="alert"><RequestError :code="error" bare /> <button @click="load()">{{ t('app.retry') }}</button></p>
    <LoadingSpinner v-if="loading && !rows.length" />
    <div v-if="rows.length" class="p-table-wrap"><table>
      <caption>{{ workflowLabel('title') }}</caption><thead><tr><th scope="col">{{ t('setup.assignmentRules.name') }}</th>
        <th scope="col">{{ t('setup.object') }}</th><th scope="col">{{ t('setup.assignmentRules.active') }}</th><th scope="col">{{ workflowLabel('runs') }}</th></tr></thead>
      <tbody><tr v-for="row in rows" :key="row.id"><th scope="row">
        <RouterLink :to="{ path: '/setup/workflow-rules/' + encodeURIComponent(row.id), query: { object: object || undefined } }"><bdi>{{ row.name }}</bdi></RouterLink></th>
        <td><bdi>{{ row.object }}</bdi></td><td>{{ t(row.active ? 'setup.yes' : 'setup.no') }}</td><td><bdi>{{ runs(row) }}</bdi></td></tr></tbody>
    </table></div>
    <LoadingSpinner v-if="loading && rows.length" inline />
    <p v-if="!loading && !error && !rows.length" role="status">{{ workflowLabel('empty') }}</p>
  </section>
</template>
<style scoped>th, td { text-align: start; }</style>
