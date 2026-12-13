<script setup lang="ts">
import RequestError from '../app/RequestError.vue';
import { reactive, ref, computed, onMounted, onBeforeUnmount } from 'vue';
import { t } from '../i18n';
import { objects } from '../app/catalog';
import { announceAction } from '../app/announcements.ts';
import { RecycleBinState, failureKey } from './recycle-bin-state.ts';
import EmptyBinDialog from './EmptyBinDialog.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import { loadMore } from '../app/load-more-focus.ts';
const state = reactive(new RecycleBinState());
const dialog = ref<InstanceType<typeof EmptyBinDialog>>();
onMounted(() => { void state.load(); });
onBeforeUnmount(() => state.cancel());
const label = (object: string) => objects.value.find(o => o.name === object)?.label ?? object;
const when = (iso: string) => new Intl.DateTimeFormat(document.documentElement.lang || undefined, { dateStyle: 'medium', timeStyle: 'short' }).format(new Date(iso));
const none = computed(() => state.selected.length === 0);
// docs/ui-ux.md, "Loading": with no rows on screen the spinner is the list. With rows on screen ("Load
// more", or a refresh after a modal closes) they stay and the spinner takes the Load more button's place,
// so focus can return to the row that opened the modal and the scroll position holds.
const replacing = computed(() => state.loading && !state.rows.length);
const root = ref<HTMLElement>();
const more = () => loadMore(root.value, { items: 'tbody tr', button: '[data-load-more]' }, () => state.more());
async function run(action: 'undelete' | 'empty') {
  const ok = await state.run(action);
  if (action === 'empty') dialog.value?.close();
  if (ok && state.outcome) await announceAction(state.outcome.failed ? 'recycleBin.someFailed' : action === 'undelete' ? 'recycleBin.restored' : 'recycleBin.emptied');
}
</script>
<template>
  <section ref="root" :aria-busy="state.loading || state.busy">
    <div class="p-title">
      <h1 tabindex="-1">{{ t('nav.recycleBin') }}</h1>
    </div>
    <p>{{ t('recycleBin.retention') }}</p>
    <div class="bin-actions">
      <button type="button" :disabled="none || state.busy" @click="run('undelete')">{{ t('recycleBin.restore') }}</button>
      <button type="button" class="p-danger" :disabled="none || state.busy" @click="dialog?.open()">{{ t('recycleBin.empty') }}</button>
    </div>
    <p v-if="state.error" class="p-error" role="alert"><RequestError :code="state.error" />
      <button :disabled="state.loading" @click="state.load()">{{ t('app.retry') }}</button>
    </p>
    <p v-if="state.outcome" :role="state.outcome.failed ? 'alert' : 'status'">{{ t('recycleBin.result', { done: state.outcome.done, failed: state.outcome.failed }) }}</p>
    <LoadingSpinner v-if="replacing" />
    <div v-else-if="state.rows.length" class="p-table-wrap">
      <table>
        <caption>{{ t('nav.recycleBin') }}</caption>
        <thead><tr>
          <th scope="col"><span class="p-sr-only">{{ t('recycleBin.select') }}</span></th>
          <th scope="col">{{ t('recycleBin.object') }}</th>
          <th scope="col">{{ t('recycleBin.name') }}</th>
          <th scope="col">{{ t('recycleBin.deleted') }}</th>
        </tr></thead>
        <tbody><tr v-for="row in state.rows" :key="row.id">
          <td><input type="checkbox" :checked="state.isSelected(row.id)" :disabled="state.busy" :aria-label="t('recycleBin.selectRow', { name: row.name || row.id })" @change="state.toggle(row.id, ($event.target as HTMLInputElement).checked)" /></td>
          <td><bdi>{{ label(row.object) }}</bdi></td>
          <td>
            <bdi>{{ row.name || row.id }}</bdi>
            <p v-if="state.failures[row.id] !== undefined" class="p-error">{{ t(failureKey(state.failures[row.id])) }}</p>
          </td>
          <td>{{ when(row.deletedDate) }}</td>
        </tr></tbody>
      </table>
    </div>
    <p v-else-if="!state.loading && !state.error" role="status">{{ t('recycleBin.none') }}</p>
    <LoadingSpinner v-if="state.loading && state.rows.length" inline />
    <button v-else-if="state.hasMore" data-load-more :disabled="state.loading" @click="more()">{{ t('list.loadMore') }}</button>
    <EmptyBinDialog ref="dialog" :busy="state.busy" :count="state.selected.length" @confirm="run('empty')" />
  </section>
</template>
<style scoped>
.bin-actions { display: flex; flex-wrap: wrap; gap: .75rem; margin-block: 1rem; }
</style>
