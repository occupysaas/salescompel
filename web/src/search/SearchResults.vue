<script setup lang="ts">
import { reactive, ref, computed, watch, onBeforeUnmount } from 'vue';
import { useI18n } from 'vue-i18n';
import { SearchState, recordPath } from './search-state';
import RequestError from '../app/RequestError.vue';
import { limitMessage } from '../records/errors.ts';
import { onModalClosed } from '../app/route-modal';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import { loadMore } from '../app/load-more-focus.ts';
const props = defineProps<{ q: string }>();
const { t } = useI18n();
const state = reactive(new SearchState());
// "Show more" keeps the results on screen and puts the spinner where its button was.
const moreFor = ref('');
watch(() => props.q, q => { moreFor.value = ''; void state.search(q); }, { immediate: true });
// A closed modal may have changed records: search again without clearing the results first.
onModalClosed(() => { moreFor.value = ''; void state.refresh(); });
onBeforeUnmount(() => state.cancel());
const root = ref<HTMLElement>();
async function more(object: string) {
  moreFor.value = object;
  const group = `[aria-labelledby="search-${object}"]`;
  await loadMore(root.value, { items: `${group} li`, button: `${group} [data-load-more]` }, async () => {
    try { await state.more(object); } finally { moreFor.value = ''; }
  });
}
// With no results on screen the spinner replaces them. A refresh after a modal closes keeps them,
// with the spinner after them, so focus can return to the link that opened the modal.
const replacing = computed(() => state.loading && !moreFor.value && !state.rows.length);
const refreshing = computed(() => state.loading && !moreFor.value && !!state.rows.length);
</script>
<template>
  <div ref="root" class="search-results" :aria-busy="state.loading">
    <h1 tabindex="-1">{{ t('search.results', { q }) }}</h1>
    <p v-if="state.message" role="status"><RequestError v-if="limitMessage(state.message)" :code="state.message" /><template v-else>{{ t(state.message) }}</template></p>
    <LoadingSpinner v-else-if="replacing" />
    <p v-else-if="!state.rows.length">{{ t('search.empty') }}</p>
    <section v-for="group in state.groups" :key="group.object.name" :aria-labelledby="`search-${group.object.name}`">
      <h2 :id="`search-${group.object.name}`">{{ group.object.label }}</h2>
      <ul>
        <li v-for="row in group.rows" :key="row.Id">
          <RouterLink :to="recordPath(row)">{{ row.Name ?? row.Id }}</RouterLink>
          <span v-if="state.secondary(row)">{{ state.secondary(row) }}</span>
        </li>
      </ul>
      <LoadingSpinner v-if="state.loading && moreFor === group.object.name" inline />
      <button v-else-if="group.rows.length >= (state.limits[group.object.name] ?? 25)"
        data-load-more :disabled="state.loading" @click="more(group.object.name)">{{ t('search.more', { object: group.object.label }) }}</button>
    </section>
    <LoadingSpinner v-if="refreshing" inline />
  </div>
</template>
<style scoped>
.search-results { padding-block: 1rem; padding-inline: 1rem; }
section { margin-block: 1.5rem; }
li span { margin-inline-start: 1rem; }
</style>
