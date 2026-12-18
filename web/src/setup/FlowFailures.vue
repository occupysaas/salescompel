<script setup lang="ts">
// Setup → Failed flow interviews: the flow run log, newest first, filtered by flow through the address.
// An entry opens in a full-page modal; delete asks first.
import { computed, onBeforeUnmount, reactive, ref, useId, watch } from 'vue';
import { useRouter } from 'vue-router';
import { t, language, languages } from '../i18n';
import { onModalClosed } from '../app/route-modal.ts';
import { loadMore } from '../app/load-more-focus.ts';
import AppModal from '../app/AppModal.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import RequestError from '../app/RequestError.vue';
import FlowErrorEmail from './FlowErrorEmail.vue';
import { FlowFailuresState, acquireFlowFailures, failureTime, releaseFlowFailures } from './flow-failures.ts';
import type { FlowFailure } from './flow-failures-api.ts';
const props = defineProps<{ flow: string; state?: FlowFailuresState }>();
const state = props.state ? reactive(props.state) as FlowFailuresState : acquireFlowFailures(t);
const router = useRouter();
const id = useId();
if (!props.state) { void state.load(props.flow); void state.loadFlows(); void state.loadRecipients(); }
watch(() => props.flow, flow => { void state.load(flow); });
onModalClosed(() => { void state.load(undefined, true); });
onBeforeUnmount(() => { if (props.state) state.cancel(); else releaseFlowFailures(); });
const locale = computed(() => languages.find(l => l.code === language.value)?.bcp47 ?? 'en-US');
const time = (entry: FlowFailure) => failureTime(entry.failedAt, locale.value);
// Isolated from the sentence around them (U+2068, U+2069), so right-to-left languages read in order.
const isolate = (value: string) => `\u2068${value}\u2069`;
const names = (entry: FlowFailure | null) => ({ flow: isolate(entry?.flow ?? ''), time: isolate(entry ? time(entry) : '') });
const choose = (event: Event) => {
  const flow = (event.target as HTMLSelectElement).value;
  return router.push({ path: '/setup/flow-failures', query: flow ? { flow } : {} });
};
const root = ref<HTMLElement>();
const more = () => loadMore(root.value, { items: 'tbody tr', button: '[data-load-more]' }, () => state.more());
const confirm = ref<InstanceType<typeof AppModal>>();
const pending = ref<FlowFailure | null>(null);
function askDelete(entry: FlowFailure) { pending.value = entry; state.deleteError = ''; confirm.value?.open(); }
function closeConfirm() { confirm.value?.close(); pending.value = null; }
async function confirmDelete() {
  if (pending.value && await state.remove(pending.value.id)) closeConfirm();
}
</script>
<template>
  <section ref="root" :aria-busy="state.loading">
    <nav :aria-label="t('setup.breadcrumb')"><RouterLink to="/setup">{{ t('setup.title') }}</RouterLink> › {{ t('setup.flowFailures.title') }}</nav>
    <h1 tabindex="-1">{{ t('setup.flowFailures.title') }}</h1>
    <p>{{ t('setup.flowFailures.hint') }}</p>
    <div class="filter" :aria-busy="state.flowsLoading">
      <label :for="`${id}-flow`">{{ t('setup.flowFailures.filter') }}</label>
      <select :id="`${id}-flow`" :value="state.selectedFlow" @change="choose">
        <option value="">{{ t('setup.flowFailures.allFlows') }}</option>
        <option v-for="name in state.flowOptions" :key="name" :value="name">{{ name }}</option>
      </select>
      <LoadingSpinner v-if="state.flowsLoading" inline hide-text />
      <p v-if="state.flowsError" class="p-error" role="alert"><RequestError :code="state.flowsError" bare />
        <button type="button" @click="state.loadFlows()">{{ t('app.retry') }}</button></p>
    </div>
    <FlowErrorEmail :state="state" />
    <p v-if="state.error" class="p-error" role="alert"><RequestError :code="state.error" bare />
      <button type="button" @click="state.load()">{{ t('app.retry') }}</button>
    </p>
    <LoadingSpinner v-if="state.loading && !state.items.length" />
    <div v-else-if="state.items.length" class="p-table-wrap">
      <table>
        <caption>{{ t('setup.flowFailures.title') }}</caption>
        <thead><tr>
          <th scope="col">{{ t('setup.flowFailures.time') }}</th><th scope="col">{{ t('setup.flowFailures.flow') }}</th>
          <th scope="col">{{ t('setup.flowFailures.element') }}</th><th scope="col">{{ t('setup.flowFailures.error') }}</th>
          <th scope="col">{{ t('setup.actions') }}</th>
        </tr></thead>
        <tbody><tr v-for="entry in state.items" :key="entry.id">
          <th scope="row"><RouterLink :to="`/setup/flow-failures/${encodeURIComponent(entry.id)}`" :aria-label="t('setup.flowFailures.open', names(entry))"><bdi>{{ time(entry) }}</bdi></RouterLink></th>
          <td><bdi dir="ltr">{{ entry.flow }}</bdi></td>
          <td><bdi v-if="entry.element" dir="ltr">{{ entry.element }}</bdi><template v-else>{{ t('setup.flowFailures.notStarted') }}</template></td>
          <td class="message"><bdi>{{ entry.message || entry.code }}</bdi></td>
          <td><button type="button" :aria-label="t('setup.flowFailures.deleteNamed', names(entry))" @click="askDelete(entry)">{{ t('setup.delete') }}</button></td>
        </tr></tbody>
      </table>
    </div>
    <p v-else-if="!state.error" role="status">{{ t('setup.flowFailures.empty') }}</p>
    <LoadingSpinner v-if="state.loading && state.items.length" inline />
    <button v-else-if="state.hasMore && state.items.length" type="button" data-load-more @click="more">{{ t('setup.flows.showMore') }}</button>
    <AppModal ref="confirm" :title="t('setup.flowFailures.deleteTitle')" :busy="state.deleting" :error="state.deleteError" initial-focus="[data-initial]" @close="closeConfirm">
      <p>{{ t('setup.flowFailures.deleteConfirm', names(pending)) }}</p>
      <template #footer>
        <button type="button" data-initial :disabled="state.deleting" @click="closeConfirm">{{ t('action.cancel') }}</button>
        <button type="button" class="p-danger" :disabled="state.deleting" @click="confirmDelete">{{ t('setup.delete') }}</button>
      </template>
    </AppModal>
  </section>
</template>
<style scoped>
th, td { text-align: start; }
th[scope="row"] { font-weight: normal; }
.filter { display: flex; flex-wrap: wrap; align-items: center; gap: .5rem; }
.message { overflow-wrap: anywhere; }
</style>
