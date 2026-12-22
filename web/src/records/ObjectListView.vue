<script setup lang="ts">
import PersonIndicator from './PersonIndicator.vue';
import ErrorText from '../app/ErrorText.vue';
import { computed, nextTick, reactive, ref, watch } from 'vue';
import type { RecordData } from '../api.ts';
import { useRoute, useRouter } from 'vue-router';
import ListViewPicker from './ListViewPicker.vue';
import ListViewEditor from './ListViewEditor.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import { loadMore } from '../app/load-more-focus.ts';
import { canEditView, editorView } from './list-view-state.ts';
import type { ListView } from './list-views.ts';
import { valueDirection } from './direction.ts';
import { t } from '../i18n';
import { cell, type ObjectListState } from './list-state.ts';
import { layers, pageRoute } from '../app/route-modal.ts';
import ListEmailDialog from './ListEmailDialog.vue';
import { ListSelection, LIST_EMAIL_MAX } from './list-selection.ts';
import { emailAllowed, loadEmailSettings } from './email-state.ts';
const props = defineProps<{ state: Pick<ObjectListState, keyof ObjectListState> }>();
const emit = defineEmits<{ editorCancel: []; editorSaved: [id?: string] }>();
const route = useRoute(), router = useRouter();
// The editor's address is the list page's own query, even while a record modal is open over it.
const listRoute = computed(() => (layers.value ? pageRoute.value : route));
const address = computed(() => {
  const value = listRoute.value.query.viewEditor;
  return typeof value === 'string' && value ? value : '';
});
const editing = ref<ListView | null>(null);
const editor = ref<InstanceType<typeof ListViewEditor>>();
const toolbar = ref<HTMLElement>();
const ready = computed(() => !props.state.loading && !!props.state.description);
// docs/ui-ux.md, "Loading": with no rows on screen the spinner is the list. With rows on screen ("Load
// more", or a refresh after a modal closes) they stay and the spinner takes the Load more button's place,
// so focus can return to the row that opened the modal and the scroll position holds.
const replacing = computed(() => props.state.loading && !props.state.rows.length);
const listRoot = ref<HTMLElement>();
const more = () => loadMore(listRoot.value, { items: 'tbody tr', button: '[data-load-more]' }, () => props.state.more());
function newView(): ListView {
  const state = props.state;
  return {
    id: '', developerName: '', label: '', visibility: 'Private', builtin: null, ownedByMe: true,
    filterScope: 'Everything', filters: [], columns: state.columns.length ? state.columns.map(f => f.name) : ['Id'],
    sortField: state.views.selected?.sortField ?? state.columns.find(f => f.sortable !== false)?.name ?? 'Id',
    sortDirection: state.views.selected?.sortDirection ?? 'ASC',
  };
}
async function withoutEditor(method: 'push' | 'replace'): Promise<void> {
  const { viewEditor: _, ...query } = listRoute.value.query;
  await router[method]({ path: listRoute.value.path, query, hash: listRoute.value.hash });
}
// Closes the editor: back when the entry before it is this page without the editor, else replace.
async function closeEditor(): Promise<void> {
  const { viewEditor: _, ...query } = listRoute.value.query;
  const target = router.resolve({ path: listRoute.value.path, query, hash: listRoute.value.hash }).fullPath;
  if ((window.history.state as { back?: unknown } | null)?.back !== target) return withoutEditor('replace');
  await new Promise<void>(done => {
    const stop = router.afterEach(() => { stop(); done(); });
    router.back();
  });
}
watch([address, ready], async ([id, loaded]) => {
  if (!id) { editing.value = null; return; }
  if (!loaded || (editing.value && (editing.value.id || 'new') === id)) return;
  const state = props.state;
  if (id === 'new') {
    if (state.views.supported) editing.value = newView(); else void withoutEditor('replace');
    return;
  }
  const view = state.views.items.find(v => v.id === id);
  if (!view || !canEditView(view)) { void withoutEditor('replace'); return; }
  if (state.views.selected?.id !== id) await state.selectView(id);
  if (address.value === id && state.views.selected?.id === id) editing.value = editorView(state);
}, { immediate: true });
watch(() => props.state.object, () => { editing.value = null; });
function open(create: boolean) {
  const id = create ? 'new' : props.state.views.selected?.id;
  if (id) void router.push({ path: listRoute.value.path, query: { ...listRoute.value.query, viewEditor: id }, hash: listRoute.value.hash });
}
// List email (Plan 80, D80-16): Contact and Lead rows can be chosen when this user may send email. The choice
// stays while more rows load or the sort changes, and is cleared when the object or the view changes.
const selecting = ref(false), limited = ref(false);
const selection = reactive(new ListSelection());
const mailer = ref<InstanceType<typeof ListEmailDialog>>();
watch(() => props.state.object, async object => {
  selecting.value = false;
  if (object !== 'Contact' && object !== 'Lead') return;
  try {
    const allowed = emailAllowed(await loadEmailSettings());
    if (props.state.object === object) selecting.value = allowed;
  } catch { /* without the settings, no selection */ }
}, { immediate: true });
watch(() => `${props.state.object}\n${props.state.views.selected?.id ?? ''}`, () => { selection.clear(); limited.value = false; });
const rowId = (row: RecordData) => String(row.Id ?? '');
const loadedIds = computed(() => props.state.rows.map(rowId).filter(Boolean));
const chosenLoaded = computed(() => loadedIds.value.filter(id => selection.has(id)).length);
const allLoadedChosen = computed(() => !!loadedIds.value.length && chosenLoaded.value === loadedIds.value.length);
const someLoadedChosen = computed(() => chosenLoaded.value > 0 && chosenLoaded.value < loadedIds.value.length);
// The note that a choice hit the limit stays only while the choice is at the limit.
watch(() => selection.count, count => { if (count < selection.max) limited.value = false; });
function rowName(row: RecordData): string {
  const first = props.state.columns[0];
  const text = first ? cell(props.state.object, row, first).text : '';
  return `\u2068${text && text !== '—' ? text : rowId(row)}\u2069`;
}
function toggleLoaded(event: Event) {
  const box = event.target as HTMLInputElement;
  if (box.checked) limited.value = selection.selectAll(loadedIds.value) > 0;
  else { selection.unselectAll(loadedIds.value); limited.value = false; }
  // At the limit a click adds nothing, so Vue sees no change to patch while the browser already shows the box
  // checked: the box gets its real state back here.
  box.checked = allLoadedChosen.value;
  box.indeterminate = someLoadedChosen.value;
}
function focusToolbar() {
  void nextTick(() => toolbar.value?.querySelector<HTMLButtonElement>('button')?.focus());
}
defineExpose({
  closeEditor, focusToolbar,
  dirty: computed(() => !!editing.value && !!editor.value?.dirty),
  requestClose: async () => (await editor.value?.requestClose()) ?? true,
});
</script>
<template>
  <section ref="listRoot" :aria-busy="state.loading">
    <div class="p-title">
      <h1 tabindex="-1"><bdi>{{ state.description?.labelPlural ?? state.object }}</bdi></h1>
      <RouterLink v-if="state.description?.createable" class="p-primary" :to="`/o/${encodeURIComponent(state.object)}/new`">{{ t('action.new') }}</RouterLink>
    </div>
    <div v-if="state.views.supported" ref="toolbar" class="list-view-toolbar">
      <ListViewPicker :views="state.views.items" :selected="state.views.selected?.id ?? ''" :disabled="state.loading" @select="state.selectView($event)" />
      <button :disabled="state.loading" @click="open(true)">{{ t('listView.create') }}</button>
      <button :disabled="state.loading || !canEditView(state.views.selected)" @click="open(false)">{{ t(state.views.selected?.builtin ? 'listView.editColumns' : 'listView.edit') }}</button>
    </div>
    <div v-if="selecting" class="list-selection" data-list-selection>
      <p role="status" aria-atomic="true">{{ t('listEmail.selected', { count: selection.count, max: LIST_EMAIL_MAX }) }}</p>
      <button type="button" :aria-disabled="!selection.count" @click="selection.count && mailer?.open()">{{ t('listEmail.send') }}</button>
      <RouterLink to="/list-emails">{{ t('listEmail.history') }}</RouterLink>
      <p role="status" data-limit>{{ limited ? t('listEmail.limitReached', { max: LIST_EMAIL_MAX }) : '' }}</p>
      <ListEmailDialog ref="mailer" :object="state.object" :ids="selection.ids" @sent="selection.clear(); limited = false" />
    </div>
    <ListViewEditor v-if="editing" ref="editor" :key="`${state.object}:${editing.id}`" :object="state.object" :view="editing" :fields="state.description?.fields ?? []" @saved="emit('editorSaved', $event)" @cancel="emit('editorCancel')" />
    <p v-if="state.error" class="p-error" role="alert"><ErrorText :code="state.error" />
      <button :disabled="state.loading" @click="state.hasMore ? more() : state.open(state.object)">{{ t('app.retry') }}</button>
    </p>
    <LoadingSpinner v-if="replacing" />
    <div v-else-if="state.rows.length" class="p-table-wrap">
      <table>
        <caption>{{ state.description?.labelPlural ?? state.object }}</caption>
        <thead><tr>
          <th v-if="selecting" scope="col"><input type="checkbox" :aria-label="t('listEmail.selectLoaded')" :checked="allLoadedChosen"
            :indeterminate="someLoadedChosen" @change="toggleLoaded" /></th>
          <th v-for="column in state.columns" :key="column.name" scope="col" :aria-sort="state.isRecent || column.sortable === false ? undefined : state.sort === column.name ? (state.direction === 'ASC' ? 'ascending' : 'descending') : 'none'">
            <button v-if="!state.isRecent && column.sortable !== false" @click="state.sortBy(column.name)"><bdi>{{ column.label ?? column.name }}</bdi></button>
            <bdi v-else>{{ column.label ?? column.name }}</bdi>
          </th>
        </tr></thead>
        <tbody><tr v-for="row in state.rows" :key="String(row.Id)">
          <td v-if="selecting"><input type="checkbox" :aria-label="t('listEmail.selectRow', { name: rowName(row) })" :checked="selection.has(rowId(row))"
            :disabled="!selection.has(rowId(row)) && selection.full" @change="selection.toggle(rowId(row))" /></td>
          <td v-for="column in state.columns" :key="column.name">
            <RouterLink v-if="cell(state.object, row, column).to" :to="cell(state.object, row, column).to!"><bdi>{{ cell(state.object, row, column).text }}</bdi></RouterLink>
            <bdi v-else :dir="valueDirection(column)">{{ cell(state.object, row, column).text }}</bdi>
            <PersonIndicator v-if="cell(state.object, row, column).person" />
          </td>
        </tr></tbody>
      </table>
    </div>
    <p v-else-if="!state.loading && !state.error" role="status">{{ t('list.empty') }}</p>
    <p role="status" aria-atomic="true" class="p-sr-only">{{ !state.loading && !state.error ? t('a11y.rowsLoaded', { count: state.rows.length }) : '' }}</p>
    <p role="status" aria-atomic="true" class="p-sr-only">{{ state.sort && !state.isRecent ? t('a11y.sorted', { field: state.columns.find(c => c.name === state.sort)?.label ?? state.sort, direction: t(state.direction === 'ASC' ? 'a11y.ascending' : 'a11y.descending') }) : '' }}</p>
    <LoadingSpinner v-if="state.loading && state.rows.length" inline />
    <button v-else-if="state.hasMore" data-load-more :disabled="state.loading" @click="more()">{{ t('list.loadMore') }}</button>
  </section>
</template>

<style scoped>
.list-view-toolbar { display: flex; flex-wrap: wrap; gap: .75rem; align-items: end; margin-block: 1rem; }
.list-view-toolbar label { display: grid; gap: .3rem; }
.list-selection { display: flex; flex-wrap: wrap; gap: .75rem; align-items: center; margin-block: .5rem; }
.list-selection p { margin: 0; }
</style>
