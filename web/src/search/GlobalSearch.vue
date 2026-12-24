<script setup lang="ts">
import { computed, reactive, onBeforeUnmount, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { useI18n } from 'vue-i18n';
import { SearchState, recordPath, handleSearchKey, searchableTypes } from './search-state';
import { objects } from '../app/catalog';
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
const types = computed(() => searchableTypes(objects.value));
// A type the user can't search counts as All (SearchState), so the drop-down says All too.
const type = computed(() => types.value.some(o => o.name === state.type) ? state.type : '');
function chooseType(event: Event) {
  state.setType((event.target as HTMLSelectElement).value);
  // On the results page a new type searches again for the text on the page.
  if (route.path === '/search') void router.push({ path: '/search', query: { q: route.query.q, ...(state.type ? { type: state.type } : {}) } });
}
// The results page's address holds its type, so a link or a reload shows it here.
watch(() => [route.path, route.query.type] as const, ([path, value]) => {
  if (path === '/search') state.type = typeof value === 'string' ? value : '';
}, { immediate: true });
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
    <select :aria-label="t('search.type')" :value="type" @change="chooseType" @keydown.esc="state.expanded && (state.close(), $event.stopPropagation())">
      <option value="">{{ t('search.all') }}</option>
      <option v-for="o in types" :key="o.name" :value="o.name">{{ o.labelPlural }}</option>
    </select>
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
      <RouterLink v-if="state.valid" :to="{ path: '/search', query: state.query }" @click="state.close()">{{ t('search.showAll', { q: state.text }) }}</RouterLink>
    </div>
  </div>
</template>
<style scoped>
.global-search { position: relative; display: flex; flex: 1; min-inline-size: 10rem; max-inline-size: 27rem; }
.search-status { position: absolute; inline-size: 1px; block-size: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
select, input { block-size: 38px; margin: 0; padding-block: 0; color: var(--p-ink); background: var(--p-bg); border: 1px solid var(--p-hair); }
select { flex: none; min-block-size: 0; max-inline-size: 9rem; padding-inline: .75rem .25rem; border-inline-end: 0; cursor: pointer; }
input { flex: 1; min-inline-size: 0; }
select:focus-visible, input:focus-visible { z-index: 1; }
/* Below the brand and the menu button, in a row of its own. */
@media (max-width: 720px) { .global-search { order: 2; flex-basis: 100%; max-inline-size: none; } }
.search-popup { position: absolute; inset-block-start: 100%; inset-inline: 0; z-index: 20; padding-block: .75rem; padding-inline: 1rem; background: var(--p-bg); color: var(--p-ink, CanvasText); border: 1px solid; max-block-size: 65vh; overflow: auto; }
ul { list-style: none; padding-inline-start: 0; }
li { padding-block: .5rem; cursor: pointer; }
li[aria-selected="true"] { outline: 2px solid currentColor; }
li span, li strong { display: block; }
</style>

