<script setup lang="ts">
import { computed, ref, watch, onBeforeUnmount } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { onModalClosed } from '../app/route-modal.ts';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import RequestError from '../app/RequestError.vue';
import { t } from '../i18n';
import { workflowApi } from './workflow-rules-api.ts';
import { loadRow, runs, w, workflowFailure } from './workflow-rule-state.ts';

const route = useRoute(), router = useRouter();
const object = computed(() => typeof route.query.object === 'string' ? route.query.object : '');
const rows = ref<Awaited<ReturnType<typeof loadRow>>[]>([]);
const objects = ref<string[]>([]);
const loading = ref(false), error = ref('');
let version = 0;
async function load(refresh = false) {
  const token = ++version;
  loading.value = true; error.value = '';
  if (!refresh) rows.value = [];
  try {
    const [list, all] = await Promise.all([workflowApi.list(object.value), object.value ? workflowApi.list() : null]);
    const result = await Promise.all(list.map(loadRow));
    if (token !== version) return;
    rows.value = result;
    objects.value = [...new Set([...(all ?? list).map(r => r.object), object.value].filter(Boolean))].sort();
  } catch (e) {
    if (token === version) { error.value = workflowFailure(e); rows.value = []; }
  } finally { if (token === version) loading.value = false; }
}
watch(object, () => load(), { immediate: true });
onModalClosed(() => { void load(true); });
onBeforeUnmount(() => { version++; });
function filter(event: Event) {
  void router.push({ path: '/setup/workflow-rules', query: { object: (event.target as HTMLSelectElement).value || undefined } });
}
</script>
<template>
  <section :aria-busy="loading">
    <nav :aria-label="t('setup.breadcrumb')"><RouterLink to="/setup">{{ t('setup.title') }}</RouterLink> › {{ w('title') }}</nav>
    <h1 tabindex="-1">{{ w('title') }}</h1>
    <label for="workflow-object">{{ t('setup.object') }}</label>
    <select id="workflow-object" :value="object" @change="filter"><option value="">{{ w('all') }}</option>
      <option v-for="name in objects" :key="name" :value="name">{{ name }}</option></select>
    <p v-if="error" role="alert"><RequestError :code="error" bare /> <button @click="load()">{{ t('app.retry') }}</button></p>
    <LoadingSpinner v-if="loading && !rows.length" />
    <div v-if="rows.length" class="p-table-wrap"><table>
      <caption>{{ w('title') }}</caption><thead><tr><th scope="col">{{ t('setup.assignmentRules.name') }}</th>
        <th scope="col">{{ t('setup.object') }}</th><th scope="col">{{ t('setup.assignmentRules.active') }}</th><th scope="col">{{ w('runs') }}</th></tr></thead>
      <tbody><tr v-for="row in rows" :key="row.summary.id"><th scope="row">
        <RouterLink :to="{ path: '/setup/workflow-rules/' + encodeURIComponent(row.summary.id), query: route.query }"><bdi>{{ row.summary.name }}</bdi></RouterLink></th>
        <td><bdi>{{ row.summary.object }}</bdi></td><td>{{ t(row.summary.active ? 'setup.yes' : 'setup.no') }}</td><td><bdi>{{ runs(row) }}</bdi></td></tr></tbody>
    </table></div>
    <LoadingSpinner v-if="loading && rows.length" inline />
    <p v-if="!loading && !error && !rows.length" role="status">{{ w('empty') }}</p>
  </section>
</template>
<style scoped>th, td { text-align: start; }</style>
