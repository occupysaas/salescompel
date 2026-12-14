<script setup lang="ts">
import { computed, reactive, onBeforeUnmount, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { useI18n } from 'vue-i18n';
import { SearchState, recordPath, handleSearchKey } from './search-state';
import { limitMessage } from '../records/errors.ts';
import LoadingSpinner from '../app/LoadingSpinner.vue';
const { t } = useI18n();
const props = defineProps<{ state?: SearchState }>();
const state = reactive(props.state ?? new SearchState());
const router = useRouter(), route = useRoute();
function focusout(event: FocusEvent) {
  if (!(event.currentTarget as HTMLElement).contains(event.relatedTarget as Node | null)) state.close();
}
function key(event: KeyboardEvent) {
  const path = handleSearchKey(event, state);
  if (path) void router.push(path);
}
const statusMessage = computed(() => {
  if (!state.expanded) return '';
  const limit = limitMessage(state.message);
  if (limit) return t(limit.key, limit.values);
  if (state.message) return t(state.message);
  // The always-present live region announces the search; the popup's spinner is only the picture.
  if (state.loading) return t('state.loading');
  return state.rows.length ? '' : t('search.empty');
});
watch(() => route.fullPath, () => state.close());
onBeforeUnmount(() => state.cancel());
</script>
<template>
  <div class="global-search" @focusout="focusout">
    <input role="combobox" :aria-label="t('search.label')" :placeholder="t('search.label')"
      aria-autocomplete="list" :aria-expanded="state.expanded" aria-controls="global-search-options"
      :aria-activedescendant="state.activeId" :value="state.text" @focus="state.focus()"
      @input="state.input(($event.target as HTMLInputElement).value)" @keydown="key" />
    <p class="search-status" role="status">{{ statusMessage }}</p>
    <div v-if="state.expanded" class="search-popup">
      <p v-if="!state.text.trim()">{{ t('search.recent') }}</p>
      <LoadingSpinner v-if="state.loading && !state.message" inline quiet />
      <p v-else-if="statusMessage">{{ statusMessage }}</p>
      <ul id="global-search-options" role="listbox" :aria-label="t('search.label')" :aria-busy="state.loading">
        <li v-for="(row, index) in state.rows" :id="`global-search-option-${index}`" :key="`${row.attributes.type}-${row.Id}`"
          role="option" :aria-selected="state.active === index" @pointermove="state.active = index"
          @mousedown.prevent @click="router.push(recordPath(row)); state.close()">
          <span>{{ state.objects.find(o => o.name === row.attributes.type)?.label ?? row.attributes.type }}</span>
          <strong>{{ row.Name ?? row.Id }}</strong> <span v-if="state.secondary(row)">{{ state.secondary(row) }}</span>
        </li>
      </ul>
      <RouterLink v-if="state.valid" :to="{ path: '/search', query: { q: state.text } }" @click="state.close()">{{ t('search.showAll', { q: state.text }) }}</RouterLink>
    </div>
  </div>
</template>
<style scoped>
.global-search { position: relative; flex: 1; min-inline-size: 10rem; max-inline-size: 32rem; }
.search-status { position: absolute; inline-size: 1px; block-size: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
input { inline-size: 100%; color: var(--p-ink); background: var(--p-bg); }
.search-popup { position: absolute; inset-block-start: 100%; inset-inline: 0; z-index: 20; padding-block: .75rem; padding-inline: 1rem; background: var(--p-bg); color: var(--p-ink, CanvasText); border: 1px solid; max-block-size: 65vh; overflow: auto; }
ul { list-style: none; padding-inline-start: 0; }
li { padding-block: .5rem; cursor: pointer; }
li[aria-selected="true"] { outline: 2px solid currentColor; }
li span, li strong { display: block; }
</style>

