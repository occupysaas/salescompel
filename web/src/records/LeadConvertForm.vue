<script setup lang="ts">
import { errorKey, isErrorCode, unknownCode } from '../error-messages.ts';
import { computed, ref, useId } from 'vue';
import { t, language } from '../i18n';
import type { Field } from '../api';
import type { LeadConvertState } from './lead-convert-state.ts';
import { useRouteModal } from '../app/route-modal.ts';
import { useModalLeaveGuard } from '../app/modal-leave-guard.ts';
import AppModal from '../app/AppModal.vue';
import FieldInput from './FieldInput.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
const props = defineProps<{ state: Pick<LeadConvertState, keyof LeadConvertState> }>();
const { close } = useRouteModal();
const modal = ref<InstanceType<typeof AppModal>>();
const formId = useId();
// A code becomes its catalog sentence; a sentence the server sent for this conversion stays.
const error = computed(() => props.state.error === 'lead.unavailable' ? t(props.state.error) : isErrorCode(props.state.error) ? t(errorKey(props.state.error)) : props.state.error);
// D59-03: an unknown code shows the generic sentence and then the code.
const errorCodeShown = computed(() => unknownCode(props.state.error));
const converted = computed(() => !!props.state.result || !!props.state.lead.IsConverted);
const dirty = computed(() => props.state.dirty && !props.state.result);
const { discard, closed } = useModalLeaveGuard({ requestClose: async () => await modal.value?.requestClose() ?? false, dirty: () => dirty.value, close });
async function submit() {
  try { await props.state.submit(); } catch { return; }
  await discard();
}
const lookup = (name: string, object: string): Field => ({ name, type: 'reference', referenceTo: [object], nillable: true, createable: true, updateable: true, length: 18 });
</script>
<template>
  <AppModal ref="modal" size="full" :title="t('lead.convert')" :dirty="dirty" :busy="state.saving" :error="error" :error-code="errorCodeShown" open-on-mount @close="closed">
    <section :aria-busy="state.loading || state.saving">
    <LoadingSpinner v-if="state.loading" />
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
    <p v-else-if="!state.loading && !state.error && !state.result" role="status">{{ t('lead.unavailable') }}</p>
    </section>
    <template #footer>
      <button type="button" :disabled="state.saving" @click="discard">{{ t('action.cancel') }}</button>
      <button v-if="state.canConvert && !converted" class="p-primary" type="submit" :form="formId" :disabled="!state.convertedStatus || state.loading || state.saving">{{ t('lead.convert') }}</button>
    </template>
  </AppModal>
</template>
