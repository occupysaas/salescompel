<script setup lang="ts">
// The "Scheduled work" section of a flow's detail: pending, running and failed items, and delete with a confirmation.
import { computed, reactive, ref, watch, onBeforeUnmount } from 'vue';
import { t, language, languages } from '../i18n';
import AppModal from '../app/AppModal.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import RequestError from '../app/RequestError.vue';
import { FlowScheduledState, scheduledRows, type ScheduledRow } from './flow-scheduled.ts';
const props = defineProps<{ name: string; state?: FlowScheduledState }>();
const state = reactive(props.state ?? new FlowScheduledState(t));
watch(() => props.name, name => { if (!props.state) void state.load(name); }, { immediate: true });
onBeforeUnmount(() => state.cancel());
const locale = () => languages.find(l => l.code === language.value)?.bcp47 ?? 'en-US';
function due(value: string): string {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? '' : new Intl.DateTimeFormat(locale(), { dateStyle: 'medium', timeStyle: 'short' }).format(date);
}
const rows = computed(() => scheduledRows(state.items, t, due));
const confirm = ref<InstanceType<typeof AppModal>>();
const pending = ref<ScheduledRow | null>(null);
const label = (row: ScheduledRow) => row.target || row.kind;
function askDelete(row: ScheduledRow) { pending.value = row; state.deleteError = ''; confirm.value?.open(); }
function closeConfirm() { confirm.value?.close(); pending.value = null; }
async function confirmDelete() {
  if (pending.value && await state.remove(pending.value.id)) closeConfirm();
}
</script>
<template>
  <section :aria-busy="state.loading">
    <h3>{{ t('setup.flows.scheduled') }}</h3>
    <p v-if="state.error" role="alert" class="p-error"><RequestError :code="state.error" bare />
      <button type="button" @click="state.load(name)">{{ t('app.retry') }}</button></p>
    <LoadingSpinner v-if="state.loading" />
    <div v-else-if="rows.length" class="p-table-wrap">
      <table>
        <caption>{{ t('setup.flows.scheduled') }}</caption>
        <thead><tr>
          <th scope="col">{{ t('setup.flows.scheduledType') }}</th><th scope="col">{{ t('setup.flows.scheduledPath') }}</th>
          <th scope="col">{{ t('setup.flows.scheduledRecord') }}</th><th scope="col">{{ t('setup.flows.scheduledDue') }}</th>
          <th scope="col">{{ t('setup.flows.status') }}</th><th scope="col">{{ t('setup.flows.scheduledAttempts') }}</th>
          <th scope="col">{{ t('setup.flows.scheduledError') }}</th><th scope="col">{{ t('setup.actions') }}</th>
        </tr></thead>
        <tbody><tr v-for="row in rows" :key="row.id">
          <td>{{ row.kind }}</td><td><bdi>{{ row.target }}</bdi></td><td><bdi dir="ltr">{{ row.record }}</bdi></td>
          <td><bdi>{{ row.due }}</bdi></td><td>{{ row.state }}</td><td>{{ row.attempts }}</td><td><bdi>{{ row.error }}</bdi></td>
          <td><button v-if="row.canDelete" type="button" :aria-label="t('setup.flows.scheduledDeleteNamed', { name: label(row) })" @click="askDelete(row)">{{ t('setup.delete') }}</button></td>
        </tr></tbody>
      </table>
    </div>
    <p v-else-if="!state.error" role="status">{{ t('setup.flows.scheduledEmpty') }}</p>
    <AppModal ref="confirm" :title="t('setup.flows.scheduledDeleteTitle')" :busy="state.deleting" :error="state.deleteError" initial-focus="[data-initial]" @close="closeConfirm">
      <p>{{ t('setup.flows.scheduledDeleteConfirm', { name: pending ? label(pending) : '' }) }}</p>
      <template #footer>
        <button type="button" data-initial :disabled="state.deleting" @click="closeConfirm">{{ t('action.cancel') }}</button>
        <button type="button" class="p-danger" :disabled="state.deleting" @click="confirmDelete">{{ t('setup.delete') }}</button>
      </template>
    </AppModal>
  </section>
</template>
<style scoped>
th, td { text-align: start; }
</style>
