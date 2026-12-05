<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { t, language, languages } from '../i18n';
import { pathSteps, pathActions, nextFocus, stepButtonState, type Stage, leadPathSteps, type LeadStatus } from './path-state.ts';
import CloseStageDialog from './CloseStageDialog.vue';
const props = defineProps<{ stages: Stage[]; statuses?: LeadStatus[]; mode?: 'lead'; current: string; canEdit: boolean; busy: boolean; labels?: { value: string; label: string }[]; error?: string }>();
const emit = defineEmits<{ save: [stage: string]; dialogOpen: []; dialogClose: [] }>();
const steps = computed(() => props.mode === 'lead' ? leadPathSteps(props.statuses ?? [], props.current, props.labels) : pathSteps(props.stages, props.current, props.labels));
const selected = ref(props.current);
const dialog = ref<InstanceType<typeof CloseStageDialog>>();
const list = ref<HTMLOListElement>();
const rtl = computed(() => languages.find(l => l.code === language.value)?.direction === 'rtl');
watch(() => props.current, value => { selected.value = value; });
function choose(apiName: string, closed: boolean) {
  if (!props.canEdit) return;
  selected.value = apiName;
  if (closed && props.canEdit && !props.busy) dialog.value?.open();
}
function restoreFocus(target: string) {
  if (dialog.value?.close()) return;
  const index = steps.value.findIndex(step => step.apiName === target);
  list.value?.querySelectorAll('button')[index]?.focus();
}
defineExpose({ restoreFocus });
function focus(event: KeyboardEvent, index: number) {
  if (!['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown'].includes(event.key)) return;
  event.preventDefault();
  list.value?.querySelectorAll('button')[nextFocus(index, event.key, steps.value.length, rtl.value)]?.focus();
}
</script>
<template>
  <section class="p-panel" :aria-label="t('path.label')" :aria-busy="busy" :dir="rtl ? 'rtl' : 'ltr'">
    <ol ref="list">
      <li v-for="(step, index) in steps" :key="step.apiName" :data-state="step.state">
        <button type="button" :aria-current="step.apiName === current ? 'step' : undefined" v-bind="stepButtonState(step, selected, canEdit)" @click="choose(step.apiName, step.state === 'closed')" @keydown="focus($event, index)">
          <bdi>{{ step.collapsedClosed ? t('path.closed') : step.label }}</bdi>
        </button>
      </li>
    </ol>
    <button v-for="action in pathActions(steps, selected, canEdit)" :key="action.key" data-path-action type="button" :disabled="busy" @click="action.target === null ? dialog?.open() : emit('save', action.target)">{{ t(action.key) }}</button>
    <CloseStageDialog v-if="canEdit && mode !== 'lead'" ref="dialog" :stages="stages" :labels="labels" :busy="busy" :error="error" @confirm="emit('save', $event)" @open="emit('dialogOpen')" @close="emit('dialogClose')" />
  </section>
</template>
<style scoped>
ol { display: flex; flex-wrap: wrap; gap: .5rem; list-style-position: inside; padding-inline-start: 1rem; }
li { padding: .25rem; border-block-end: .2rem solid var(--p-rule); }
li[data-state=current] { border-color: currentColor; font-weight: bold; }
li[data-state=complete] { border-block-end-style: double; }
button { font: inherit; color: inherit; background: var(--p-bg); border: 1px solid var(--p-rule); padding: .5rem; }
button:focus-visible { outline: 2px solid currentColor; outline-offset: 2px; }
</style>
