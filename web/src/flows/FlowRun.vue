<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { t } from '../i18n';
import AppModal from '../app/AppModal.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import ErrorText from '../app/ErrorText.vue';
import { layers, useRouteModal } from '../app/route-modal.ts';
import { useModalLeaveGuard } from '../app/modal-leave-guard.ts';
import { updatePage } from '../app/route-guard.ts';
import { onSessionEnded } from '../session.ts';
import LeaveDialog from '../records/LeaveDialog.vue';
import PauseDialog from './PauseDialog.vue';
import RichText from './RichText.vue';
import ScreenField from './ScreenField.vue';
import { currentPausedFlows } from './paused-flows-state.ts';
import { blurCode, newRequestId, ScreenRunState } from './screen-run-state.ts';
import type { FieldError, FieldView, ScreenRun } from './screen-flows-api.ts';
defineProps<{ name?: string; id?: string }>();
const router = useRouter(), route = useRoute(), modal = useRouteModal();
const body = ref<HTMLElement>(), pauseDialog = ref<InstanceType<typeof PauseDialog>>(), leave = ref<InstanceType<typeof LeaveDialog>>();
const nextButton = ref<HTMLButtonElement>(), closeButton = ref<HTMLButtonElement>();
const local = ref<Record<string, FieldError>>(Object.create(null));
const startPath = ref('');
let replacing = '', sessionEnded = false;
onBeforeUnmount(onSessionEnded(() => { sessionEnded = true; }));
async function started(run: ScreenRun) {
  replacing = '/flow-run/' + encodeURIComponent(run.id);
  try { await router.replace({ path: replacing, state: { flowStartPath: startPath.value, flowRequestId: null } }); }
  finally { replacing = ''; }
}
const state = ref(new ScreenRunState(started));
type Control = InstanceType<typeof ScreenField>;
const controls = new Map<string, Control>();
function register(name: string, control: Control | null) {
  if (control) controls.set(name, control);
  else controls.delete(name);
}
const visible = computed(() => state.value.visible);
const screen = computed(() => state.value.run?.screen);
const locked = computed(() => state.value.busy || state.value.canRetry);
const specific = ['RUN_GONE', 'STALE_REVISION', 'INVALID_ANSWERS', 'FLOW_UNAVAILABLE'];
function validate(f: FieldView) {
  if (locked.value) return;
  const code = blurCode(f, state.value.answers[f.name]);
  if (code) local.value[f.name] = { code, field: f.name, message: '' };
  else delete local.value[f.name];
}
async function confirmClose() {
  if (state.value.busy) return false;
  if (!state.value.closePrompt) return true;
  if (!await leave.value?.ask()) return false;
  await state.value.discard();
  return !state.value.error || state.value.resumed;
}
const guard = useModalLeaveGuard({
  dirty: () => state.value.busy || !!state.value.closePrompt,
  skip: () => !!replacing || sessionEnded,
  requestClose: confirmClose,
  close: modal.close,
});
async function close() { if (await confirmClose()) await guard.discard(); }
async function action(fn: () => Promise<void>, finishing = false) {
  const previous = state.value.run;
  local.value = Object.create(null);
  await fn();
  const run = state.value.run;
  if (previous?.status === 'running' && run?.status === 'paused') void currentPausedFlows()?.load(true);
  const under = layers.value;
  const hasPage = under && (under.detail || under.page !== '/' || router.options.history.state.back === '/');
  if (finishing && run?.status === 'finished' && (run.recordId || hasPage)) {
    await guard.discard();
    return;
  }
  await nextTick();
  if (!body.value) return;
  const inputs = run?.screen?.fields.filter(f => f.type !== 'displayText' && visible.value.has(f.name)) ?? [];
  if (run !== previous) local.value = Object.create(null);
  const first = state.value.error === 'INVALID_ANSWERS' ? inputs.find(f => state.value.errors[f.name]) :
    run !== previous ? inputs[0] : undefined;
  if (first) controls.get(first.name)?.focus();
  else if (run !== previous) (nextButton.value ?? closeButton.value)?.focus();
  updatePage(document, true);
}
watch(() => route.fullPath, async () => {
  if (route.path === replacing || !/^\/flow(?:-run)?\//.test(route.path)) return;
  state.value = new ScreenRunState(started);
  if (route.path.startsWith('/flow/')) {
    startPath.value = route.fullPath;
    // A reload while the first reply is in flight must repeat the same start.
    const entry = router.options.history;
    const requestId = typeof entry.state.flowRequestId === 'string' ? entry.state.flowRequestId : newRequestId();
    entry.replace(route.fullPath, { ...entry.state, flowRequestId: requestId });
    await action(() => state.value.start(String(route.params.name), { ...route.query }, requestId));
  } else {
    const original = router.options.history.state.flowStartPath;
    startPath.value = typeof original === 'string' && original.startsWith('/flow/') ? original : '';
    const id = String(route.params.id);
    const opening = currentPausedFlows()?.takeOpening(id);
    await action(async () => {
      if (opening) state.value = opening;
      else await state.value.open(id);
    });
  }
}, { immediate: true });
async function retry() {
  const wasRunning = state.value.run?.status === 'running';
  await action(() => state.value.retry(), wasRunning);
  if (wasRunning && !state.value.run && !state.value.error) await guard.discard();
}
</script>
<template>
  <AppModal :title="state.run ? '' : t('screenFlow.title')" :title-detail="state.run?.flowLabel"
    :busy="state.busy" open-on-mount @close="close">
    <div ref="body" :aria-busy="state.busy && !state.run">
      <LoadingSpinner v-if="state.busy && !state.run" />
      <template v-if="screen && state.run">
        <template v-for="field in screen.fields" :key="state.run.revision + '-' + field.name">
          <ScreenField :hidden="!visible.has(field.name)" :ref="el => register(field.name, el as Control | null)"
            v-model="state.answers[field.name]" :field="field"
            :run-id="state.run.id" :disabled="locked" :error="state.errors[field.name] || local[field.name]" @blur="validate(field)" />
        </template>
      </template>
      <template v-else-if="state.run?.status === 'paused'">
        <p>{{ t('screenFlow.paused') }}</p><RichText :nodes="state.run.pausedText" />
      </template>
      <p v-else-if="state.run?.status === 'finished'">{{ t('screenFlow.finished') }}</p>
      <p v-else-if="state.run?.status === 'failed'" role="alert">{{ t('screenFlow.failed') }}</p>
      <p v-if="state.error" role="alert" class="p-error">
        <template v-if="specific.includes(state.error)">{{ t('screenFlow.' + state.error) }}</template>
        <ErrorText v-else :code="state.error" />
      </p>
    </div>
    <template #footer>
      <button v-if="screen?.pause" class="pause" type="button" :disabled="locked" @click="pauseDialog?.open()">{{ t('screenFlow.pause') }}</button>
      <button v-if="screen?.back" type="button" :disabled="locked" @click="action(() => state.previous())">{{ t('screenFlow.previous') }}</button>
      <button v-if="screen" ref="nextButton" class="p-primary" type="button" :disabled="locked" @click="action(() => state.next(), true)">{{ t(screen.last ? 'screenFlow.finish' : 'recordType.next') }}</button>
      <button v-if="state.canRetry" type="button" :disabled="state.busy" @click="retry">{{ t('app.retry') }}</button>
      <button v-if="state.run?.status === 'finished' && startPath" type="button" :disabled="state.busy" @click="router.replace(startPath)">{{ t('screenFlow.again') }}</button>
      <button v-if="!screen" ref="closeButton" type="button" :disabled="state.busy" @click="close">{{ t('action.close') }}</button>
    </template>
  </AppModal>
  <PauseDialog ref="pauseDialog" @pause="reason => action(() => state.pause(reason))" />
  <LeaveDialog ref="leave" :title="t('screenFlow.closeTitle')" :hint="t('screenFlow.close.' + (state.closePrompt ?? 'discard'))" />
</template>
<style scoped>
.pause { margin-inline-end: auto; }
</style>
