<script setup lang="ts">
import RequestError from '../app/RequestError.vue';
import { computed, ref } from 'vue';
import { t } from '../i18n';
import type { RelatedState } from './related-state.ts';
import { cell } from './list-state.ts';
import FieldValue from './FieldValue.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import { loadMore } from '../app/load-more-focus.ts';
const props = defineProps<{ state: Pick<RelatedState, keyof RelatedState> }>();
// Without a name column no cell leads to the record itself, so a row gets a link.
const openable = computed(() => {
  const { related, columns, description } = props.state;
  // D41-08 gives readable member and status rows an Open link when no name cell links to the record.
  const campaignRow = related?.sobject === 'CampaignMember' || related?.sobject === 'CampaignMemberStatus';
  return (campaignRow || description?.updateable || description?.deletable) && !columns.some(c => c.nameField);
});
// docs/ui-ux.md, "Loading": with no rows on screen the spinner is the list. With rows on screen ("Load
// more", or a refresh after a modal closes) they stay and the spinner takes the Load more button's place,
// so focus can return to the row that opened the modal and the scroll position holds.
const replacing = computed(() => props.state.loading && !props.state.rows.length);
const root = ref<HTMLElement>();
const more = () => loadMore(root.value, { items: 'tbody tr', button: '[data-load-more]' }, () => props.state.more());
</script>
<template>
  <div ref="root" :aria-busy="state.loading">
    <p v-if="state.error" class="p-error" role="alert"><RequestError :code="state.error" />
      <button :disabled="state.loading" @click="state.retry()">{{ t('app.retry') }}</button>
    </p>
    <LoadingSpinner v-if="replacing" />
    <div v-else-if="state.rows.length" class="p-table-wrap"><table>
      <caption>{{ state.related?.label }}</caption>
      <thead><tr><th v-for="column in state.columns" :key="column.name" scope="col"><bdi>{{ column.label ?? column.name }}</bdi></th><th v-if="openable" scope="col"><span class="p-sr-only">{{ t('record.open') }}</span></th></tr></thead>
      <tbody><tr v-for="row in state.rows" :key="String(row.Id)"><td v-for="column in state.columns" :key="column.name">
        <RouterLink v-if="column.nameField && cell(state.related!.sobject, row, column).to" :to="cell(state.related!.sobject, row, column).to!"><FieldValue :object="state.related!.sobject" :record="row" :field="column" :currency="state.currency" /></RouterLink>
        <FieldValue v-else :object="state.related!.sobject" :record="row" :field="column" :currency="state.currency" />
      </td><td v-if="openable"><RouterLink :to="`/r/${encodeURIComponent(state.related!.sobject)}/${encodeURIComponent(String(row.Id))}`">{{ t('record.open') }}</RouterLink></td></tr></tbody>
    </table></div>
    <p v-else-if="!state.loading && !state.error" role="status">{{ t('list.empty') }}</p>
    <p role="status" aria-atomic="true" class="p-sr-only">{{ !state.loading && !state.error ? t('a11y.rowsLoaded', { count: state.rows.length }) : '' }}</p>
    <LoadingSpinner v-if="state.loading && state.rows.length" inline />
    <button v-else-if="state.hasMore" data-load-more :disabled="state.loading" @click="more()">{{ t('list.loadMore') }}</button>
  </div>
</template>

