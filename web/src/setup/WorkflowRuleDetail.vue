<script setup lang="ts">
// Inspect a workflow rule, change its activation, and manage scheduled work.
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue';
import { t } from '../i18n';
import { ApiError } from '../api.ts';
import { bootstrap, sessionDateFormat } from '../session.ts';
import { useRouteModal } from '../app/route-modal.ts';
import AppModal from '../app/AppModal.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import RequestError from '../app/RequestError.vue';
import { criterionLine } from './assignment-rule-state.ts';
import { workflowApi, type RuleDetail, type WorkflowItem, type WorkflowReport } from './workflow-rules-api.ts';
import { actionText, groups, label, reasonText, locale, workflowLabel, workflowFailure } from './workflow-rule-state.ts';

const props = defineProps<{ id: string }>();
const { close } = useRouteModal();
const rule = ref<RuleDetail>(), refusal = ref<WorkflowReport>();
const loading = ref(false), busy = ref(false), error = ref(''), actionError = ref(''), deleteError = ref('');
const pending = ref<WorkflowItem>(), confirm = ref<InstanceType<typeof AppModal>>(), workHeading = ref<HTMLElement>();
const missingRecord = ref(false);
const userLocale = ref<string>();
let version = 0;
async function load(refresh = false) {
  const token = ++version;
  closeConfirm();
  if (!refresh) rule.value = undefined;
  refusal.value = undefined; missingRecord.value = false;
  error.value = actionError.value = ''; busy.value = false; loading.value = true;
  try {
    const [result, user] = await Promise.all([workflowApi.get(props.id), bootstrap()]);
    if (version !== token) return;
    userLocale.value = user?.locale?.replace('_', '-');
    rule.value = result;
  } catch (e) {
    if (version === token) {
      rule.value = undefined;
      missingRecord.value = e instanceof ApiError && e.status === 404;
      error.value = workflowFailure(e);
    }
  } finally { if (token === version) loading.value = false; }
}
watch(() => props.id, () => load(), { immediate: true });
onBeforeUnmount(() => { version++; });
async function toggle() {
  if (busy.value || !rule.value) return;
  const token = version;
  busy.value = true; refusal.value = undefined; actionError.value = '';
  try {
    const result = await workflowApi.toggle(props.id, rule.value.active);
    if (version === token) rule.value = result;
  } catch (e) {
    if (version !== token) return;
    if (e instanceof ApiError && e.workflowReport) refusal.value = e.workflowReport;
    else actionError.value = workflowFailure(e);
  } finally { if (token === version) busy.value = false; }
}
function ask(item: WorkflowItem) {
  if (loading.value || busy.value) return;
  pending.value = item; deleteError.value = ''; confirm.value?.open();
}
function closeConfirm() { confirm.value?.close(); pending.value = undefined; }
function cancelDelete() {
  closeConfirm();
  void load(true);
}
async function remove() {
  if (!pending.value || busy.value || !rule.value) return;
  const id = pending.value.id, token = version;
  busy.value = true; deleteError.value = '';
  try {
    await workflowApi.remove(props.id, id);
    if (version !== token) return;
    closeConfirm();
    rule.value.items = rule.value.items.filter(i => i.id !== id);
    await nextTick(); workHeading.value?.focus();
    await load(true);
  } catch (e) {
    if (version === token) deleteError.value = e instanceof ApiError && e.status === 409 ? workflowLabel('runningDelete') : workflowFailure(e);
  } finally { if (token === version) busy.value = false; }
}
const dateFormat = computed(() => sessionDateFormat(userLocale.value || locale(), { dateStyle: 'medium', timeStyle: 'short' }));
const findings = computed(() => refusal.value?.reasons ?? rule.value?.report.reasons ?? []);
</script>
<template>
  <AppModal size="full" :title="missingRecord ? t('app.notFound') : rule?.name || id" :busy="busy" :error="actionError" open-on-mount @close="close()">
    <section tabindex="0" :aria-label="rule?.name || id" :aria-busy="loading">
      <LoadingSpinner v-if="loading && !rule" />
      <p v-if="error" class="p-error" role="alert"><RequestError :code="error" bare /> <button @click="load()">{{ t('app.retry') }}</button></p>
      <template v-if="rule">
        <div v-if="findings.length" :role="refusal ? 'alert' : undefined">
          <p :class="{ 'p-error': refusal }">{{ t(refusal ? 'setup.assignmentRules.refused' : 'setup.assignmentRules.cannotActivate', {count: findings.length}) }}</p>
          <ul><li v-for="(finding, i) in findings" :key="i"><bdi>{{ finding.action }}</bdi> <bdi>{{ reasonText(finding.code, finding.message) }}</bdi></li></ul>
        </div>
        <p v-else>{{ t('setup.assignmentRules.canRun') }}</p>
        <dl><dt>{{ t('setup.object') }}</dt><dd><bdi>{{ rule.object }}</bdi></dd>
          <dt>{{ t('setup.assignmentRules.active') }}</dt><dd>{{ t(rule.active ? 'setup.yes' : 'setup.no') }}</dd>
          <dt>{{ t('setup.assignmentRules.declared') }}</dt><dd>{{ t(rule.declaredActive ? 'setup.yes' : 'setup.no') }}</dd>
          <dt>{{ workflowLabel('triggerLabel') }}</dt><dd>{{ label('trigger', rule.trigger) }}</dd></dl>
        <h3>{{ t('setup.assignmentRules.criteria') }}</h3>
        <code v-if="rule.formula" dir="ltr">{{ rule.formula }}</code>
        <ol v-if="rule.criteria.length"><li v-for="(criterion, i) in rule.criteria" :key="i"><bdi dir="ltr">{{ criterionLine(criterion) }}</bdi></li></ol>
        <p v-if="rule.booleanFilter">{{ t('setup.assignmentRules.filterLogic') }} <bdi dir="ltr">{{ rule.booleanFilter }}</bdi></p>
        <section v-for="group in groups(rule)" :key="group.id">
          <h3>{{ group.title }}</h3>
          <ul><li v-for="(a, i) in group.actions" :key="i"><bdi>{{ a.name }}</bdi> — <bdi>{{ actionText(a) }}</bdi>
            <p v-if="!a.runs">{{ workflowLabel('omitted') }}{{ ' ' }}<bdi>{{ reasonText(a.code, a.message) }}</bdi></p>
            <p v-if="a.notificationNotSent">{{ workflowLabel('reason.notification-not-sent') }}</p>
          </li></ul>
        </section>
        <h3 ref="workHeading" tabindex="-1">{{ t('setup.flows.scheduled') }}</h3>
        <div v-if="rule.items.length" class="p-table-wrap"><table><caption>{{ t('setup.flows.scheduled') }}</caption>
          <thead><tr><th v-for="key in ['scheduledRecord','scheduledDue','status','scheduledAttempts','scheduledError']" :key="key" scope="col">{{ t('setup.flows.' + key) }}</th>
            <th scope="col">{{ t('setup.actions') }}</th></tr></thead>
          <tbody><tr v-for="item in rule.items" :key="item.id"><th scope="row"><bdi dir="ltr">{{ item.recordId }}</bdi></th>
            <td><time :datetime="item.dueAt">{{ dateFormat.format(new Date(item.dueAt)) }}</time></td>
            <td>{{ t('setup.flows.scheduledState.' + item.state) }}</td><td>{{ item.attempts }}</td><td><bdi>{{ item.error }}</bdi></td>
            <td><button :aria-disabled="busy || loading" :aria-label="t('setup.flows.scheduledDeleteNamed', {name: item.recordId})" @click="ask(item)">{{ t('setup.delete') }}</button></td>
          </tr></tbody></table></div>
        <p v-else>{{ t('setup.flows.scheduledEmpty') }}</p>
      </template>
      <LoadingSpinner v-if="loading && rule" inline />
    </section>
    <AppModal ref="confirm" :title="t('setup.flows.scheduledDeleteTitle')" :busy="busy" :error="deleteError" initial-focus="[data-safe]" @close="cancelDelete">
      <p>{{ workflowLabel('confirmDelete', { name: pending?.recordId || '' }) }}</p>
      <template #footer><button data-safe :disabled="busy" @click="cancelDelete">{{ t('action.cancel') }}</button>
        <button class="p-danger" :disabled="busy" @click="remove">{{ t('setup.delete') }}</button></template>
    </AppModal>
    <template #footer><button :disabled="busy" @click="close()">{{ t('action.close') }}</button>
      <button v-if="rule" :disabled="busy || loading" @click="toggle">{{ t(rule.active ? 'setup.assignmentRules.deactivate' : 'setup.assignmentRules.activate') }}</button></template>
  </AppModal>
</template>
<style scoped>
th, td { text-align: start; }
dt { font-weight: 600; }
dd { margin-inline-start: 0; }
code { overflow-wrap: anywhere; }
</style>
