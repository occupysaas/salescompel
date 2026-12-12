<script setup lang="ts">
import { reactive, watch, onBeforeUnmount } from 'vue';
import { useI18n } from 'vue-i18n';
import { SearchState, recordPath } from './search-state';
import RequestError from '../app/RequestError.vue';
import { limitMessage } from '../records/errors.ts';
import { onModalClosed } from '../app/route-modal';
const props = defineProps<{ q: string }>();
const { t } = useI18n();
const state = reactive(new SearchState());
watch(() => props.q, q => { void state.search(q); }, { immediate: true });
// A closed modal may have changed records: search again without clearing the results first.
onModalClosed(() => { void state.refresh(); });
onBeforeUnmount(() => state.cancel());
</script>
<template>
  <div class="search-results">
    <h1>{{ t('search.results', { q }) }}</h1>
    <p v-if="state.message" role="status"><RequestError v-if="limitMessage(state.message)" :code="state.message" /><template v-else>{{ t(state.message) }}</template></p>
    <p v-else-if="state.loading" role="status">{{ t('search.loading') }}</p>
    <p v-else-if="!state.rows.length">{{ t('search.empty') }}</p>
    <section v-for="group in state.groups" :key="group.object.name" :aria-labelledby="`search-${group.object.name}`">
      <h2 :id="`search-${group.object.name}`">{{ group.object.label }}</h2>
      <ul>
        <li v-for="row in group.rows" :key="row.Id">
          <RouterLink :to="recordPath(row)">{{ row.Name ?? row.Id }}</RouterLink>
          <span v-if="state.secondary(row)">{{ state.secondary(row) }}</span>
        </li>
      </ul>
      <button v-if="group.rows.length >= (state.limits[group.object.name] ?? 25)"
        :disabled="state.loading" @click="state.more(group.object.name)">{{ t('search.more', { object: group.object.label }) }}</button>
    </section>
  </div>
</template>
<style scoped>
.search-results { padding-block: 1rem; padding-inline: 1rem; }
section { margin-block: 1.5rem; }
li span { margin-inline-start: 1rem; }
</style>
