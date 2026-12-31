<script setup lang="ts">
// The deliveries under Setup → Outbound messages: the waiting ones, the oldest first, or the failed ones, the latest
// first, a page at a time. Retry makes one due now, Delete asks first; one that is being sent has neither. off holds
// the ids of the messages that are turned off: their deliveries wait until that changes, whatever their next attempt
// says. changed tells the page that the messages' counts may be other ones now; refresh loads the rows again when the
// page has found that a message is gone, because its deliveries went with it.
import { computed, nextTick, onBeforeUnmount, reactive, ref } from 'vue';
import { t } from '../i18n';
import { loadMore } from '../app/load-more-focus.ts';
import { onModalClosed } from '../app/route-modal.ts';
import AppModal from '../app/AppModal.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import RequestError from '../app/RequestError.vue';
import { OutboundDeliveriesState, errorText, isolate, messageName, outboundTime } from './outbound-messages.ts';
import type { OutboundDelivery, OutboundMessagesApi } from './outbound-messages-api.ts';
import { locale } from './workflow-rule-state.ts';
const props = defineProps<{ api: OutboundMessagesApi; off: ReadonlySet<string> }>();
const emit = defineEmits<{ changed: [] }>();
const state = reactive(new OutboundDeliveriesState(t, props.api, () => emit('changed'))) as OutboundDeliveriesState;
void state.load();
onModalClosed(() => { void state.load(undefined, true); });
onBeforeUnmount(() => state.cancel());
const failed = computed(() => state.view === 'failed');
const enc = encodeURIComponent;
const time = (value: string) => outboundTime(value, locale());
const named = (d: OutboundDelivery) => messageName({ object: d.object, name: d.message });
const names = (d: OutboundDelivery | null) => ({ message: isolate(d ? named(d) : ''), record: isolate(d?.recordId ?? '') });
const root = ref<HTMLElement>(), heading = ref<HTMLElement>();
// The button that had the focus may be gone, with its row or because no more rows came.
function keepFocus() {
  const active = document.activeElement;
  if (!active || active === document.body) heading.value?.focus();
}
async function more() {
  await loadMore(root.value, { items: 'tbody tr', button: '[data-load-more]' }, () => state.more());
  keepFocus();
}
async function retry(d: OutboundDelivery) {
  await state.retry(d.id);
  await nextTick();
  keepFocus();
}
const confirm = ref<InstanceType<typeof AppModal>>();
const pending = ref<OutboundDelivery | null>(null);
function askDelete(d: OutboundDelivery) {
  if (state.busy) return;
  pending.value = d; state.deleteError = '';
  confirm.value?.open();
}
function closeConfirm() { confirm.value?.close(); pending.value = null; }
async function confirmDelete() {
  if (!pending.value || !await state.remove(pending.value.id)) return;
  // The row goes first, so that the focus doesn't return to its button.
  await nextTick();
  closeConfirm();
}
defineExpose({ refresh: () => { void state.load(undefined, true); } });
</script>
<template>
  <section ref="root" :aria-busy="state.loading">
    <h2 ref="heading" tabindex="-1">{{ t('setup.outbound.deliveries') }}</h2>
    <p>{{ t('setup.outbound.deliveriesHint') }}</p>
    <div role="group" class="views" :aria-label="t('setup.outbound.viewLabel')">
      <button v-for="view in (['waiting', 'failed'] as const)" :key="view" type="button" :data-view="view" :aria-pressed="state.view === view" @click="state.load(view)">{{ t(`setup.outbound.${view}`) }}</button>
    </div>
    <p v-if="state.actionError" class="p-error" role="alert"><RequestError :code="state.actionError" bare /></p>
    <p v-if="state.error" class="p-error" role="alert"><RequestError :code="state.error" bare />
      <button type="button" @click="state.load()">{{ t('app.retry') }}</button></p>
    <LoadingSpinner v-if="state.loading && !state.items.length" />
    <div v-else-if="state.items.length" class="p-table-wrap">
      <table>
        <caption class="p-sr-only">{{ t('setup.outbound.deliveries') }}</caption>
        <thead><tr>
          <th scope="col">{{ t('setup.outbound.message') }}</th><th scope="col">{{ t('setup.outbound.record') }}</th>
          <th scope="col">{{ t('setup.outbound.stateLabel') }}</th><th scope="col">{{ t('setup.outbound.attempts') }}</th>
          <th v-if="failed" scope="col">{{ t('setup.outbound.failedAt') }}</th>
          <template v-else><th scope="col">{{ t('setup.outbound.nextAttempt') }}</th><th scope="col">{{ t('setup.outbound.expires') }}</th></template>
          <th scope="col">{{ t('setup.outbound.errorLabel') }}</th><th scope="col">{{ t('setup.outbound.httpStatus') }}</th>
          <th scope="col">{{ t('setup.actions') }}</th>
        </tr></thead>
        <tbody><tr v-for="d in state.items" :key="d.id" :data-delivery="d.id">
          <th scope="row"><bdi dir="ltr">{{ named(d) }}</bdi></th>
          <td><RouterLink :to="`/r/${enc(d.object)}/${enc(d.recordId)}`"><bdi dir="ltr">{{ d.recordId }}</bdi></RouterLink></td>
          <td>{{ t(`setup.outbound.state.${d.state}`) }}</td>
          <td>{{ d.attempts }}</td>
          <td v-if="failed"><bdi>{{ time(d.updatedAt) }}</bdi></td>
          <template v-else><td><template v-if="d.state === 'pending'"><template v-if="off.has(d.messageId)">{{ t('setup.outbound.whenOn') }}</template><bdi v-else>{{ time(d.dueAt) }}</bdi></template></td><td><bdi>{{ time(d.expiresAt) }}</bdi></td></template>
          <td class="message">{{ errorText(d, t) }}</td>
          <td><template v-if="d.lastStatus">{{ d.lastStatus }}</template></td>
          <td><div v-if="d.state !== 'sending'" class="actions">
            <button type="button" :aria-disabled="state.busy || undefined" :aria-label="t('setup.outbound.retryNamed', names(d))" @click="retry(d)">{{ t('setup.outbound.retry') }}</button>
            <button type="button" :aria-disabled="state.busy || undefined" :aria-label="t('setup.outbound.deleteNamed', names(d))" @click="askDelete(d)">{{ t('setup.delete') }}</button>
          </div></td>
        </tr></tbody>
      </table>
    </div>
    <p v-else-if="!state.error" role="status">{{ t(failed ? 'setup.outbound.emptyFailed' : 'setup.outbound.emptyWaiting') }}</p>
    <LoadingSpinner v-if="state.loading && state.items.length" inline />
    <button v-else-if="state.next && state.items.length" type="button" data-load-more @click="more">{{ t('setup.flows.showMore') }}</button>
    <AppModal ref="confirm" :title="t('setup.outbound.deleteTitle')" :busy="state.busy" :error="state.deleteError" initial-focus="[data-initial]" @close="closeConfirm">
      <p>{{ t('setup.outbound.deleteConfirm', names(pending)) }}</p>
      <template #footer>
        <button type="button" data-initial :disabled="state.busy" @click="closeConfirm">{{ t('action.cancel') }}</button>
        <button type="button" class="p-danger" :disabled="state.busy" @click="confirmDelete">{{ t('setup.delete') }}</button>
      </template>
    </AppModal>
  </section>
</template>
<style scoped>
th, td { text-align: start; }
th[scope="row"] { font-weight: normal; }
.views { display: flex; margin-block-end: .75rem; }
.views button + button { border-inline-start: 0; }
.views [aria-pressed="true"] { background: var(--p-selected); color: var(--p-selected-text); font-weight: 700; box-shadow: inset 0 -3px var(--p-selected-rule); }
.message { overflow-wrap: anywhere; }
.actions { display: flex; gap: .5rem; }
</style>
