<script setup lang="ts">
import { computed, onBeforeUnmount, ref, useId } from 'vue';
import { onBeforeRouteLeave, onBeforeRouteUpdate } from 'vue-router';
import { t, language } from '../i18n';
import type { Field } from '../api';
import type { LeadConvertState } from './lead-convert-state.ts';
import { useRouteModal } from '../app/route-modal.ts';
import AppModal from '../app/AppModal.vue';
import FieldInput from './FieldInput.vue';
const props = defineProps<{ state: Pick<LeadConvertState, keyof LeadConvertState> }>();
const { close } = useRouteModal();
const modal = ref<InstanceType<typeof AppModal>>();
const formId = useId();
const error = computed(() => props.state.error === 'lead.unavailable' ? t(props.state.error) : props.state.error);
const converted = computed(() => !!props.state.result || !!props.state.lead.IsConverted);
const dirty = computed(() => props.state.dirty && !props.state.result);
// Set once the person chose to leave (Cancel, Discard in the X confirmation, or a finished conversion), so the leave guard doesn't ask again.
let discarding = false;
// True while a route guard asks; the modal's close event then must not start a second navigation.
let guarding = false;
async function canLeave() {
  if (discarding || !dirty.value) return true;
  guarding = true;
  try { return await modal.value?.requestClose() ?? false; }
  finally { guarding = false; }
}
onBeforeRouteLeave(canLeave);
onBeforeRouteUpdate(canLeave);
function beforeUnload(event: BeforeUnloadEvent) {
  if (dirty.value) { event.preventDefault(); event.returnValue = ''; }
}
if (typeof window !== 'undefined') window.addEventListener('beforeunload', beforeUnload);
onBeforeUnmount(() => { if (typeof window !== 'undefined') window.removeEventListener('beforeunload', beforeUnload); });
// Leaving may be refused or fail to unmount this view, so the flag lasts only for the close navigation.
async function leave() {
  discarding = true;
  try { await close(); }
  finally { discarding = false; }
}
function closed() {
  if (guarding) return;
  void leave();
}
async function submit() {
  try { await props.state.submit(); } catch { return; }
  await leave();
}
const lookup = (name: string, object: string): Field => ({ name, type: 'reference', referenceTo: [object], nillable: true, createable: true, updateable: true, length: 18 });
</script>
<template>
  <AppModal ref="modal" size="full" :title="t('lead.convert')" :dirty="dirty" :busy="state.saving" open-on-mount @close="closed">
    <section :aria-busy="state.loading || state.saving">
    <p v-if="state.loading" role="status">{{ t('state.loading') }}</p>
    <p v-if="error" class="p-error" role="alert"><bdi>{{ error }}</bdi></p>
    <form v-if="state.canConvert && !converted" :id="formId" @submit.prevent="submit">
      <fieldset :disabled="state.loading || state.saving">
        <legend>{{ t('lead.account') }}</legend>
        <p>{{ t('lead.newAccount') }}: <bdi>{{ state.accountName }}</bdi></p>
        <FieldInput :field="lookup('AccountId', 'Account')" :label="t('lead.existingAccount')" :model-value="state.accountId"
          @update:model-value="state.accountId = String($event)" :disabled="state.saving" :readonly="false" :creating="true" :display="''" :locale="language" currency="USD" :lookup-options="state.lookupOptions.Account ?? []" />
      </fieldset>
      <fieldset :disabled="state.loading || state.saving">
        <legend>{{ t('lead.contact') }}</legend>
        <FieldInput :field="lookup('ContactId', 'Contact')" :label="t('lead.existingContact')" :model-value="state.contactId"
          @update:model-value="state.contactId = String($event)" :disabled="state.saving || !state.accountId" :readonly="false" :creating="true" :display="''" :locale="language" currency="USD" :lookup-options="state.lookupOptions.Contact ?? []" />
        <p v-if="!state.accountId">{{ t('lead.contactNeedsAccount') }}</p>
        <label v-if="state.contactId"><input type="checkbox" v-model="state.overwriteLeadSource" />{{ t('lead.overwriteSource') }}</label>
      </fieldset>
      <fieldset :disabled="state.loading || state.saving">
        <legend>{{ t('lead.options') }}</legend>
        <label v-if="state.opportunityCreateable"><input type="checkbox" v-model="state.doNotCreateOpportunity" />{{ t('lead.noOpportunity') }}</label>
        <section v-if="state.showOpportunity" :aria-label="t('lead.opportunity')">
          <label>{{ t('lead.opportunityName') }}<input v-model="state.opportunityName" required /></label>
        </section>
        <label v-if="state.convertedStatuses.length > 1">{{ t('lead.convertedStatus') }}<select v-model="state.convertedStatus" :aria-label="t('lead.convertedStatus')" required>
          <option v-for="status in state.convertedStatuses" :key="status.ApiName" :value="status.ApiName">{{ status.MasterLabel }}</option>
        </select></label>
        <p v-else>{{ t('lead.convertedStatus') }}: <bdi>{{ state.convertedStatuses[0]?.MasterLabel }}</bdi></p>
        <FieldInput :field="lookup('OwnerId', 'User')" :label="t('lead.owner')" :model-value="state.ownerId"
          @update:model-value="state.ownerId = String($event)" :disabled="state.saving" :readonly="false" :creating="true" :display="''" :locale="language" currency="USD" :lookup-options="state.lookupOptions.User ?? []" />
      </fieldset>
    </form>
    <p v-else-if="!state.loading && !state.error" role="status">{{ t('lead.unavailable') }}</p>
    </section>
    <template #footer>
      <button type="button" :disabled="state.saving" @click="leave">{{ t('action.cancel') }}</button>
      <button v-if="state.canConvert && !converted" class="p-primary" type="submit" :form="formId" :disabled="!state.convertedStatus || state.loading || state.saving">{{ t('lead.convert') }}</button>
    </template>
  </AppModal>
</template>
