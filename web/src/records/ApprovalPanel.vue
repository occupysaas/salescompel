<script setup lang="ts">
import ErrorText from '../app/ErrorText.vue';
import { useModalLeaveGuard } from '../app/modal-leave-guard.ts';
import { errorCode } from './record-data.ts';
import { computed, nextTick, reactive, ref, watch, onBeforeUnmount } from 'vue';
import { t, i18n } from '../i18n';
import AppModal from '../app/AppModal.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import { ApprovalState, type ApprovalAction } from './approval-state.ts';
const props = defineProps<{ object: string; id: string; state?: ApprovalState }>();
const emit = defineEmits<{ changed: [] }>();
const state = props.state ?? reactive(new ApprovalState());
watch(() => [props.object, props.id], () => { if (!props.state) void state.open(props.object, props.id); }, { immediate: true });
onBeforeUnmount(() => state.cancel());
// The modal exists only while open, so a closed panel adds no dialog.
const open = ref(false);
const action = ref<ApprovalAction>('Submit');
const comments = ref('');
const modal = ref<InstanceType<typeof AppModal>>();
const actor = ref(''), item = ref('');
const picking = ref(false), loadingUsers = ref(false);
const users = ref<{ id: string; name: string }[]>([]);
const dirty = computed(() => comments.value.length > 0 || !!actor.value);
useModalLeaveGuard({
  dirty: () => open.value && (dirty.value || state.busy),
  requestClose: async () => await modal.value?.requestClose() ?? false,
  close: async () => { open.value = false; },
});
let generation = 0;
async function pick() {
  const current = ++generation;
  picking.value = true;
  loadingUsers.value = true;
  try {
    const list = await state.users(action.value);
    if (current === generation) users.value = list;
  } catch (e) {
    if (current === generation) state.actionError = errorCode(e);
  } finally {
    if (current === generation) {
      loadingUsers.value = false;
      await nextTick();
      document.getElementById('approval-actor')?.focus();
    }
  }
}
const titles: Record<ApprovalAction, string> = { Reassign: 'approval.reassign', Submit: 'approval.submit', Approve: 'approval.approve', Reject: 'approval.reject', Removed: 'approval.recall' };
const statuses: Record<string, string> = { Started: 'approval.status.Started', Pending: 'approval.status.Pending', Approved: 'approval.status.Approved',
  Rejected: 'approval.status.Rejected', Removed: 'approval.status.Removed', Reassigned: 'approval.status.Reassigned', NoResponse: 'approval.status.NoResponse' };
const statusLabel = (s: string) => statuses[s] ? t(statuses[s]) : s;
const locale = () => String(i18n.global.locale.value).replace('_', '-');
const date = (v: string) => { const d = new Date(v); return v && !Number.isNaN(d.getTime()) ? new Intl.DateTimeFormat(locale(), { dateStyle: 'medium', timeStyle: 'short' }).format(d) : ''; };
function start(kind: ApprovalAction, id = '') {
  generation++;
  actor.value = ''; item.value = id; picking.value = false; users.value = [];
  action.value = kind; comments.value = ''; state.actionError = '';
  open.value = true;
  if (kind === 'Reassign') void pick();
}
// The modal stays open on a refusal, with the error inside it.
async function confirm() {
  if (await state.act(action.value, comments.value, actor.value, item.value)) { open.value = false; emit('changed'); }
  else if (state.actionError === 'CHOOSE_APPROVER') void pick();
}
</script>
<template>
  <section class="p-panel" data-panel="approvals">
    <div class="p-title"><h3>{{ t('approval.heading') }}</h3>
      <button v-if="state.canSubmit" type="button" data-approval="Submit" @click="start('Submit')">{{ t('approval.submit') }}</button>
      <button v-if="state.workitem" type="button" data-approval="Approve" @click="start('Approve')">{{ t('approval.approve') }}</button>
      <button v-if="state.workitem" type="button" data-approval="Reject" @click="start('Reject')">{{ t('approval.reject') }}</button>
      <button v-if="state.recallItem" type="button" data-approval="Removed" @click="start('Removed')">{{ t('approval.recall') }}</button>
    </div>
    <div v-for="work in state.pending" :key="work.id">
      <bdi>{{ work.actor }}</bdi>
      <button type="button" data-approval="Reassign" :aria-label="t('approval.reassign') + ' ' + work.actor" @click="start('Reassign', work.id)">{{ t('approval.reassign') }}</button>
    </div>
    <div :aria-busy="state.loading">
      <p v-if="state.error" class="p-error" role="alert"><ErrorText :code="state.error" />
        <button :disabled="state.loading" @click="state.open(object, id)">{{ t('app.retry') }}</button></p>
      <LoadingSpinner v-if="state.loading" />
      <div v-else-if="state.steps.length" class="p-table-wrap"><table>
        <caption>{{ t('approval.heading') }}</caption>
        <thead><tr><th scope="col">{{ t('approval.step') }}</th><th scope="col">{{ t('approval.actor') }}</th><th scope="col">{{ t('approval.date') }}</th><th scope="col">{{ t('approval.comments') }}</th></tr></thead>
        <tbody><tr v-for="step in state.steps" :key="step.key">
          <td>{{ statusLabel(step.status) }}</td><td><bdi>{{ step.actor }}</bdi></td><td>{{ date(step.date) }}</td><td><bdi>{{ step.comments }}</bdi></td>
        </tr></tbody>
      </table></div>
      <p v-else-if="!state.error" role="status">{{ t('approval.empty') }}</p>
    </div>
    <AppModal ref="modal" v-if="open" :dirty="dirty" open-on-mount :title="t(titles[action])" :busy="state.busy" :initial-focus="picking ? '#approval-actor' : '#approval-comments'" @close="open = false">
      <div v-if="picking" :aria-busy="loadingUsers">
        <label for="approval-actor">{{ t('approval.approver') }}</label>
        <select id="approval-actor" v-model="actor" required :disabled="state.busy || loadingUsers">
          <option disabled value="">{{ t('approval.approver') }}</option>
          <option v-for="user in users" :key="user.id" :value="user.id">{{ user.name }} ({{ user.id }})</option>
        </select>
        <LoadingSpinner v-if="loadingUsers" inline />
        <button v-else-if="!users.length" type="button" @click="pick">{{ t('app.retry') }}</button>
      </div>
      <template v-if="action !== 'Reassign'">
        <label for="approval-comments">{{ t('approval.comments') }}</label>
        <textarea id="approval-comments" v-model="comments" rows="4" :disabled="state.busy" dir="auto"></textarea>
      </template>
      <p v-if="state.actionError" class="p-error" role="alert"><ErrorText :code="state.actionError" /></p>
      <template #footer>
        <button type="button" :disabled="state.busy" @click="open = false">{{ t('action.cancel') }}</button>
        <button type="button" :class="action === 'Reject' || action === 'Removed' ? 'p-danger' : 'p-primary'" :disabled="state.busy || (picking && !actor)" @click="confirm">{{ t(titles[action]) }}</button>
      </template>
    </AppModal>
  </section>
</template>
