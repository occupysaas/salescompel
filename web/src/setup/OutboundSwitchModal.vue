<script setup lang="ts">
// Asks before an outbound message is turned on, from the list or from its detail, because that starts calls to an
// outside system. It reads the message again when it opens, so what it names is what the server has now; until then,
// and when that failed, Turn on stays disabled. The safe choice has focus. A refusal shows here and the modal stays
// open; a change emits changed with the message's detail. When the message no longer exists there is nothing left to
// try, and gone tells the page to load the messages and the deliveries again.
import { onBeforeUnmount, ref } from 'vue';
import { t } from '../i18n';
import AppModal from '../app/AppModal.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import RequestError from '../app/RequestError.vue';
import { messageFailure, messageGone, messageName, sentFields, waitingText } from './outbound-messages.ts';
import type { OutboundMessage, OutboundMessageDetail, OutboundMessagesApi } from './outbound-messages-api.ts';
import { locale } from './workflow-rule-state.ts';
const props = defineProps<{ api: OutboundMessagesApi }>();
const emit = defineEmits<{ changed: [detail: OutboundMessageDetail]; gone: [] }>();
const modal = ref<InstanceType<typeof AppModal>>();
const target = ref<OutboundMessage | null>(null), detail = ref<OutboundMessageDetail | null>(null);
const loading = ref(false), loadError = ref(''), busy = ref(false), error = ref(''), missing = ref(false);
let version = 0;
onBeforeUnmount(() => { version++; });
function open(message: OutboundMessage) {
  target.value = message; error.value = '';
  modal.value?.open();
  void load();
}
async function load() {
  if (!target.value) return;
  const v = ++version;
  detail.value = null; loadError.value = ''; missing.value = false; loading.value = true;
  try { const d = await props.api.get(target.value.id); if (v === version) detail.value = d; }
  catch (e) { if (v === version) refused(e); }
  finally { if (v === version) loading.value = false; }
}
/** Shows why there is nothing to confirm. */
function refused(e: unknown) {
  detail.value = null; loadError.value = messageFailure(e, t); missing.value = messageGone(e);
  if (missing.value) emit('gone');
}
function close() {
  if (busy.value) return;
  version++; loading.value = false;
  modal.value?.close();
}
async function confirm() {
  const d = detail.value;
  if (!d || busy.value) return;
  busy.value = true; error.value = '';
  let changed: OutboundMessageDetail | undefined;
  try { changed = await props.api.setSending(d.id, true); }
  catch (e) { if (messageGone(e)) refused(e); else error.value = messageFailure(e, t); }
  finally { busy.value = false; }
  if (!changed) return;
  close();
  emit('changed', changed);
}
defineExpose({ open });
</script>
<template>
  <AppModal ref="modal" :title="t('setup.outbound.turnOnTitle')" :title-detail="target ? messageName(target) : undefined" :busy="busy" :error="error" initial-focus="[data-initial]" @close="close">
    <section :aria-busy="loading">
      <LoadingSpinner v-if="loading" />
      <p v-else-if="loadError" class="p-error" role="alert"><RequestError :code="loadError" bare />
        <button v-if="!missing" type="button" @click="load()">{{ t('app.retry') }}</button></p>
      <template v-else-if="detail">
        <p>{{ t('setup.outbound.turnOnIntro') }}</p>
        <dl class="facts">
          <dt>{{ t('setup.outbound.endpoint') }}</dt><dd data-fact="endpoint"><bdi v-if="detail.endpoint" dir="ltr">{{ detail.endpoint }}</bdi><template v-else>{{ t('setup.outbound.none') }}</template></dd>
          <dt>{{ t('setup.outbound.fields') }}</dt><dd data-fact="fields"><bdi dir="ltr">{{ sentFields(detail.fields).join(', ') }}</bdi></dd>
          <dt>{{ t('setup.outbound.user') }}</dt><dd data-fact="user"><bdi v-if="detail.user" dir="ltr">{{ detail.user }}</bdi><template v-else>{{ t('setup.outbound.none') }}</template></dd>
        </dl>
        <p v-if="detail.waiting > 0" data-waiting>{{ detail.runs ? waitingText(detail.waiting, t, locale()) : t('setup.outbound.waitingFails', { count: detail.waiting }) }}</p>
        <p v-if="!detail.runs" data-cannot-send>{{ t('setup.outbound.cannotSend') }}</p>
      </template>
    </section>
    <template #footer>
      <button type="button" data-initial :disabled="busy" @click="close">{{ t('action.cancel') }}</button>
      <button type="button" class="p-primary" :disabled="busy || loading || !detail" @click="confirm">{{ t('setup.outbound.turnOn') }}</button>
    </template>
  </AppModal>
</template>
<style scoped>
.facts { display: grid; grid-template-columns: max-content 1fr; gap: .25rem 1rem; margin: 0 0 1rem; }
.facts dt { font-weight: 600; }
.facts dd { margin: 0; min-inline-size: 0; overflow-wrap: anywhere; }
</style>
