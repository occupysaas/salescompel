<script setup lang="ts">
import { nextTick, ref, watch } from 'vue';
import ListViewPicker from './ListViewPicker.vue';
import ListViewEditor from './ListViewEditor.vue';
import { canEditView, editorView } from './list-view-state.ts';
import type { ListView } from './list-views.ts';
import { valueDirection } from './direction.ts';
import { t } from '../i18n';
import { cell, type ObjectListState } from './list-state.ts';
const props = defineProps<{ state: Pick<ObjectListState, keyof ObjectListState> }>();
const editing = ref<ListView | null>(null);
const toolbar = ref<HTMLElement>();
watch(() => props.state.object, () => { editing.value = null; });
function edit(create: boolean) {
  const state = props.state;
  editing.value = create ? {
    id: '', developerName: '', label: '', visibility: 'Private', builtin: null, ownedByMe: true,
    filterScope: 'Everything', filters: [], columns: state.columns.length ? state.columns.map(f => f.name) : ['Id'],
    sortField: state.views.selected?.sortField ?? state.columns.find(f => f.sortable !== false)?.name ?? 'Id',
    sortDirection: state.views.selected?.sortDirection ?? 'ASC',
  } : canEditView(state.views.selected) ? editorView(state) : null;
}
function closeEditor() {
  editing.value = null;
  void nextTick(() => toolbar.value?.querySelector<HTMLButtonElement>('button')?.focus());
}
async function saved(id?: string) {
  editing.value = null;
  await props.state.reloadViews(id);
  await nextTick();
  toolbar.value?.querySelector<HTMLButtonElement>('button')?.focus();
}
</script>
<template>
  <section :aria-busy="state.loading">
    <div class="p-title">
      <h1 tabindex="-1"><bdi>{{ state.description?.labelPlural ?? state.object }}</bdi></h1>
      <RouterLink v-if="state.description?.createable" class="p-primary" :to="`/o/${encodeURIComponent(state.object)}/new`">{{ t('action.new') }}</RouterLink>
    </div>
    <div v-if="state.views.supported" ref="toolbar" class="list-view-toolbar">
      <ListViewPicker :views="state.views.items" :selected="state.views.selected?.id ?? ''" :disabled="state.loading || !!editing" @select="state.selectView($event)" />
      <button :disabled="state.loading || !!editing" @click="edit(true)">{{ t('listView.create') }}</button>
      <button :disabled="state.loading || !canEditView(state.views.selected) || !!editing" @click="edit(false)">{{ t(state.views.selected?.builtin ? 'listView.editColumns' : 'listView.edit') }}</button>
    </div>
    <ListViewEditor v-if="editing" :key="`${state.object}:${editing.id}`" :object="state.object" :view="editing" :fields="state.description?.fields ?? []" @saved="saved" @cancel="closeEditor" />
    <p v-if="state.error" class="p-error" role="alert">{{ t('state.error') }} <bdi dir="ltr">{{ state.error }}</bdi>
      <button :disabled="state.loading" @click="state.hasMore ? state.more() : state.open(state.object)">{{ t('app.retry') }}</button>
    </p>
    <p v-if="state.loading" role="status">{{ t('state.loading') }}</p>
    <div v-if="state.rows.length" class="p-table-wrap">
      <table>
        <caption>{{ state.description?.labelPlural ?? state.object }}</caption>
        <thead><tr>
          <th v-for="column in state.columns" :key="column.name" scope="col" :aria-sort="state.isRecent || column.sortable === false ? undefined : state.sort === column.name ? (state.direction === 'ASC' ? 'ascending' : 'descending') : 'none'">
            <button v-if="!state.isRecent && column.sortable !== false" @click="state.sortBy(column.name)"><bdi>{{ column.label ?? column.name }}</bdi></button>
            <bdi v-else>{{ column.label ?? column.name }}</bdi>
          </th>
        </tr></thead>
        <tbody><tr v-for="row in state.rows" :key="String(row.Id)">
          <td v-for="column in state.columns" :key="column.name">
            <RouterLink v-if="cell(state.object, row, column).to" :to="cell(state.object, row, column).to!"><bdi>{{ cell(state.object, row, column).text }}</bdi></RouterLink>
            <bdi v-else :dir="valueDirection(column)">{{ cell(state.object, row, column).text }}</bdi>
          </td>
        </tr></tbody>
      </table>
    </div>
    <p v-else-if="!state.loading && !state.error" role="status">{{ t('list.empty') }}</p>
    <p role="status" aria-atomic="true" class="p-sr-only">{{ !state.loading && !state.error ? t('a11y.rowsLoaded', { count: state.rows.length }) : '' }}</p>
    <p role="status" aria-atomic="true" class="p-sr-only">{{ state.sort && !state.isRecent ? t('a11y.sorted', { field: state.columns.find(c => c.name === state.sort)?.label ?? state.sort, direction: t(state.direction === 'ASC' ? 'a11y.ascending' : 'a11y.descending') }) : '' }}</p>
    <button v-if="state.hasMore" :disabled="state.loading" @click="state.more()">{{ t('list.loadMore') }}</button>
  </section>
</template>

<style scoped>
.list-view-toolbar { display: flex; flex-wrap: wrap; gap: .75rem; align-items: end; margin-block: 1rem; }
.list-view-toolbar label { display: grid; gap: .3rem; }
</style>
