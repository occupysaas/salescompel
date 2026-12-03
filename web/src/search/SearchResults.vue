<script setup lang="ts">
import { reactive, watch, onBeforeUnmount } from 'vue';
import { useI18n } from 'vue-i18n';
import { SearchState, recordPath } from './search-state';
const props = defineProps<{ q: string }>();
const { t } = useI18n();
const state = reactive(new SearchState());
watch(() => props.q, q => { void state.search(q); }, { immediate: true });
onBeforeUnmount(() => state.cancel());
</script>
<template>
  <div class="search-results">
    <h1>{{ t('search.results', { q }) }}</h1>
    <p v-if="state.message" role="status">{{ t(state.message) }}</p>
    <p v-else-if="state.loading" role="status">{{ t('search.loading') }}</p>
    <p v-else-if="!state.rows.length">{{ t('search.empty') }}</p>
    <section v-for="object in state.objects" :key="object.name" :aria-labelledby="`search-${object.name}`">
      <h2 :id="`search-${object.name}`">{{ object.label }}</h2>
      <ul>
        <li v-for="row in state.rows.filter(r => r.attributes.type === object.name)" :key="row.Id">
          <RouterLink :to="recordPath(row)">{{ row.Name ?? row.Id }}</RouterLink>
          <span>{{ state.secondary(row) }}</span>
        </li>
      </ul>
      <button v-if="state.rows.filter(r => r.attributes.type === object.name).length >= (state.limits[object.name] ?? 25)"
        :disabled="state.loading" @click="state.more(object.name)">{{ t('search.more', { object: object.label }) }}</button>
    </section>
  </div>
</template>
<style scoped>
.search-results { padding-block: 1rem; padding-inline: 1rem; }
section { margin-block: 1.5rem; }
li span { margin-inline-start: 1rem; }
</style>
