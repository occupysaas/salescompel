<script setup lang="ts">
import ErrorText from '../app/ErrorText.vue';
import { computed, ref, nextTick } from 'vue';
import { t } from '../i18n';
import { useRouteModal } from '../app/route-modal.ts';
import { recordTypeName } from './record-type.ts';
import { recordId as recordIdPattern } from './layout.ts';
import { stageErrorLocation } from './path-state.ts';
import type { RecordState } from './record-state.ts';
import AppModal from '../app/AppModal.vue';
import RunFlowMenu from '../flows/RunFlowMenu.vue';
import LayoutSection from './LayoutSection.vue';
import ConvertedLeadBanner from './ConvertedLeadBanner.vue';
import SalesPath from './SalesPath.vue';
import ActivityLists from './ActivityLists.vue';
import { activityParents } from './activity-state.ts';
import { bounceOf, clearBounce, personBounceOf } from './bounce-state.ts';
import RelatedList from './RelatedList.vue';
import NotesAttachmentsList from './NotesAttachmentsList.vue';
import ApprovalPanel from './ApprovalPanel.vue';
import DeleteDialog from './DeleteDialog.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
const props = defineProps<{ state: Pick<RecordState, keyof RecordState> }>();
const { close, closeToPage } = useRouteModal();
const path = ref<InstanceType<typeof SalesPath>>();
async function saveStage(stage: string) {
  if (!await props.state.saveStage(stage)) return;
  await nextTick();
  path.value?.restoreFocus(props.state.stageFocusTarget);
}
const dialog = ref<InstanceType<typeof DeleteDialog>>();
const contactId = computed(() => props.state.object === 'Account' && typeof props.state.record.PersonContactId === 'string'
  ? props.state.record.PersonContactId : undefined);
const typeName = computed(() => props.state.description ? recordTypeName(props.state.description, props.state.record.RecordTypeId) : undefined);
const title = computed(() => {
  if (props.state.notFound) return t('app.notFound');
  const name = props.state.description?.fields.find(f => f.nameField);
  const raw = name ? props.state.record[name.name] : undefined;
  if (raw && typeof raw === 'object') return ['salutation', 'firstName', 'middleName', 'lastName', 'suffix'].map(k => (raw as Record<string, unknown>)[k]).filter(Boolean).join(' ');
  return String(raw ?? props.state.description?.label ?? props.state.object);
});
// A Contact's, Lead's or person account's bounced Email, which the email dialog warns about (D80-12). A person
// account's comes from its person contact (G80-29).
const bounce = computed(() => !props.state.description ? null : contactId.value
  ? personBounceOf(props.state.personContact, props.state.description.fields)
  : bounceOf(props.state.object, props.state.record, props.state.description.fields));
// The email dialog confirmed the address, so the server holds both fields blank. They are set here rather than
// reloaded: a reload remounts the activity lists (keyed by reloadKey) and with them the dialog that is still open.
function bounceCleared() {
  const clear = bounce.value?.clear ?? clearBounce;
  props.state.record = { ...props.state.record, ...clear };
  if (props.state.personContact) props.state.personContact = { ...props.state.personContact, ...clearBounce };
}
// Files and attachments hang off records of other objects, not off each other.
const showNotes = computed(() => !!props.state.description && !['Attachment', 'ContentDocument', 'ContentVersion', 'ContentDocumentLink'].includes(props.state.object) && recordIdPattern.test(props.state.id));
async function remove() {
  const deleted = await props.state.remove();
  dialog.value?.close();
  // The deleted record's row leaves the list, so focus goes to the page heading.
  if (deleted) await closeToPage({ focusPage: true });
}
// First load and retry clear the record, so the spinner is the body. A refresh (after a save or a modal
// close) keeps the fields on screen with the inline spinner after them, so nothing shifts and the path
// can restore focus into them.
</script>
<template>
  <AppModal size="full" :title="title" open-on-mount @close="close()">
    <template v-if="!state.notFound" #actions>
      <RouterLink v-if="state.description?.updateable && !state.convertedLead" :to="`/r/${encodeURIComponent(state.object)}/${state.id}/edit`">{{ t('record.edit') }}</RouterLink>
      <RouterLink v-if="state.canConvert" :to="`/r/Lead/${state.id}/convert`">{{ t('lead.convert') }}</RouterLink>
      <RunFlowMenu v-if="state.description && !state.convertedLead" :key="state.id" :record-id="state.id" />
      <slot v-if="!state.convertedLead" />
      <button data-action="delete" v-if="state.description?.deletable" @click="dialog?.open()">{{ t('action.delete') }}</button>
    </template>
    <template v-if="state.notFound"><p>{{ t('app.notFoundHint') }}</p><RouterLink to="/">{{ t('app.home') }}</RouterLink></template>
    <section v-else :aria-busy="state.loading">
    <LoadingSpinner v-if="state.loading && !state.description" />
    <p v-if="state.error" class="p-error" role="alert"><template v-if="state.error === 'record.deleteDenied'">{{ t(state.error) }}</template>
      <template v-else><ErrorText :code="state.error" /></template>
      <button :disabled="state.loading" @click="state.open(state.object, state.id)">{{ t('app.retry') }}</button>
    </p>
    <p v-if="stageErrorLocation(state.stageError, state.stageDialogOpen) === 'record'" class="p-error" role="alert"><template v-if="state.stageError === 'record.editDenied'">{{ t(state.stageError) }}</template><ErrorText v-else :code="state.stageError" /></p>
    <template v-if="state.description">
      <dl v-if="typeName !== undefined"><dt>{{ t('recordType.label') }}</dt><dd><bdi>{{ typeName }}</bdi></dd></dl>
      <ConvertedLeadBanner v-if="state.convertedLead" :account-id="state.record.ConvertedAccountId" :contact-id="state.record.ConvertedContactId" :opportunity-id="state.record.ConvertedOpportunityId" />
      <SalesPath ref="path" v-if="state.object === 'Lead'" mode="lead" :stages="[]" :statuses="state.statuses" :current="String(state.record.Status ?? '')" :can-edit="state.canEditStage" :busy="state.savingStage" :labels="state.description.fields.find(f => f.name === 'Status')?.picklistValues" @save="saveStage" />
      <SalesPath ref="path" v-if="state.object === 'Opportunity'" :stages="state.stages" :current="String(state.record.StageName ?? '')" :can-edit="state.canEditStage" :busy="state.savingStage" :labels="state.description.fields.find(f => f.name === 'StageName')?.picklistValues" :error="state.stageError" @save="saveStage" @dialog-open="state.openStageDialog()" @dialog-close="state.stageDialogOpen = false" />
      <LayoutSection v-for="(section, i) in state.sections" :key="`${state.id}:${i}`" :section="section" :description="state.description" :record="state.record" :currency="state.currency" :calculating="state.calculating" />
      <ActivityLists v-if="activityParents.includes(state.object)" :key="`activities:${state.reloadKey}`" :object="state.object" :id="state.id" :person-contact-id="contactId" :email="String(state.record.PersonEmail ?? state.record.Email ?? '')" :bounce="bounce" @bounce-cleared="bounceCleared" />
      <RelatedList v-for="rl in state.related" :key="`${state.reloadKey}:${rl.name}`" :object="contactId && rl.field === 'ContactId' ? 'Contact' : state.object"
        :id="contactId && rl.field === 'ContactId' ? contactId : state.id" :related="rl"  :currency="state.currency" />
      <NotesAttachmentsList v-if="showNotes" :key="`${state.reloadKey}:notes`" :id="state.id" />
      <ApprovalPanel v-if="showNotes" :key="`approvals:${state.id}`" :object="state.object" :id="state.id" @changed="state.refresh()" />
      <section v-if="state.stored.length" class="p-panel" role="note"><h3>{{ t('record.storedHeading') }}</h3><p>{{ t('field.storedHint') }}</p>
        <ul><li v-for="field in state.stored" :key="field.name"><bdi>{{ field.label }} ({{ field.name }})</bdi> — <bdi>{{ field.type }}</bdi></li></ul>
      </section>
    </template>
    <LoadingSpinner v-if="state.loading && state.description" inline />
    </section>
    <DeleteDialog v-if="state.description?.deletable" ref="dialog" :busy="state.deleting" @confirm="remove" />
  </AppModal>
</template>
