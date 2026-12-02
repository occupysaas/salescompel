<script setup lang="ts">
import { t } from '../i18n';
import type { RelatedState } from './related-state.ts';
import { cell } from './list-state.ts';
import FieldValue from './FieldValue.vue';
defineProps<{ state: Pick<RelatedState, keyof RelatedState> }>();
</script>
<template>
  <div :aria-busy="state.loading">
    <p v-if="state.error" class="p-error" role="alert">{{ t('state.error') }} <bdi dir="ltr">{{ state.error }}</bdi>
      <button :disabled="state.loading" @click="state.retry()">{{ t('app.retry') }}</button>
    </p>
    <p v-if="state.loading" role="status">{{ t('state.loading') }}</p>
    <div v-if="state.rows.length" class="p-table-wrap"><table>
      <caption>{{ state.related?.label }}</caption>
      <thead><tr><th v-for="column in state.columns" :key="column.name" scope="col"><bdi>{{ column.label ?? column.name }}</bdi></th></tr></thead>
      <tbody><tr v-for="row in state.rows" :key="String(row.Id)"><td v-for="column in state.columns" :key="column.name">
        <RouterLink v-if="column.nameField && cell(state.related!.sobject, row, column).to" :to="cell(state.related!.sobject, row, column).to!"><FieldValue :object="state.related!.sobject" :record="row" :field="column" :currency="state.currency" /></RouterLink>
        <FieldValue v-else :object="state.related!.sobject" :record="row" :field="column" :currency="state.currency" />
      </td></tr></tbody>
    </table></div>
    <p v-else-if="!state.loading && !state.error" role="status">{{ t('list.empty') }}</p>
    <p role="status" aria-atomic="true" class="p-sr-only">{{ !state.loading && !state.error ? t('a11y.rowsLoaded', { count: state.rows.length }) : '' }}</p>
    <button v-if="state.hasMore" :disabled="state.loading" @click="state.more()">{{ t('list.loadMore') }}</button>
  </div>
</template>

<style scoped>
.p-sr-only { position: absolute; inline-size: 1px; block-size: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
</style>
