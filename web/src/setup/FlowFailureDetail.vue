<script setup lang="ts">
// One failed flow interview: a full-page modal over the list (docs/ui-ux.md). It shows the entry the list
// holds, or fetches it when the list doesn't hold it, as when opened directly by its link. It closes from its X, Escape or the footer's Close.
import { computed, onBeforeUnmount, reactive, watch } from 'vue';
import { t, language, languages } from '../i18n';
import { useRouteModal } from '../app/route-modal.ts';
import { usePageUpdate } from '../app/page-update.ts';
import AppModal from '../app/AppModal.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import RequestError from '../app/RequestError.vue';
import { FlowFailureState, FlowFailuresState, acquireFlowFailures, emailStatusKey, failureTime, releaseFlowFailures, sourceKey } from './flow-failures.ts';
const props = defineProps<{ id: string; state?: FlowFailuresState; detail?: FlowFailureState }>();
const list = props.state ?? acquireFlowFailures(t);
const state = reactive(props.detail ?? new FlowFailureState(t));
const { close } = useRouteModal();
onBeforeUnmount(() => { state.cancel(); if (!props.state) releaseFlowFailures(); });
const entry = computed(() => state.entry);
// The tab's title follows the modal's once a fetched entry answers.
const updatePage = usePageUpdate();
async function load() {
  const held = list.items.find(i => i.id === props.id);
  await state.load(props.id, held);
  if (!held) await updatePage();
}
watch(() => props.id, () => { if (!props.detail) void load(); }, { immediate: true });
const time = (value: string) => failureTime(value, languages.find(l => l.code === language.value)?.bcp47 ?? 'en-US');
</script>
<template>
  <AppModal size="full" :title="t(state.notFound ? 'app.notFound' : 'setup.flowFailures.detailTitle')" :title-detail="entry?.flow" open-on-mount @close="close()">
    <section :aria-busy="state.loading">
      <dl v-if="entry" class="failure-facts">
        <dt>{{ t('setup.flowFailures.time') }}</dt><dd><bdi>{{ time(entry.failedAt) }}</bdi></dd>
        <dt>{{ t('setup.flowFailures.flow') }}</dt><dd><bdi dir="ltr">{{ entry.flow }}</bdi></dd>
        <dt>{{ t('setup.flowFailures.versionLabel') }}</dt><dd>{{ entry.version }}</dd>
        <dt>{{ t('setup.flowFailures.element') }}</dt><dd><bdi v-if="entry.element" dir="ltr">{{ entry.element }}</bdi><template v-else>{{ t('setup.flowFailures.notStarted') }}</template></dd>
        <dt>{{ t('setup.flowFailures.elementKind') }}</dt><dd><bdi v-if="entry.elementKind" dir="ltr">{{ entry.elementKind }}</bdi><template v-else>{{ t('setup.flows.none') }}</template></dd>
        <dt>{{ t('setup.flowFailures.code') }}</dt><dd><bdi dir="ltr">{{ entry.code }}</bdi></dd>
        <dt>{{ t('setup.flowFailures.message') }}</dt><dd class="message"><bdi>{{ entry.message }}</bdi></dd>
        <dt>{{ t('setup.flowFailures.sourceLabel') }}</dt><dd>{{ t(sourceKey(entry.source)) }}</dd>
        <dt>{{ t('setup.flowFailures.record') }}</dt><dd><bdi v-if="entry.recordId" dir="ltr">{{ entry.recordId }}</bdi><template v-else>{{ t('setup.flows.none') }}</template></dd>
        <dt>{{ t('setup.flowFailures.runAs') }}</dt><dd><template v-if="entry.runAsName"><bdi>{{ entry.runAsName }}</bdi>{{ ' ' }}</template><bdi dir="ltr">{{ entry.runAs }}</bdi></dd>
        <dt>{{ t('setup.flowFailures.interview') }}</dt><dd><bdi dir="ltr">{{ entry.interviewGuid }}</bdi></dd>
        <dt>{{ t('setup.flowFailures.email') }}</dt><dd>{{ t(emailStatusKey(entry.emailStatus)) }}</dd>
        <dt>{{ t('setup.flowFailures.entryId') }}</dt><dd><bdi dir="ltr">{{ entry.id }}</bdi></dd>
      </dl>
      <p v-else-if="state.error" role="alert" class="p-error"><RequestError :code="state.error" bare />
        <button type="button" @click="load()">{{ t('app.retry') }}</button></p>
      <template v-else-if="state.notFound"><p>{{ t('app.notFoundHint') }}</p><RouterLink to="/">{{ t('app.home') }}</RouterLink></template>
      <LoadingSpinner v-else />
    </section>
    <template #footer><button type="button" @click="close()">{{ t('action.close') }}</button></template>
  </AppModal>
</template>
<style scoped>
.failure-facts { display: grid; grid-template-columns: max-content 1fr; gap: .25rem 1rem; margin: 0; }
.failure-facts dt { font-weight: 600; }
.failure-facts dd { margin: 0; min-inline-size: 0; overflow-wrap: anywhere; }
.message { white-space: pre-wrap; }
</style>
