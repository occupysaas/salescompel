<script setup lang="ts">
import { valueDirection } from './direction.ts';
import { t } from '../i18n';
import { cell, type ObjectListState } from './list-state.ts';
defineProps<{ state: Pick<ObjectListState, keyof ObjectListState> }>();
</script>
<template>
  <section :aria-busy="state.loading">
    <div class="p-title">
      <h1 tabindex="-1"><bdi>{{ state.description?.labelPlural ?? state.object }}</bdi></h1>
      <RouterLink v-if="state.description?.createable" class="p-primary" :to="`/o/${encodeURIComponent(state.object)}/new`">{{ t('action.new') }}</RouterLink>
    </div>
    <p v-if="state.error" class="p-error" role="alert">{{ t('state.error') }} <bdi dir="ltr">{{ state.error }}</bdi>
      <button :disabled="state.loading" @click="state.hasMore ? state.more() : state.open(state.object)">{{ t('app.retry') }}</button>
    </p>
    <p v-if="state.loading" role="status">{{ t('state.loading') }}</p>
    <div v-if="state.rows.length" class="p-table-wrap">
      <table>
        <caption>{{ state.description?.labelPlural ?? state.object }}</caption>
        <thead><tr>
          <th v-for="column in state.columns" :key="column.name" scope="col" :aria-sort="column.sortable === false ? undefined : state.sort === column.name ? (state.direction === 'ASC' ? 'ascending' : 'descending') : 'none'">
            <button v-if="column.sortable !== false" @click="state.sortBy(column.name)"><bdi>{{ column.label ?? column.name }}</bdi></button>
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
    <p role="status" aria-atomic="true" class="p-sr-only">{{ state.sort ? t('a11y.sorted', { field: state.columns.find(c => c.name === state.sort)?.label ?? state.sort, direction: t(state.direction === 'ASC' ? 'a11y.ascending' : 'a11y.descending') }) : '' }}</p>
    <button v-if="state.hasMore" :disabled="state.loading" @click="state.more()">{{ t('list.loadMore') }}</button>
  </section>
</template>
