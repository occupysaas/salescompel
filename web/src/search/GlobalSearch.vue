<script setup lang="ts">
import { reactive, onBeforeUnmount, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { useI18n } from 'vue-i18n';
import { SearchState, recordPath } from './search-state';
const { t } = useI18n();
const props = defineProps<{ state?: SearchState }>();
const state = reactive(props.state ?? new SearchState());
const router = useRouter(), route = useRoute();
function focusout(event: FocusEvent) {
  if (!(event.currentTarget as HTMLElement).contains(event.relatedTarget as Node | null)) state.close();
}
function key(event: KeyboardEvent) {
  if (!['ArrowDown', 'ArrowUp', 'Enter', 'Escape'].includes(event.key)) return;
  event.preventDefault();
  const path = state.key(event.key);
  if (path) void router.push(path);
}
watch(() => route.fullPath, () => state.close());
onBeforeUnmount(() => state.cancel());
</script>
<template>
  <div class="global-search" @focusout="focusout">
    <input role="combobox" :aria-label="t('search.label')" :placeholder="t('search.label')"
      aria-autocomplete="list" :aria-expanded="state.expanded" aria-controls="global-search-options"
      :aria-activedescendant="state.activeId" :value="state.text" @focus="state.focus()"
      @input="state.input(($event.target as HTMLInputElement).value)" @keydown="key" />
    <div v-if="state.expanded" class="search-popup">
      <p v-if="!state.text.trim()">{{ t('search.recent') }}</p>
      <p v-if="state.message" role="status">{{ t(state.message) }}</p>
      <p v-else-if="state.loading" role="status">{{ t('search.loading') }}</p>
      <p v-else-if="!state.rows.length" role="status">{{ t('search.empty') }}</p>
      <ul id="global-search-options" role="listbox" :aria-label="t('search.label')">
        <li v-for="(row, index) in state.rows" :id="`global-search-option-${index}`" :key="`${row.attributes.type}-${row.Id}`"
          role="option" :aria-selected="state.active === index" @pointermove="state.active = index"
          @mousedown.prevent @click="router.push(recordPath(row)); state.close()">
          <span>{{ state.objects.find(o => o.name === row.attributes.type)?.label ?? row.attributes.type }}</span>
          <strong>{{ row.Name ?? row.Id }}</strong> <span>{{ state.secondary(row) }}</span>
        </li>
      </ul>
      <RouterLink v-if="state.valid" :to="{ path: '/search', query: { q: state.text } }" @click="state.close()">{{ t('search.showAll', { q: state.text }) }}</RouterLink>
    </div>
  </div>
</template>
<style scoped>
.global-search { position: relative; flex: 1; min-inline-size: 10rem; max-inline-size: 32rem; }
input { inline-size: 100%; color: var(--p-ink); background: var(--p-bg); }
.search-popup { position: absolute; inset-block-start: 100%; inset-inline: 0; z-index: 20; padding-block: .75rem; padding-inline: 1rem; background: var(--p-bg); color: var(--p-ink, CanvasText); border: 1px solid; max-block-size: 65vh; overflow: auto; }
ul { list-style: none; padding-inline-start: 0; }
li { padding-block: .5rem; cursor: pointer; }
li[aria-selected="true"] { outline: 2px solid currentColor; }
li span, li strong { display: block; }
</style>

