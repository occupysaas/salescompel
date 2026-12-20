<script setup lang="ts">
import { computed, onMounted, ref } from 'vue';
import { useRouter } from 'vue-router';
import { t, language, languages } from '../i18n';
import { sessionDateFormat } from '../session.ts';
import { onModalClosed } from '../app/route-modal.ts';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import ErrorText from '../app/ErrorText.vue';
import AppModal from '../app/AppModal.vue';
import type { PausedRun } from './screen-flows-api.ts';
import { usePausedFlows } from './paused-flows-state.ts';

const router = useRouter(), state = usePausedFlows();
const confirm = ref<InstanceType<typeof AppModal>>(), pending = ref<PausedRun>(), heading = ref<HTMLElement>();
const busy = computed(() => state.loading || !!state.resuming || state.deleting);
const dates = computed(() => sessionDateFormat(state.userLocale || languages.find(l => l.code === language.value)?.bcp47,
  { dateStyle: 'medium', timeStyle: 'short' }));
onMounted(() => state.load());
onModalClosed(() => { void state.load(true); });
function ask(row: PausedRun) {
  if (busy.value) return;
  pending.value = row;
  state.deleteError = '';
  confirm.value?.open();
}
function close() {
  confirm.value?.close();
  pending.value = undefined;
}
async function remove() {
  if (!pending.value || !await state.remove(pending.value.id)) return;
  close();
  heading.value?.focus();
  await state.load(true);
}
</script>
<template>
  <section :aria-busy="state.loading || !!state.resuming">
    <h1 ref="heading" tabindex="-1">{{ t('screenFlow.pausedList') }}</h1>
    <LoadingSpinner v-if="state.loading && !state.rows.length" />
    <p v-else-if="state.error" role="alert" class="p-error"><ErrorText :code="state.error" />
      <button type="button" @click="state.load()">{{ t('app.retry') }}</button></p>
    <div v-else-if="state.rows.length" class="p-table-wrap"><table>
      <caption>{{ t('screenFlow.pausedList') }}</caption>
      <thead><tr>
        <th scope="col">{{ t('screenFlow.title') }}</th><th scope="col">{{ t('screenFlow.pauseReason') }}</th>
        <th scope="col">{{ t('screenFlow.lastChange') }}</th><th scope="col">{{ t('screenFlow.expiry') }}</th>
        <th scope="col">{{ t('setup.actions') }}</th>
      </tr></thead>
      <tbody><tr v-for="row in state.rows" :key="row.id">
        <th scope="row"><bdi>{{ row.flowLabel }}</bdi></th><td><bdi>{{ row.reason }}</bdi></td>
        <td><time :datetime="row.updatedAt"><bdi>{{ dates.format(new Date(row.updatedAt)) }}</bdi></time></td>
        <td><time :datetime="row.expiresAt"><bdi>{{ dates.format(new Date(row.expiresAt)) }}</bdi></time></td>
        <td><button type="button" :disabled="state.resumeErrors[row.id] === 'FLOW_UNAVAILABLE'" :aria-disabled="busy || state.resumeErrors[row.id] === 'FLOW_UNAVAILABLE'"
            @click="state.resume(row.id, router.push)">{{ t('screenFlow.resume') }}</button>
          <button type="button" :aria-disabled="busy" @click="ask(row)">{{ t('setup.delete') }}</button>
          <LoadingSpinner v-if="state.resuming === row.id" inline />
          <p v-if="state.resumeErrors[row.id]" role="alert" class="p-error">
            <template v-if="['FLOW_UNAVAILABLE', 'RUN_GONE', 'STALE_REVISION'].includes(state.resumeErrors[row.id])">{{ t('screenFlow.' + state.resumeErrors[row.id]) }}</template>
            <ErrorText v-else :code="state.resumeErrors[row.id]" />
          </p>
        </td>
      </tr></tbody>
    </table></div>
    <p v-else role="status">{{ t('screenFlow.nonePaused') }}</p>
    <LoadingSpinner v-if="state.loading && state.rows.length" inline />
    <AppModal ref="confirm" :title="t('screenFlow.deleteTitle')" :busy="state.deleting" initial-focus="[data-initial]" @close="close">
      <p>{{ t('screenFlow.deleteConfirm', { flow: '\u2068' + (pending?.flowLabel ?? '') + '\u2069' }) }}</p>
      <p v-if="state.deleteError" role="alert" class="p-error"><ErrorText :code="state.deleteError" /></p>
      <template #footer>
        <button type="button" data-initial :disabled="state.deleting" @click="close">{{ t('action.cancel') }}</button>
        <button type="button" class="p-danger" :disabled="state.deleting" @click="remove">{{ t('setup.delete') }}</button>
      </template>
    </AppModal>
  </section>
</template>
<style scoped>
th, td { text-align: start; overflow-wrap: anywhere; }
</style>
