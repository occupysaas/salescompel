<script setup lang="ts">
import { t, language } from '../i18n';
import type { Field } from '../api';
import type { LeadConvertState } from './lead-convert-state.ts';
import FieldInput from './FieldInput.vue';
import ConvertedLeadBanner from './ConvertedLeadBanner.vue';
defineProps<{ state: Pick<LeadConvertState, keyof LeadConvertState> }>();
const lookup = (name: string, object: string): Field => ({ name, type: 'reference', referenceTo: [object], nillable: true, createable: true, updateable: true, length: 18 });
</script>
<template>
  <section :aria-busy="state.loading || state.saving">
    <h1 tabindex="-1">{{ t('lead.convert') }}</h1>
    <p v-if="state.loading" role="status">{{ t('state.loading') }}</p>
    <p v-if="state.error" class="p-error" role="alert"><bdi>{{ state.error === 'lead.unavailable' ? t(state.error) : state.error }}</bdi></p>
    <ConvertedLeadBanner v-if="state.result || state.lead.IsConverted"
      :account-id="state.result?.accountId ?? state.lead.ConvertedAccountId"
      :contact-id="state.result?.contactId ?? state.lead.ConvertedContactId"
      :opportunity-id="state.result?.opportunityId ?? state.lead.ConvertedOpportunityId" />
    <form v-else-if="state.canConvert" @submit.prevent="state.submit().catch(() => {})">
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
        <button type="submit" :disabled="!state.convertedStatus">{{ t('lead.convert') }}</button>
      </fieldset>
    </form>
    <p v-else-if="!state.loading && !state.error" role="status">{{ t('lead.unavailable') }}</p>
    <RouterLink :to="`/r/Lead/${encodeURIComponent(state.leadId)}`">{{ t('lead.back') }}</RouterLink>
  </section>
</template>
