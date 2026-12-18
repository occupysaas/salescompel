<script setup lang="ts">
// One Lead assignment rule: a full-page modal over Setup → Assignment rules (docs/ui-ux.md) with its entries in
// order and what the support check found in each. It closes from its X, Escape or the footer's actions.
import { computed, onBeforeUnmount, reactive, useId, watch } from 'vue';
import { t } from '../i18n';
import { useRouteModal } from '../app/route-modal.ts';
import AppModal from '../app/AppModal.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import RequestError from '../app/RequestError.vue';
import { AssignmentRuleDetailState, criterionLine, entryFindings } from './assignment-rule-state.ts';
const props = defineProps<{ id: string; state?: AssignmentRuleDetailState }>();
const state = reactive(props.state ?? new AssignmentRuleDetailState(t));
const { close } = useRouteModal();
const why = `${useId()}-why`;
watch(() => props.id, id => { if (!props.state) void state.load(id); }, { immediate: true });
onBeforeUnmount(() => state.cancel());
const title = computed(() => state.rule?.name || props.id);
const report = computed(() => state.rule?.report ?? null);
const ruleFindings = computed(() => entryFindings(report.value, 0));
const yesNo = (value: boolean) => t(value ? 'setup.yes' : 'setup.no');
const assigneeType = (type: string) => type === 'User' ? t('setup.assignmentRules.typeUser') : type === 'Queue' ? t('setup.assignmentRules.typeQueue') : type;
</script>
<template>
  <AppModal size="full" :title="title" :busy="state.busy" :error="state.actionError" open-on-mount @close="close()">
    <section :aria-busy="state.loading">
      <p v-if="state.loadError" role="alert" class="p-error"><RequestError :code="state.loadError" bare />
        <button type="button" @click="state.load(id)">{{ t('app.retry') }}</button></p>
      <LoadingSpinner v-if="state.loading" />
      <template v-else-if="state.rule">
        <dl class="rule-facts">
          <dt>{{ t('setup.assignmentRules.name') }}</dt><dd><bdi>{{ state.rule.name }}</bdi></dd>
          <dt>{{ t('setup.assignmentRules.active') }}</dt><dd>{{ yesNo(state.rule.active) }}</dd>
          <dt>{{ t('setup.assignmentRules.declared') }}</dt><dd>{{ yesNo(state.rule.declaredActive) }}</dd>
        </dl>
        <p v-if="state.rule.report.runs">{{ t('setup.assignmentRules.canRun') }}</p>
        <p v-else :id="why">{{ t('setup.assignmentRules.cannotActivate', { count: state.rule.report.reasons.length }) }}<template
          v-for="(reason, i) in state.rule.report.reasons" :key="i">{{ ' ' }}<bdi>{{ reason.message }}</bdi></template></p>
        <ul v-if="ruleFindings.reasons.length || ruleFindings.warnings.length" class="findings" data-entry-findings="0">
          <li v-for="(reason, i) in ruleFindings.reasons" :key="`r${i}`"><strong>{{ t('setup.assignmentRules.blocker') }}</strong>{{ ' ' }}<bdi>{{ reason.message }}</bdi></li>
          <li v-for="(warning, i) in ruleFindings.warnings" :key="`w${i}`"><strong>{{ t('setup.assignmentRules.warning') }}</strong>{{ ' ' }}<bdi>{{ warning.message }}</bdi></li>
        </ul>
        <h3>{{ t('setup.assignmentRules.entries') }}</h3>
        <p v-if="!state.entries.length">{{ t('setup.assignmentRules.noEntries') }}</p>
        <ol class="rule-entries">
          <li v-for="entry in state.entries" :key="entry.order" :data-entry="entry.order">
            <h4>{{ t('setup.assignmentRules.entry', { order: entry.order }) }}</h4>
            <dl class="rule-facts">
              <dt>{{ t('setup.assignmentRules.assignedTo') }}</dt><dd><bdi>{{ entry.assignedToName || entry.assignedTo }}</bdi></dd>
              <dt>{{ t('setup.assignmentRules.assigneeType') }}</dt><dd><bdi>{{ assigneeType(entry.assignedToType) }}</bdi></dd>
              <template v-if="entry.formula">
                <dt>{{ t('setup.assignmentRules.formula') }}</dt><dd><code dir="ltr">{{ entry.formula }}</code></dd>
              </template>
              <template v-else>
                <dt>{{ t('setup.assignmentRules.criteria') }}</dt>
                <dd>
                  <ul v-if="entry.criteria.length" class="criteria"><li v-for="(c, i) in entry.criteria" :key="i"><bdi dir="ltr">{{ criterionLine(c) }}</bdi></li></ul>
                  <p v-if="entry.criteria.length && entry.booleanFilter">{{ t('setup.assignmentRules.filterLogic') }}{{ ' ' }}<bdi dir="ltr">{{ entry.booleanFilter }}</bdi></p>
                  <template v-if="!entry.criteria.length">{{ t('setup.assignmentRules.matchesAll') }}</template>
                </dd>
              </template>
            </dl>
            <p v-if="entry.template">{{ t('setup.assignmentRules.templateNote') }}</p>
            <ul v-if="entryFindings(report, entry.order).reasons.length || entryFindings(report, entry.order).warnings.length" class="findings">
              <li v-for="(reason, i) in entryFindings(report, entry.order).reasons" :key="`r${i}`"><strong>{{ t('setup.assignmentRules.blocker') }}</strong>{{ ' ' }}<bdi>{{ reason.message }}</bdi></li>
              <li v-for="(warning, i) in entryFindings(report, entry.order).warnings" :key="`w${i}`"><strong>{{ t('setup.assignmentRules.warning') }}</strong>{{ ' ' }}<bdi>{{ warning.message }}</bdi></li>
            </ul>
          </li>
        </ol>
        <div v-if="state.refusal" role="alert" class="p-error refusal">
          <p>{{ t('setup.assignmentRules.refused', { count: state.refusal.reasons.length }) }}</p>
          <ul><li v-for="(reason, i) in state.refusal.reasons" :key="i"><template v-if="reason.entry"><strong>{{ t('setup.assignmentRules.entry', { order: reason.entry }) }}</strong>{{ ' ' }}</template><bdi>{{ reason.message }}</bdi></li></ul>
        </div>
      </template>
    </section>
    <template #footer>
      <button v-if="state.rule && !state.rule.active" type="button" :disabled="!state.rule.report.runs || state.busy"
        :aria-describedby="state.rule.report.runs ? undefined : why" @click="state.activate()">{{ t('setup.assignmentRules.activate') }}</button>
      <button v-if="state.rule?.active" type="button" :disabled="state.busy" @click="state.deactivate()">{{ t('setup.assignmentRules.deactivate') }}</button>
      <button type="button" :disabled="state.busy" @click="close()">{{ t('action.close') }}</button>
    </template>
  </AppModal>
</template>
<style scoped>
.rule-facts { display: grid; grid-template-columns: max-content 1fr; gap: .25rem 1rem; margin: 0 0 1rem; }
.rule-facts dt { font-weight: 600; }
.rule-facts dd { margin: 0; }
.rule-entries { list-style: none; padding: 0; margin: 0; display: grid; gap: 1rem; }
.rule-entries > li { border-block-start: 1px solid var(--p-hair, currentColor); padding-block-start: .75rem; }
h4 { margin: 0 0 .5rem; }
.criteria, .findings, .refusal ul { margin: 0 0 .5rem; padding-inline-start: 1.25rem; }
.criteria + p { margin: 0; }
code { overflow-wrap: anywhere; }
.refusal { padding-block: .75rem; }
</style>
