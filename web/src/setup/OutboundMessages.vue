<script setup lang="ts">
// Setup → Outbound messages (Plan 98): the deployed messages with their switch, and their deliveries. A name opens the
// detail, a full-page modal with its own address (docs/ui-ux.md). Turning a message on asks first; off is done at once.
import { computed, onBeforeUnmount, reactive, ref, useId } from 'vue';
import { t } from '../i18n';
import { onModalClosed } from '../app/route-modal.ts';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import RequestError from '../app/RequestError.vue';
import OutboundDeliveries from './OutboundDeliveries.vue';
import OutboundSwitchModal from './OutboundSwitchModal.vue';
import { OutboundListState, isolate, messageName, switchChoice } from './outbound-messages.ts';
import { outboundMessagesApi, type OutboundMessage, type OutboundMessagesApi } from './outbound-messages-api.ts';
const props = defineProps<{ api?: OutboundMessagesApi }>();
const api = props.api ?? outboundMessagesApi();
const deliveries = ref<InstanceType<typeof OutboundDeliveries>>();
const state = reactive(new OutboundListState(t, api, () => deliveries.value?.refresh())) as OutboundListState;
const id = useId();
void state.load();
onModalClosed(() => { void state.load(true); });
onBeforeUnmount(() => state.cancel());
const turnOn = ref<InstanceType<typeof OutboundSwitchModal>>();
const enc = encodeURIComponent;
const off = computed(() => new Set(state.rows.filter(m => !m.sending).map(m => m.id)));
function toggle(message: OutboundMessage, event: Event) {
  const choice = switchChoice(event, message.sending);
  if (!choice || state.busy) return;
  state.actionError = '';
  if (choice === 'on') turnOn.value?.open(message);
  else void state.turnOff(message.id);
}
</script>
<template>
  <section :aria-busy="state.loading">
    <nav :aria-label="t('setup.breadcrumb')"><RouterLink to="/setup">{{ t('setup.title') }}</RouterLink> › {{ t('setup.outbound.title') }}</nav>
    <h1 tabindex="-1">{{ t('setup.outbound.title') }}</h1>
    <p>{{ t('setup.outbound.hint') }}</p>
    <p v-if="state.actionError" class="p-error" role="alert"><RequestError :code="state.actionError" bare /></p>
    <p v-if="state.error" class="p-error" role="alert"><RequestError :code="state.error" bare />
      <button type="button" @click="state.load()">{{ t('app.retry') }}</button></p>
    <LoadingSpinner v-if="state.loading && !state.rows.length" />
    <div v-else-if="state.rows.length" class="p-table-wrap">
      <table>
        <caption class="p-sr-only">{{ t('setup.outbound.title') }}</caption>
        <thead><tr>
          <th scope="col">{{ t('setup.outbound.name') }}</th><th scope="col">{{ t('setup.object') }}</th>
          <th scope="col">{{ t('setup.outbound.endpoint') }}</th><th scope="col">{{ t('setup.outbound.user') }}</th>
          <th scope="col">{{ t('setup.outbound.canBeSent') }}</th><th scope="col">{{ t('setup.outbound.waiting') }}</th>
          <th scope="col">{{ t('setup.outbound.failed') }}</th><th scope="col">{{ t('setup.outbound.switchedOn') }}</th>
        </tr></thead>
        <tbody><tr v-for="m in state.rows" :key="m.id" :data-message="m.id">
          <th scope="row"><RouterLink :to="`/setup/outbound-messages/${enc(m.id)}`"><bdi dir="ltr">{{ m.name }}</bdi></RouterLink></th>
          <td><bdi dir="ltr">{{ m.object }}</bdi></td>
          <td class="endpoint"><bdi dir="ltr">{{ m.endpoint }}</bdi></td>
          <td class="endpoint"><bdi dir="ltr">{{ m.user }}</bdi></td>
          <td>{{ t(m.runs ? 'setup.yes' : 'setup.no') }}</td>
          <td>{{ m.waiting }}</td>
          <td>{{ m.failed }}</td>
          <td>
            <input :id="`${id}-${m.id}`" type="checkbox" role="switch" :checked="m.sending" :aria-disabled="state.busy || undefined" @change="toggle(m, $event)" />
            <label class="p-sr-only" :for="`${id}-${m.id}`">{{ t('setup.outbound.switchOf', { name: isolate(messageName(m)) }) }}</label>
          </td>
        </tr></tbody>
      </table>
    </div>
    <p v-else-if="!state.error" role="status">{{ t('setup.outbound.empty') }}</p>
    <LoadingSpinner v-if="state.loading && state.rows.length" inline />
  </section>
  <OutboundDeliveries ref="deliveries" :api="api" :off="off" @changed="state.load(true)" />
  <OutboundSwitchModal ref="turnOn" :api="api" @changed="state.changed($event)" @gone="state.gone()" />
</template>
<style scoped>
th, td { text-align: start; }
th[scope="row"] { font-weight: normal; }
.endpoint { overflow-wrap: anywhere; }
</style>
