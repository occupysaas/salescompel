<script setup lang="ts">
import { ref, useId, onBeforeUnmount } from 'vue';
import { t } from '../i18n';
import { changeSync } from './quote-sync.ts';
import { errorCode } from './errors.ts';
const props = defineProps<{ opportunity: string; quote: string; syncing: boolean; loading: boolean }>();
const emit = defineEmits<{ saved: [] }>();
const busy = ref(false), error = ref(''), failure = ref('');
const dialog = ref<HTMLDialogElement>(), cancel = ref<HTMLButtonElement>(), trigger = ref<HTMLButtonElement>();
const titleId = useId();
function message(code: string) { return t(code === 'LIMIT_EXCEEDED' ? 'quote.limitExceeded' : props.syncing ? 'quote.stopFailed' : 'quote.syncFailed'); }
async function run() {
  busy.value = true;
  try { await changeSync(props.opportunity, props.quote, props.syncing, () => true); return true; }
  catch (e) { return errorCode(e); }
  finally { busy.value = false; }
}
async function toggle() {
  if (busy.value || props.loading) return;
  error.value = failure.value = '';
  if (!props.syncing) { dialog.value?.showModal(); cancel.value?.focus(); return; }
  const result = await run();
  if (result === true) emit('saved'); else error.value = result;
}
function close() {
  if (busy.value) return;
  dialog.value?.close(); trigger.value?.focus();
}
async function start() {
  if (busy.value) return;
  failure.value = '';
  const result = await run();
  if (result !== true) { failure.value = result; return; }
  dialog.value?.close(); trigger.value?.focus();
  emit('saved');
}
// Escape works like the X; the dialog never closes while the write runs.
function escape(event: Event) { event.preventDefault(); close(); }
onBeforeUnmount(() => dialog.value?.close());
</script>
<template>
  <button ref="trigger" type="button" :disabled="busy || loading" @click="toggle">{{ t(syncing ? 'quote.stopSync' : 'quote.startSync') }}</button>
  <p v-if="error" role="alert">{{ message(error) }}</p>
  <dialog ref="dialog" class="sync-dialog" :aria-labelledby="titleId" @cancel="escape">
    <header>
      <h2 :id="titleId">{{ t('quote.startSync') }}</h2>
      <button type="button" :aria-label="t('action.close')" :disabled="busy" @click="close">×</button>
    </header>
    <p>{{ t('quote.confirmSync') }}</p>
    <p v-if="failure" role="alert">{{ message(failure) }}</p>
    <footer>
      <button ref="cancel" type="button" :disabled="busy" @click="close">{{ t('action.cancel') }}</button>
      <button type="button" :disabled="busy" @click="start">{{ t('quote.startSync') }}</button>
    </footer>
  </dialog>
</template>
<style scoped>
.sync-dialog { color: inherit; background: var(--p-bg, Canvas); border: 1px solid currentColor; border-radius: .5rem; inline-size: min(36rem, 100%); }
.sync-dialog::backdrop { background: rgb(0 0 0 / .45); }
header { display: flex; justify-content: space-between; align-items: center; gap: 1rem; }
footer { display: flex; justify-content: flex-end; gap: .5rem; }
</style>
