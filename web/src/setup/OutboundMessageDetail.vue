<script setup lang="ts">
// One outbound message: a full-page modal over Setup → Outbound messages (docs/ui-ux.md). It shows the definition as
// deployed, why the message can't be sent, what uses it, and downloads its WSDL. The switch works as in the list. It
// closes from its X, Escape or the footer's Close.
import { computed, onBeforeUnmount, ref, useId, watch } from 'vue';
import { t } from '../i18n';
import { useRouteModal } from '../app/route-modal.ts';
import { usePageUpdate } from '../app/page-update.ts';
import AppModal from '../app/AppModal.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import RequestError from '../app/RequestError.vue';
import OutboundSwitchModal from './OutboundSwitchModal.vue';
import { saveBlob } from './external-services-api.ts';
import { isolate, messageFailure, messageGone, messageName, outboundFailure, sentFields, switchChoice, wsdlFailure, wsdlFile } from './outbound-messages.ts';
import { outboundMessagesApi, type OutboundFlow, type OutboundMessageDetail, type OutboundMessagesApi } from './outbound-messages-api.ts';
import { reasonText } from './workflow-rule-state.ts';
const props = defineProps<{ id: string; api?: OutboundMessagesApi }>();
const api = props.api ?? outboundMessagesApi();
const switchId = useId(), hintId = useId();
const { close } = useRouteModal();
const detail = ref<OutboundMessageDetail | null>(null);
const loading = ref(false), loadError = ref(''), notFound = ref(false), busy = ref(false), actionError = ref('');
const turnOn = ref<InstanceType<typeof OutboundSwitchModal>>();
let version = 0;
onBeforeUnmount(() => { version++; });
// The tab's title follows the modal's after every load.
const updatePage = usePageUpdate();
async function load() {
  const v = ++version;
  detail.value = null; loading.value = true; loadError.value = ''; actionError.value = ''; notFound.value = false;
  try { const d = await api.get(props.id); if (v === version) detail.value = d; }
  catch (e) {
    if (v !== version) return;
    if (messageGone(e)) notFound.value = true;
    else loadError.value = outboundFailure(e, t);
  } finally { if (v === version) loading.value = false; }
  if (v === version) await updatePage();
}
watch(() => props.id, () => { void load(); }, { immediate: true });
const title = computed(() => t(notFound.value ? 'app.notFound' : 'setup.outbound.detailTitle'));
const enc = encodeURIComponent;
const yesNo = (v: boolean) => t(v ? 'setup.yes' : 'setup.no');
const activeText = (v: boolean) => t(v ? 'setup.outbound.active' : 'setup.outbound.notActive');
const flowText = (f: OutboundFlow) => [t('setup.outbound.version', { version: f.version }), activeText(f.active),
  ...(f.waiting ? [t('setup.outbound.waitingWork')] : [])].join(', ');
async function toggle(event: Event) {
  const d = detail.value;
  if (!d) return;
  const choice = switchChoice(event, d.sending);
  if (!choice || busy.value) return;
  actionError.value = '';
  if (choice === 'on') { turnOn.value?.open(d); return; }
  const v = version;
  busy.value = true;
  try { const changed = await api.setSending(d.id, false); if (v === version) detail.value = changed; }
  catch (e) { if (v === version) refused(e, messageFailure(e, t)); }
  finally { busy.value = false; }
}
async function download() {
  const d = detail.value;
  if (!d) return;
  const v = version;
  actionError.value = '';
  try { const file = await api.wsdl(d.id); if (v === version) saveBlob(file, wsdlFile(d.name)); }
  catch (e) { if (v === version) refused(e, wsdlFailure(e, t)); }
}
/** A message that no longer exists shows as such; any other refusal shows beside the detail. */
function refused(e: unknown, text: string) {
  if (messageGone(e)) void load();
  else actionError.value = text;
}
</script>
<template>
  <AppModal size="full" :title="title" :title-detail="detail?.name" :busy="busy" :error="actionError" open-on-mount @close="close()">
    <section :aria-busy="loading">
      <p v-if="loadError" role="alert" class="p-error"><RequestError :code="loadError" bare />
        <button type="button" @click="load()">{{ t('app.retry') }}</button></p>
      <template v-else-if="notFound"><p>{{ t('app.notFoundHint') }}</p><RouterLink to="/">{{ t('app.home') }}</RouterLink></template>
      <LoadingSpinner v-else-if="!detail" />
      <template v-else>
        <div class="switch">
          <input :id="switchId" type="checkbox" role="switch" :checked="detail.sending" :aria-disabled="busy || undefined" @change="toggle($event)" />
          <label :for="switchId">{{ t('setup.outbound.switchOf', { name: isolate(messageName(detail)) }) }}</label>
        </div>
        <dl class="facts">
          <dt>{{ t('setup.outbound.label') }}</dt><dd data-fact="label"><bdi>{{ detail.label }}</bdi></dd>
          <dt>{{ t('setup.outbound.description') }}</dt><dd data-fact="description"><bdi>{{ detail.description }}</bdi></dd>
          <dt>{{ t('setup.object') }}</dt><dd data-fact="object"><bdi dir="ltr">{{ detail.object }}</bdi></dd>
          <dt>{{ t('setup.outbound.endpoint') }}</dt><dd data-fact="endpoint"><bdi dir="ltr">{{ detail.endpoint }}</bdi></dd>
          <dt>{{ t('setup.outbound.user') }}</dt><dd data-fact="user"><bdi dir="ltr">{{ detail.user }}</bdi></dd>
          <dt>{{ t('setup.outbound.apiVersion') }}</dt><dd data-fact="apiVersion"><bdi dir="ltr">{{ detail.apiVersion }}</bdi></dd>
          <dt>{{ t('setup.outbound.fields') }}</dt><dd data-fact="fields"><bdi dir="ltr">{{ sentFields(detail.fields).join(', ') }}</bdi></dd>
          <dt>{{ t('setup.outbound.sessionId') }}</dt><dd data-fact="sessionId">{{ yesNo(detail.includeSessionId) }} — {{ t('setup.outbound.sessionIdNote') }}</dd>
          <dt>{{ t('setup.outbound.keepFailures') }}</dt><dd data-fact="keepFailures">{{ yesNo(detail.useDeadLetterQueue) }} — {{ t('setup.outbound.keepFailuresNote') }}</dd>
          <dt>{{ t('setup.outbound.protected') }}</dt><dd data-fact="protected">{{ yesNo(detail.protected) }}</dd>
        </dl>
        <template v-if="detail.problems.length">
          <h3>{{ t('setup.outbound.problems') }}</h3>
          <ul data-problems><li v-for="(problem, i) in detail.problems" :key="i"><bdi>{{ reasonText(problem.code, problem.message) }}</bdi></li></ul>
        </template>
        <p v-else-if="detail.runs">{{ t('setup.outbound.noProblems') }}</p>
        <p class="download">
          <button type="button" data-download :disabled="!detail.runs" :aria-describedby="detail.runs ? undefined : hintId" @click="download">{{ t('setup.outbound.download') }}</button>
          <span v-if="!detail.runs" :id="hintId">{{ t('setup.outbound.noWsdl') }}</span>
        </p>
        <h3>{{ t('setup.outbound.rules') }}</h3>
        <ul v-if="detail.rules.length" data-rules><li v-for="rule in detail.rules" :key="rule.id">
          <RouterLink :to="`/setup/workflow-rules/${enc(rule.id)}`"><bdi>{{ rule.name }}</bdi></RouterLink> — {{ activeText(rule.active) }}</li></ul>
        <p v-else>{{ t('setup.outbound.noRules') }}</p>
        <h3>{{ t('setup.outbound.flows') }}</h3>
        <ul v-if="detail.flows.length" data-flows><li v-for="flow in detail.flows" :key="`${flow.name}-${flow.version}`">
          <RouterLink :to="`/setup/flows/${enc(flow.name)}`"><bdi dir="ltr">{{ flow.name }}</bdi></RouterLink> — {{ flowText(flow) }}</li></ul>
        <p v-else>{{ t('setup.outbound.noFlows') }}</p>
      </template>
    </section>
    <template #footer><button type="button" :disabled="busy" @click="close()">{{ t('action.close') }}</button></template>
  </AppModal>
  <OutboundSwitchModal ref="turnOn" :api="api" @changed="detail = $event" @gone="load()" />
</template>
<style scoped>
.switch label { margin-inline-start: .35rem; }
.facts { display: grid; grid-template-columns: max-content 1fr; gap: .25rem 1rem; margin: 1rem 0; }
.facts dt { font-weight: 600; }
.facts dd { margin: 0; min-inline-size: 0; overflow-wrap: anywhere; }
.download { display: flex; align-items: center; flex-wrap: wrap; gap: .5rem; }
</style>
