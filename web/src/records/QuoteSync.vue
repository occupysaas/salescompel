<script setup lang="ts">
import { ref } from 'vue';
import { t } from '../i18n';
import AppModal from '../app/AppModal.vue';
import { changeSync } from './quote-sync.ts';
import { errorCode, limitMessage } from './errors.ts';
const props = defineProps<{ opportunity: string; quote: string; syncing: boolean; loading: boolean }>();
const emit = defineEmits<{ saved: [] }>();
const busy = ref(false), error = ref(''), failure = ref('');
const modal = ref<InstanceType<typeof AppModal>>();
function message(code: string) {
  const limit = limitMessage(code);
  return limit ? t(limit.key, limit.values) : t(code === 'LIMIT_EXCEEDED' ? 'quote.limitExceeded' : props.syncing ? 'quote.stopFailed' : 'quote.syncFailed');
}
async function run() {
  busy.value = true;
  try { await changeSync(props.opportunity, props.quote, props.syncing, () => true); return true; }
  catch (e) { return errorCode(e); }
  finally { busy.value = false; }
}
async function toggle() {
  if (busy.value || props.loading) return;
  error.value = failure.value = '';
  if (!props.syncing) { modal.value?.open(); return; }
  const result = await run();
  if (result === true) emit('saved'); else error.value = result;
}
// Escape and the X work alike; the modal never closes while the write runs (busy).
function close() { if (!busy.value) modal.value?.close(); }
async function start() {
  if (busy.value) return;
  failure.value = '';
  const result = await run();
  if (result !== true) { failure.value = result; return; }
  modal.value?.close();
  emit('saved');
}
</script>
<template>
  <button type="button" :disabled="busy || loading" @click="toggle">{{ t(syncing ? 'quote.stopSync' : 'quote.startSync') }}</button>
  <p v-if="error" role="alert">{{ message(error) }}</p>
  <AppModal ref="modal" :title="t('quote.startSync')" :busy="busy" :error="failure ? message(failure) : undefined" initial-focus="[data-initial]" @close="close">
    <p>{{ t('quote.confirmSync') }}</p>
    <template #footer>
      <button type="button" data-initial :disabled="busy" @click="close">{{ t('action.cancel') }}</button>
      <button type="button" :disabled="busy" @click="start">{{ t('quote.startSync') }}</button>
    </template>
  </AppModal>
</template>
