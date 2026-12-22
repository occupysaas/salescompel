<script setup lang="ts">
// One flow: a full-page modal over Setup → Flows (docs/ui-ux.md) with its versions, newest first, and
// what the support check found in each. It closes from its X, Escape or the footer's Close.
import { computed, onBeforeUnmount, reactive, ref, useId, watch } from 'vue';
import { t, language, languages } from '../i18n';
import { useRouteModal } from '../app/route-modal.ts';
import { loadMore } from '../app/load-more-focus.ts';
import AppModal from '../app/AppModal.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import RequestError from '../app/RequestError.vue';
import { FlowDetailState, flowType, groupReasons } from './flow-state.ts';
import FlowScheduled from './FlowScheduled.vue';
import type { FlowScheduledState } from './flow-scheduled.ts';
const props = defineProps<{ name: string; state?: FlowDetailState; scheduled?: FlowScheduledState }>();
const state = reactive(props.state ?? new FlowDetailState(t));
const { close } = useRouteModal();
const id = useId();
watch(() => props.name, name => { if (!props.state) void state.load(name); }, { immediate: true });
onBeforeUnmount(() => state.cancel());
const title = computed(() => state.flow?.label || state.flow?.apiName || props.name);
const locale = () => languages.find(l => l.code === language.value)?.bcp47 ?? 'en-US';
function deployed(value: string): string {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? '' : new Intl.DateTimeFormat(locale(), { dateStyle: 'medium', timeStyle: 'short' }).format(date);
}
const why = (n: number) => `${id}-v${n}-why`;
const versionList = ref<HTMLElement>();
// Showing more is synchronous and keeps the button, so release its focus first: loadMore then
// moves focus to the first newly shown version (docs/ui-ux.md, "Loading").
const more = () => loadMore(versionList.value, { items: 'li[data-version]', button: '[data-load-more]' }, async () => {
  (document.activeElement as HTMLElement | null)?.blur();
  state.showMore();
});
</script>
<template>
  <AppModal size="full" :title="title" :busy="state.busy" :error="state.actionError" open-on-mount @close="close()">
    <section :aria-busy="state.loading">
      <p v-if="state.loadError" role="alert" class="p-error"><RequestError :code="state.loadError" bare />
        <button type="button" @click="state.load(name)">{{ t('app.retry') }}</button></p>
      <LoadingSpinner v-if="state.loading" />
      <template v-else-if="state.flow">
        <dl class="flow-facts">
          <dt>{{ t('setup.flows.label') }}</dt><dd><bdi>{{ state.flow.label }}</bdi></dd>
          <dt>{{ t('setup.flows.apiName') }}</dt><dd><bdi dir="ltr">{{ state.flow.apiName }}</bdi></dd>
          <template v-if="state.flow.description"><dt>{{ t('setup.description') }}</dt><dd><bdi>{{ state.flow.description }}</bdi></dd></template>
          <template v-if="state.flow.processType"><dt>{{ t('setup.flows.type') }}</dt><dd><bdi>{{ flowType(state.flow.processType, t) }}</bdi><template v-if="state.flow.triggerType">{{ ' · ' }}<bdi>{{ state.flow.triggerType }}</bdi></template></dd></template>
        </dl>
        <div ref="versionList">
          <h3>{{ t('setup.flows.versions') }}</h3>
          <p v-if="!state.versions.length">{{ t('setup.flows.noVersions') }}</p>
          <ol class="flow-versions">
            <li v-for="v in state.visible" :key="v.number" :data-version="v.number">
              <h4>{{ t('setup.flows.version', { number: v.number }) }}</h4>
              <dl class="flow-facts">
                <dt>{{ t('setup.flows.status') }}</dt><dd>{{ t(v.status === 'Active' ? 'setup.flows.active' : 'setup.flows.inactive') }}</dd>
                <dt>{{ t('setup.flows.declared') }}</dt><dd><bdi v-if="v.declaredStatus">{{ v.declaredStatus }}</bdi><template v-else>{{ t('setup.flows.none') }}</template></dd>
                <dt>{{ t('setup.flows.deployedBy') }}</dt><dd><bdi>{{ v.deployedBy }}</bdi></dd>
                <dt>{{ t('setup.flows.deployedAt') }}</dt><dd><bdi>{{ deployed(v.deployedAt) }}</bdi></dd>
              </dl>
              <p v-if="v.report.supported">{{ t('setup.flows.canRun') }}</p>
              <template v-else>
                <p :id="why(v.number)">{{ t('setup.flows.cannotActivate', { count: v.report.reasons.length }) }}</p>
                <div v-for="group in groupReasons(v.report.reasons)" :key="group.element" class="reason-group">
                  <h5><bdi dir="ltr">{{ group.element }}</bdi></h5>
                  <ul><li v-for="(reason, i) in group.reasons" :key="i"><strong><bdi>{{ reason.name }}</bdi></strong>{{ ' ' }}<bdi>{{ reason.message }}</bdi></li></ul>
                </div>
              </template>
              <button v-if="v.status !== 'Active'" type="button" :disabled="!v.report.supported || state.busy"
                :aria-describedby="v.report.supported ? undefined : why(v.number)"
                :title="v.report.supported ? undefined : t('setup.flows.cannotActivate', { count: v.report.reasons.length })" @click="state.activate(v.number)">{{ t('setup.flows.activate', { number: v.number }) }}</button>
            </li>
          </ol>
          <button v-if="state.hasMore" type="button" data-load-more @click="more">{{ t('setup.flows.showMore') }}</button>
        </div>
        <FlowScheduled :name="name" :state="scheduled" />
        <p><RouterLink :to="{ path: '/setup/flow-failures', query: { flow: state.flow.apiName } }">{{ t('setup.flowFailures.ofFlow') }}</RouterLink></p>
        <div v-if="state.refusal" role="alert" class="p-error refusal">
          <p>{{ t('setup.flows.refused', { number: state.refusedVersion, count: state.refusal.reasons.length }) }}</p>
          <div v-for="group in groupReasons(state.refusal.reasons)" :key="group.element" class="reason-group">
            <h4><bdi dir="ltr">{{ group.element }}</bdi></h4>
            <ul><li v-for="(reason, i) in group.reasons" :key="i"><strong><bdi>{{ reason.name }}</bdi></strong>{{ ' ' }}<bdi>{{ reason.message }}</bdi></li></ul>
          </div>
        </div>
      </template>
    </section>
    <template #footer>
      <button v-if="state.flow && state.flow.activeVersion !== null" type="button" :disabled="state.busy" @click="state.deactivate()">{{ t('setup.flows.deactivate') }}</button>
      <button type="button" :disabled="state.busy" @click="close()">{{ t('action.close') }}</button>
    </template>
  </AppModal>
</template>
<style scoped>
.flow-facts { display: grid; grid-template-columns: max-content 1fr; gap: .25rem 1rem; margin: 0 0 1rem; }
.flow-facts dt { font-weight: 600; }
.flow-facts dd { margin: 0; }
.flow-versions { list-style: none; padding: 0; margin: 0; display: grid; gap: 1rem; }
.flow-versions > li { border-block-start: 1px solid var(--p-hair, currentColor); padding-block-start: .75rem; }
h4, h5 { margin: 0 0 .5rem; }
.refusal h4 { font-size: inherit; }
.reason-group ul { margin: 0 0 .5rem; padding-inline-start: 1.25rem; }
.refusal { padding-block: .75rem; }
</style>
